// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Midas1989/Mailclient/internal/auth"
)

// adminUserView is the user as the administration sees it: the account plus
// its login throttling state, so that an administrator can tell a locked
// account from a disabled one and unlock it. The lock concerns attacking
// networks only (the owner on another network can still sign in); the
// "under pressure" signal means distributed guessing is going on and logins
// from networks the user has never used before wait (see internal/auth/login.go).
type adminUserView struct {
	*auth.User
	Locked        bool      `json:"locked"`
	LockedUntil   time.Time `json:"lockedUntil,omitzero"`
	UnderPressure bool      `json:"underPressure"`
	PressureUntil time.Time `json:"pressureUntil,omitzero"`
}

// adminStepUp demands a fresh re-authentication (password and second factor, as
// for the self-service security changes) before a privileged administrator
// action. The proof travels in the "reauth" object of the request body, because
// the body may carry a "password" of its own (M-2).
func (s *Server) adminStepUp(w http.ResponseWriter, r *http.Request, a *authInfo, re reauthReq) bool {
	return s.reauth(w, r, a, re.Password, re.Code, re.RecoveryCode)
}

func adminUserViews(users []*auth.User, locks map[string]auth.LockState) []adminUserView {
	out := make([]adminUserView, 0, len(users))
	for _, u := range users {
		l := locks[u.Username]
		out = append(out, adminUserView{User: u, Locked: l.Locked, LockedUntil: l.LockedUntil, UnderPressure: l.UnderPressure, PressureUntil: l.PressureUntil})
	}
	return out
}

