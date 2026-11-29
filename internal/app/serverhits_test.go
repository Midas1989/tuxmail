// SPDX-License-Identifier: AGPL-3.0-or-later

package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Midas1989/Mailclient/internal/app"
	"github.com/Midas1989/Mailclient/internal/devserver"
)

// The quick search of the mail list asks the mail server for the content of
// header-only mails (second step, after the local result): in the desktop
// mode with a day count and in server mode with the default rule.
func TestSearchServerHits(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
		days int
	}{{"desktop day count", app.ModeDesktop, 30}, {"server mode default", app.ModeServer, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			old := time.Now().AddDate(0, 0, -200)
			long := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit. ", 80)
			f := newDesktopFixture(t, tc.mode, tc.days, func(s *devserver.Server) {
				if _, err := s.Append(devserver.AnnaAddr, "INBOX", oldMail(old, "alt9@tuxmail.test", "Altes Angebot",
					"Vorschauwort zuerst. "+long+" Tiefenwort ganz unten."), nil, old); err != nil {
					t.Fatal(err)
				}
			})
			ctx := context.Background()
			a1 := f.waitMessage(t, "Altes Angebot")
			if !a1.HeadersOnly {
				t.Fatalf("old mail is not header-only: %+v", a1)
			}
			scope := app.MessageScope{Kind: "unified", Role: "inbox"}
			hits, err := f.a.SearchServerHits(ctx, "Tiefenwort", scope)
			if err != nil || len(hits) != 1 || hits[0].ID != a1.ID || !hits[0].HeadersOnly {
				t.Fatalf("server hits = %+v %v", hits, err)
			}
			// Short text, another scope and a text the server does not know: nothing.
			if h, _ := f.a.SearchServerHits(ctx, "Ti", scope); len(h) != 0 {
				t.Errorf("short text: %+v", h)
			}
			if h, _ := f.a.SearchServerHits(ctx, "Tiefenwort", app.MessageScope{Kind: "unified", Role: "trash"}); len(h) != 0 {
				t.Errorf("other scope: %+v", h)
			}
			if h, _ := f.a.SearchServerHits(ctx, "gibtesnicht", scope); len(h) != 0 {
				t.Errorf("unknown text: %+v", h)
			}
			// The local list does not know the content.
			p := must[app.Page[app.MessageSummary]](t)(f.a.ListMessages(ctx, app.MessageQuery{Scope: scope, Search: "Tiefenwort", Limit: 50}))
			if len(p.Items) != 0 {
				t.Errorf("local index found header-only content: %+v", p.Items)
			}
		})
	}
}
