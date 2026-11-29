// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Midas1989/Mailclient/internal/domain"
)

// folderKinds are the account kinds with folders on the server.
var folderKinds = map[domain.AccountKind]bool{
	domain.KindIMAP: true, domain.KindJMAP: true, domain.KindEAS: true,
	domain.KindGraph: true, domain.KindEWS: true, domain.KindGmail: true,
}

// CreateFolderInput is a new mail folder.
type CreateFolderInput struct {
	AccountID int64 `json:"accountId"`
	// ParentID is the folder it is created in (0 = top level).
	ParentID int64  `json:"parentId,omitempty"`
	Name     string `json:"name"`
}

// CreateFolder creates a mail folder. It exists locally at once (mails can
// be moved into it right away); the sync engine creates it on the server.
func (a *App) CreateFolder(ctx context.Context, in CreateFolderInput) (Folder, error) {
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		return Folder{}, invalid("folder name required")
	case utf8.RuneCountInString(name) > 200:
		return Folder{}, invalid("folder name too long")
	case strings.ContainsAny(name, "\r\n\x00"):
		return Folder{}, invalid("folder name contains control characters")
	}
	acc, err := a.st.GetAccount(ctx, in.AccountID)
	if err != nil {
		return Folder{}, err
	}
	if !folderKinds[acc.Kind] {
		return Folder{}, notSupported("folders on this kind of account")
	}
	if a.mgr == nil {
		return Folder{}, notSupported("creating folders without the sync engine")
	}
	if in.ParentID != 0 {
		p, err := a.st.GetFolder(ctx, in.ParentID)
		if err != nil {
			return Folder{}, err
		}
		if p.AccountID != in.AccountID {
			return Folder{}, invalid("parent folder belongs to another account")
		}
	}
	id, err := a.mgr.Actions().CreateFolder(ctx, in.AccountID, in.ParentID, name)
	if err != nil {
		var ae *Error
		if errors.As(err, &ae) {
			return Folder{}, err
		}
		if strings.Contains(err.Error(), "exists already") {
			return Folder{}, Errorf(http.StatusConflict, CodeConflict, "a folder %q exists already", SanitizeErrorText(name))
		}
		if strings.Contains(err.Error(), "delimiter") {
			return Folder{}, invalid("%s", SanitizeErrorText(err.Error()))
		}
		return Folder{}, err
	}
	return a.st.GetFolder(ctx, id)
}