// adminUserView loads the lock state of one user; a failure to read it only
// hides the flags (the account data itself is authoritative).
func (s *Server) adminUserView(r *http.Request, u *auth.User) adminUserView {
	l, _ := s.auth.LockStateOf(r.Context(), u.Username)
	return adminUserViews([]*auth.User{u}, map[string]auth.LockState{u.Username: l})[0]
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request, a *authInfo) {
	users, err := s.auth.ListUsers(r.Context())
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.Username
	}
	locks, _ := s.auth.LockStates(r.Context(), names)
	writeJSON(w, http.StatusOK, map[string]any{"users": adminUserViews(users, locks)})
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var req struct {
		Username    string    `json:"username"`
		Email       string    `json:"email"`
		DisplayName string    `json:"displayName"`
		Role        auth.Role `json:"role"`
		Password    string    `json:"password"`
		Reauth      reauthReq `json:"reauth"`
	}
	// Creating an account (possibly an administrator, with a password the
	// caller picks) is a privileged act: fresh proof first (M-2).
	if !readJSON(w, r, &req) || !s.adminStepUp(w, r, a, req.Reauth) {
		return
	}
	generated := ""
	if req.Password == "" {
		generated = auth.GeneratePassword(max(s.cfg.Auth.PasswordMinLength, 20))
		req.Password = generated
	}
	u, err := s.auth.CreateUser(r.Context(), auth.NewUser{
		Username: req.Username, Email: req.Email, DisplayName: req.DisplayName, Role: req.Role, Password: req.Password,
	})
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	resp := map[string]any{"user": s.adminUserView(r, u)}
	if generated != "" {
		resp["password"] = generated
	}
	writeJSON(w, http.StatusCreated, resp)
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func (s *Server) handleAdminGetUser(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	u, err := s.auth.GetUser(r.Context(), id)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	groups, _ := s.auth.UserGroupIDs(r.Context(), id)
	if groups == nil {
		groups = []int64{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": s.adminUserView(r, u), "groups": groups, "storageBytes": dirSize(s.auth.UserDir(id))})
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		auth.UserUpdate
		Role     *auth.Role `json:"role"`
		Disabled *bool      `json:"disabled"`
		Reauth   reauthReq  `json:"reauth"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	if req.Role != nil {
		// A role change to or from administrator needs fresh proof (M-2).
		cur, err := s.auth.GetUser(ctx, id)
		if err != nil {
			s.writeAuthError(w, err)
			return
		}
		if *req.Role != cur.Role && (*req.Role == auth.RoleAdmin || cur.Role == auth.RoleAdmin) && !s.adminStepUp(w, r, a, req.Reauth) {
			return
		}
	}
	if req.Email != nil || req.DisplayName != nil {
		if _, err := s.auth.UpdateUser(ctx, id, req.UserUpdate); err != nil {
			s.writeAuthError(w, err)
			return
		}
	}
	if req.Role != nil {
		if err := s.auth.SetRole(ctx, id, *req.Role); err != nil {
			s.writeAuthError(w, err)
			return
		}
	}
	if req.Disabled != nil {
		if err := s.auth.SetDisabled(ctx, id, *req.Disabled); err != nil {
			s.writeAuthError(w, err)
			return
		}
		if *req.Disabled {
			s.streams.revokeUser(id, 0)
			s.apps.lockPGP(id)
		}
	}
	u, err := s.auth.GetUser(ctx, id)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": s.adminUserView(r, u)})
}

func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Reauth reauthReq `json:"reauth"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	keep := r.URL.Query().Get("keepData") == "true"
	victim, err := s.auth.GetUser(r.Context(), id)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	if victim.Role == auth.RoleAdmin && !s.adminStepUp(w, r, a, req.Reauth) {
		return
	}
	// Stop the user's App (sync, timers, open store) before the account and
	// its data go away; a cached App must never outlive its user (A-01).
	s.apps.drop(id)
	if err := s.auth.DeleteUser(r.Context(), id, !keep); err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.apps.drop(id) // a request may have reopened it meanwhile
	s.streams.revokeUser(id, 0)
	s.apps.lockPGP(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if id == a.User.ID {
		// Resetting the own password here would skip the password change with
		// its own checks; use the account settings (M-2).
		writeError(w, http.StatusForbidden, "forbidden", "you cannot reset your own password here; change it in your account settings")
		return
	}
	var req struct {
		Password string    `json:"password"`
		Reauth   reauthReq `json:"reauth"`
	}
	if !readJSON(w, r, &req) || !s.adminStepUp(w, r, a, req.Reauth) {
		return
	}
	if req.Password != "" {
		if err := s.auth.SetPassword(r.Context(), id, req.Password, 0); err != nil {
			s.writeAuthError(w, err)
			return
		}
		s.streams.revokeUser(id, 0)
		s.apps.lockPGP(id)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	pw, err := s.auth.ResetPassword(r.Context(), id)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.streams.revokeUser(id, 0)
	s.apps.lockPGP(id)
	writeJSON(w, http.StatusOK, map[string]string{"password": pw})
}

func (s *Server) handleAdminReset2FA(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if id == a.User.ID {
		writeError(w, http.StatusForbidden, "forbidden", "you cannot reset your own two-factor authentication here; use your account settings")
		return
	}
	var req struct {
		Reauth reauthReq `json:"reauth"`
	}
	if !readJSON(w, r, &req) || !s.adminStepUp(w, r, a, req.Reauth) {
		return
	}
	// Removes the second factors of every kind: TOTP with its recovery codes AND
	// all passkeys (a passkey login would otherwise stay a way in for whoever
	// holds the authenticator the administrator wanted to get rid of).
	if err := s.auth.ResetSecondFactors(r.Context(), id); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminUnlock(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if id == a.User.ID {
		// A stolen administrator session could otherwise lift the lock of the
		// security checks after every 5 guesses. Another administrator or the CLI unlocks.
		writeError(w, http.StatusForbidden, "forbidden", "you cannot unlock your own account here; ask another administrator or use 'tuxmail user unlock' on the server")
		return
	}
	u, err := s.auth.GetUser(r.Context(), id)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.auth.UnlockLogin(r.Context(), u.Username)
	_ = s.auth.Audit(r.Context(), "user.unlock", u.Username, true, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminListSessions(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	list, err := s.auth.ListSessions(r.Context(), id)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessionViews(list, a.Session.ID)})
}

func (s *Server) handleAdminRevokeSessions(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.auth.RevokeAllSessions(r.Context(), id, 0); err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.streams.revokeUser(id, 0)
	s.apps.lockPGP(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRevokeSession(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	sid, ok := pathID(w, r, "sid")
	if !ok {
		return
	}
	if err := s.auth.RevokeSession(r.Context(), id, sid); err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.streams.revokeSession(id, sid)
	s.apps.lockPGP(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminListGroups(w http.ResponseWriter, r *http.Request, a *authInfo) {
	gs, err := s.auth.ListGroups(r.Context())
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": gs})
}

func (s *Server) handleAdminCreateGroup(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	g, err := s.auth.CreateGroup(r.Context(), req.Name, req.Description)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"group": g})
}

func (s *Server) handleAdminDeleteGroup(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.auth.DeleteGroup(r.Context(), id); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminAddMember(w http.ResponseWriter, r *http.Request, a *authInfo) {
	gid, ok1 := pathID(w, r, "id")
	if !ok1 {
		return
	}
	uid, ok2 := pathID(w, r, "uid")
	if !ok2 {
		return
	}
	if err := s.auth.AddGroupMember(r.Context(), gid, uid); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRemoveMember(w http.ResponseWriter, r *http.Request, a *authInfo) {
	gid, ok1 := pathID(w, r, "id")
	if !ok1 {
		return
	}
	uid, ok2 := pathID(w, r, "uid")
	if !ok2 {
		return
	}
	if err := s.auth.RemoveGroupMember(r.Context(), gid, uid); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminListInvites(w http.ResponseWriter, r *http.Request, a *authInfo) {
	list, err := s.auth.ListInvites(r.Context())
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": list})
}

func (s *Server) handleAdminCreateInvite(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var req struct {
		Email          string    `json:"email"`
		Role           auth.Role `json:"role"`
		ExpiresInHours int       `json:"expiresInHours"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.cfg.Auth.Registration != "invite" {
		writeError(w, http.StatusConflict, "registration_disabled", "set auth.registration to invite to use invite links")
		return
	}
	inv, tok, err := s.auth.CreateInvite(r.Context(), req.Email, req.Role, time.Duration(req.ExpiresInHours)*time.Hour)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv, "token": tok, "url": s.cfg.PublicURLJoin("/register?invite=" + tok)})
}

func (s *Server) handleAdminDeleteInvite(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.auth.DeleteInvite(r.Context(), id); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request, a *authInfo) {
	// limit (1-1000, default 100) and before (entry id, pages backwards) page
	// the log; action and actor filter by prefix, result=failed lists only
	// unsuccessful actions.
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	list, err := s.auth.QueryAudit(r.Context(), auth.AuditFilter{
		Limit: limit, BeforeID: before, Action: q.Get("action"), Actor: q.Get("actor"), OnlyFailed: q.Get("result") == "failed",
	})
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	if list == nil {
		list = []auth.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": list})
}

type templateReq struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	GroupID     int64           `json:"groupId"`
	Body        json.RawMessage `json:"body"`
}

func (s *Server) handleAdminListTemplates(w http.ResponseWriter, r *http.Request, a *authInfo) {
	list, err := s.auth.ListTemplates(r.Context())
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": list})
}

func (s *Server) handleAdminCreateTemplate(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var req templateReq
	if !readJSON(w, r, &req) {
		return
	}
	t, err := s.auth.CreateTemplate(r.Context(), auth.Template{Name: req.Name, Description: req.Description, GroupID: req.GroupID, Body: req.Body})
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"template": t})
}

func (s *Server) handleAdminGetTemplate(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	t, err := s.auth.GetTemplate(r.Context(), id)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": t})
}

func (s *Server) handleAdminUpdateTemplate(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req templateReq
	if !readJSON(w, r, &req) {
		return
	}
	t, err := s.auth.UpdateTemplate(r.Context(), auth.Template{ID: id, Name: req.Name, Description: req.Description, GroupID: req.GroupID, Body: req.Body})
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": t})
}

func (s *Server) handleAdminDeleteTemplate(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.auth.DeleteTemplate(r.Context(), id); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
