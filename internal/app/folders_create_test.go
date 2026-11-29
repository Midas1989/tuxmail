// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/Midas1989/Mailclient/internal/domain"
	imapprov "github.com/Midas1989/Mailclient/internal/providers/imap"
	"github.com/Midas1989/Mailclient/internal/secrets"
	"github.com/Midas1989/Mailclient/internal/store"
	"github.com/Midas1989/Mailclient/internal/store/blob"
	tsync "github.com/Midas1989/Mailclient/internal/sync"
	"github.com/Midas1989/Mailclient/locales"
)

// A new folder exists locally at once and is then created on the server,
// also below another folder; invalid names and other account kinds are refused.
func TestCreateFolder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := imapTestServer(t, "Projekte")
	dir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(dir, "tuxmail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	sec := secrets.NewMemory()
	_ = sec.Set("acc", []byte("secret"))
	a, err := New(ctx, Options{Store: st, Blobs: blobs, DataDir: dir, Locales: locales.FS, Secrets: sec,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Location: time.UTC,
		Sync: &SyncOptions{Configure: func(c *tsync.Config) {
			c.PollInterval, c.FolderListInterval, c.Debounce = time.Minute, time.Minute, 20*time.Millisecond
			c.MinBackoff, c.MaxBackoff = 20*time.Millisecond, 200*time.Millisecond
		}}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Start()
	accID, err := st.CreateAccount(ctx, domain.Account{Kind: domain.KindIMAP, DisplayName: "Alice", Incoming: &server, SecretRef: "acc", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.mgr.AddAccount(ctx, accID); err != nil {
		t.Fatal(err)
	}
	folder := func(remote string) domain.Folder {
		f, _ := st.FolderByRemoteID(ctx, accID, remote)
		return f
	}
	waitFor(t, "folders", func() bool { return folder("Projekte").ID != 0 })

	f, err := a.CreateFolder(ctx, CreateFolderInput{AccountID: accID, Name: "  Rechnungen "})
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "Rechnungen" || f.ID == 0 {
		t.Fatalf("created %+v", f)
	}
	sub, err := a.CreateFolder(ctx, CreateFolderInput{AccountID: accID, ParentID: folder("Projekte").ID, Name: "2026"})
	if err != nil {
		t.Fatal(err)
	}
	if sub.ParentID != folder("Projekte").ID {
		t.Fatalf("subfolder %+v", sub)
	}
	// On the server: another client sees both.
	ext, err := imapprov.New(imapprov.Config{Server: server, Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer ext.Close()
	waitFor(t, "created on the server", func() bool {
		fs, err := ext.ListFolders(ctx)
		if err != nil {
			return false
		}
		got := map[string]bool{}
		for _, f := range fs {
			got[f.RemoteID] = true
		}
		return got["Rechnungen"] && (got["Projekte/2026"] || got["Projekte.2026"])
	})
	if _, err := a.CreateFolder(ctx, CreateFolderInput{AccountID: accID, Name: "Rechnungen"}); err == nil {
		t.Error("duplicate accepted")
	}
	for _, bad := range []string{"", "   ", "a\nb"} {
		if _, err := a.CreateFolder(ctx, CreateFolderInput{AccountID: accID, Name: bad}); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	calID, _ := st.CreateAccount(ctx, domain.Account{Kind: domain.KindCalDAV, DisplayName: "Kalender", Enabled: true})
	if _, err := a.CreateFolder(ctx, CreateFolderInput{AccountID: calID, Name: "X"}); err == nil {
		t.Error("folder on a CalDAV account accepted")
	}
}
