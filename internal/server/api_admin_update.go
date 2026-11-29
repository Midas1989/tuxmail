// SPDX-License-Identifier: AGPL-3.0-or-later

package server

// One-click update of the server (Settings -> Administration -> Update).
//
// The server never replaces itself: it runs as the unprivileged service user
// under ProtectSystem=strict. An administrator's request becomes the file
// data_dir/update/request.json, which holds nothing but the wanted version
// ({"version":"1.3.0"}), never a URL or a command. The systemd path unit
// tuxmail-update.path notices it and starts the root helper tuxmail-update
// (deploy/systemd/tuxmail-update.sh). The helper validates the version again,
// downloads from the fixed GitHub repository only, checks the SHA-256 against
// checksums.txt, makes the pre-upgrade backup, switches the "current" link,
// restarts the service and rolls back if it does not come up. Its progress
// and result are in data_dir/update/status.json (written by the service
// user's identity, like the backup job's status.json).

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Midas1989/Mailclient/internal/update"
)

const (
	updateDirName     = "update"
	updateRequestName = "request.json"
	updateStatusName  = "status.json"
	// updateStalledAfter is how long a queued or running update may stay
	// silent before the UI calls it stuck.
	updateStalledAfter = 20 * time.Minute
)

// Update states in status.json: queued (written here), running, ok, failed
// (nothing was changed), rolled_back (the new version did not come up, the
// old one runs again).
const (
	updateQueued  = "queued"
	updateRunning = "running"
)

// Where the update helper is installed (deploy/ansible/roles/tuxmail/tasks/update.yml).
// Variables, so tests can point them elsewhere.
var (
	updateHelperPaths   = []string{"/usr/local/sbin/tuxmail-update"}
	updatePathUnitPaths = []string{"/etc/systemd/system/tuxmail-update.path", "/lib/systemd/system/tuxmail-update.path", "/usr/lib/systemd/system/tuxmail-update.path"}
	containerMarkers    = []string{"/.dockerenv", "/run/.containerenv"}
)

// Why the button "Update now" is (not) there, for the admin page.
const (
	updateSetupReady      = "ready"       // helper installed and enabled
	updateSetupContainer  = "container"   // Docker/Podman: pull the new image
	updateSetupMissing    = "missing"     // no helper on this host (playbook older than 1.3.0, manual install)
	updateSetupNotEnabled = "not_enabled" // helper there, but update.self_update is off
)

