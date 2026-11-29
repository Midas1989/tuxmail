// SPDX-License-Identifier: AGPL-3.0-or-later

package sync

import (
	"context"
	"testing"
	"time"

	"github.com/Midas1989/Mailclient/internal/providers/eas/eastest"
)

func easOldMail(mid, subject string, date time.Time, body string) string {
	return "From: Bob <bob@example.com>\r\nTo: alice@example.com\r\nSubject: " + subject +
		"\r\nDate: " + date.Format(time.RFC1123Z) + "\r\nMessage-ID: <" + mid + ">\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n\r\n" + body + "\r\n"
}

// The Exchange server (EAS Search) finds the content of mails kept with
// header only, with the legacy "last 30 days" rule and without any day
// count. Hits without ServerId are located by received time, subject and
// sender; ambiguous ones are skipped.
func TestEASServerSearchHeaderOnly(t *testing.T) {
	old := time.Now().AddDate(0, 0, -100).Truncate(time.Second)
	e := newEASEnv(t, func(s *eastest.Server) {
		s.AddMail(eastest.Inbox, easMail("cur@x", "Aktuell", ""), false)
		s.AddMail(eastest.Inbox, easOldMail("o1@x", "Alter Plan", old, "tief im Text: zebrafuchs"), true)
		s.AddMail(eastest.Inbox, easOldMail("d1@x", "Doppelt", old.Add(time.Hour), "zebrafuchs"), true)
		s.AddMail(eastest.Inbox, easOldMail("d2@x", "Doppelt", old.Add(time.Hour), "zebrafuchs"), true)
	})
	e.eventually("synced", func() bool {
		cur, ok := e.msg("cur@x")
		_, ok1 := e.msg("o1@x")
		_, ok2 := e.msg("d1@x")
		_, ok3 := e.msg("d2@x")
		return ok && ok1 && ok2 && ok3 && cur.BlobHash != ""
	})
	o1, _ := e.msg("o1@x")
	if o1.BlobHash != "" {
		t.Fatalf("old mail downloaded completely")
	}
	search := func(text string) []int64 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return e.mgr.ServerSearch(ctx, nil, text, 10)
	}
	got := search("zebrafuchs")
	if len(got) != 1 || got[0] != o1.ID {
		t.Fatalf("server search = %v, want only [%d] (the duplicates are ambiguous)", got, o1.ID)
	}
	// With a ServerId in the result the duplicates are told apart.
	e.srv.SearchServerIDs = true
	if got := search("zebrafuchs"); len(got) != 3 {
		t.Fatalf("server search with ServerIds = %v, want 3 hits", got)
	}
	// The current mail has its content locally: no hit for it.
	if got := search("Aktuell"); len(got) != 0 {
		t.Errorf("mail with local content: %v", got)
	}
}
