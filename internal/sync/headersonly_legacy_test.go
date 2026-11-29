// SPDX-License-Identifier: AGPL-3.0-or-later

package sync

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// Without a day count (legacy rule: the last 30 days completely) older mails
// are header-only too, so the server is asked for their content as well.
func TestServerSearchWithLegacyRule(t *testing.T) {
	srv := newTestServer(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	carol, alice := "Carol <carol@example.org>", "Alice <alice@example.org>"
	appendMail(t, ctx, srv.ext(t), "INBOX", mail("cur@x", carol, alice, "Aktuell", now.Add(-time.Hour), "", "aktuell langwortneu"))
	appendMail(t, ctx, srv.ext(t), "INBOX", mail("alt@x", carol, alice, "Alt", now.AddDate(0, 0, -100), "", "alter Inhalt langwortneu"))
	var days atomic.Int64
	days.Store(-1) // setting not set
	e := headersOnlyEnv(t, srv, &days)
	e.eventually("synced", func() bool { return e.has("cur@x") && e.has("alt@x") && e.msg("cur@x").BlobHash != "" })
	e.eventually("idle", e.idle)
	if e.msg("alt@x").BlobHash != "" {
		t.Fatal("old mail downloaded")
	}
	sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	got := e.mgr.ServerSearch(sctx, nil, "langwortneu", 10)
	if len(got) != 1 || got[0] != e.msg("alt@x").ID {
		t.Errorf("server search = %v, want only the old mail", got)
	}
}