func anyExists(paths []string) bool {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// updateSetup tells whether this installation can update itself and, if
// not, why. The helper files are only looked at (ProtectSystem keeps /usr
// and /etc readable), never run.
func (s *Server) updateSetup() string {
	switch {
	case anyExists(containerMarkers):
		return updateSetupContainer
	case !anyExists(updateHelperPaths) || !anyExists(updatePathUnitPaths):
		return updateSetupMissing
	case !s.cfg.Update.SelfUpdate:
		return updateSetupNotEnabled
	}
	return updateSetupReady
}

func (s *Server) updateDir() string { return filepath.Join(s.cfg.DataDir, updateDirName) }

// updateRun is status.json as the helper writes it.
type updateRun struct {
	State     string    `json:"state"`
	Version   string    `json:"version"`
	From      string    `json:"from,omitempty"`
	Step      string    `json:"step,omitempty"`
	Message   string    `json:"message,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Stalled is computed here: queued or running for too long without news.
	Stalled bool `json:"stalled,omitempty"`
}

func (s *Server) readUpdateRun() *updateRun {
	raw, err := os.ReadFile(filepath.Join(s.updateDir(), updateStatusName))
	if err != nil || len(raw) > 16<<10 {
		return nil
	}
	var run updateRun
	if json.Unmarshal(raw, &run) != nil || run.State == "" {
		return nil
	}
	if _, ok := update.ParseVersion(run.Version); !ok {
		run.Version = ""
	}
	if _, ok := update.ParseVersion(run.From); !ok {
		run.From = ""
	}
	// The helper writes short fixed words; do not pass on anything else.
	run.Step = truncateRunes(run.Step, 40)
	run.Message = truncateRunes(run.Message, 300)
	if (run.State == updateQueued || run.State == updateRunning) && time.Since(run.UpdatedAt) > updateStalledAfter {
		run.Stalled = true
	}
	return &run
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// updateInFlight reports an update that was requested or is running.
func (s *Server) updateInFlight() bool {
	if _, err := os.Stat(filepath.Join(s.updateDir(), updateRequestName)); err == nil {
		return true
	}
	run := s.readUpdateRun()
	return run != nil && !run.Stalled && (run.State == updateQueued || run.State == updateRunning)
}

func (s *Server) handleAdminUpdateStatus(w http.ResponseWriter, r *http.Request, a *authInfo) {
	setup := s.updateSetup()
	view := map[string]any{
		"enabled":    s.cfg.Update.Check,
		"current":    s.version,
		"selfUpdate": s.cfg.Update.Check && setup == updateSetupReady,
		"setup":      setup,
		"run":        s.readUpdateRun(),
		"reauth":     map[string]bool{"password": a.User.HasPassword, "code": a.User.TOTPEnabled},
	}
	if s.cfg.Update.Check {
		res := s.updates.Latest(r.Context(), r.URL.Query().Get("refresh") == "1")
		newer, dev := update.Newer(s.version, res.Release.Version)
		view["latest"] = res.Release.Version
		view["releaseUrl"] = res.Release.URL
		view["available"] = newer
		view["devBuild"] = dev
		view["checkFailed"] = res.Err != nil
		if !res.CheckedAt.IsZero() {
			view["checkedAt"] = res.CheckedAt
		}
		if res.Err != nil {
			s.log.Warn("update check failed", "err", res.Err)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAdminUpdateRequest(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var req struct {
		Version string    `json:"version"`
		Reauth  reauthReq `json:"reauth"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !s.cfg.Update.Check || s.updateSetup() != updateSetupReady {
		writeError(w, http.StatusConflict, "update_unsupported", "this installation cannot update itself")
		return
	}
	if !s.adminStepUp(w, r, a, req.Reauth) {
		return
	}
	// Only the newest release counts, and only exactly as the check found it.
	res := s.updates.Latest(r.Context(), false)
	newer, _ := update.Newer(s.version, res.Release.Version)
	if res.Release.Version == "" || req.Version != res.Release.Version || !newer {
		writeError(w, http.StatusConflict, "update_not_available", "this version is not offered as an update")
		return
	}
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	if s.updateInFlight() {
		writeError(w, http.StatusConflict, "update_running", "an update is already requested or running")
		return
	}
	now := time.Now().UTC()
	queued, _ := json.Marshal(updateRun{State: updateQueued, Version: req.Version, From: s.version, UpdatedAt: now})
	reqBody, _ := json.Marshal(map[string]string{"version": req.Version})
	// Status first: the UI shows "queued" at once, and the helper replaces it.
	if err := writeBackupKeyFile(filepath.Join(s.updateDir(), updateStatusName), string(queued)+"\n"); err != nil {
		s.updateWriteFailed(w, err)
		return
	}
	if err := writeBackupKeyFile(filepath.Join(s.updateDir(), updateRequestName), string(reqBody)+"\n"); err != nil {
		s.updateWriteFailed(w, err)
		return
	}
	if err := s.auth.Audit(r.Context(), "update.request", "server", true, "from="+s.version+" to="+req.Version); err != nil {
		s.log.Error("update: audit entry failed", "err", err)
	}
	s.log.Info("update requested", "from", s.version, "to", req.Version)
	writeJSON(w, http.StatusAccepted, map[string]any{"run": s.readUpdateRun()})
}

func (s *Server) updateWriteFailed(w http.ResponseWriter, err error) {
	if !errors.Is(err, fs.ErrNotExist) {
		s.log.Error("update: cannot write the request", "err", err)
	} else {
		s.log.Error("update: request directory missing", "err", err)
	}
	writeError(w, http.StatusInternalServerError, "update_unwritable", "the update request cannot be stored")
}
