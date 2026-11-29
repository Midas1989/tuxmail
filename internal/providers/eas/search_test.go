// SPDX-License-Identifier: AGPL-3.0-or-later

package eas

import (
	"testing"
	"time"

	"github.com/Midas1989/Mailclient/internal/domain"
	"github.com/Midas1989/Mailclient/internal/providers/eas/eastest"
)

func TestSearchTextHits(t *testing.T) {
	s := newFake(t)
	p := newProvider(t, s, nil)
	ctx := testCtx(t)
	fs, _ := p.ListFolders(ctx)
	inbox := folderByRole(t, fs, domain.RoleInbox)
	s.AddMail(eastest.Inbox, testMIME("a@x", "Quarterly report", ""), false)
	s.AddMail(eastest.Inbox, testMIME("b@x", "Lunch", ""), false)

	// Without ServerId: the hit is described by its header data.
	hits, err := p.SearchTextHits(ctx, inbox.RemoteID, "quarterly", 10)
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits %+v %v", hits, err)
	}
	h := hits[0]
	if h.ID != "" || h.Subject != "Quarterly report" || h.FromEmail != "bob@example.com" ||
		!h.ReceivedAt.Equal(time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("hit = %+v", h)
	}
	if ids, err := p.SearchText(ctx, inbox.RemoteID, "quarterly", 10); err != nil || len(ids) != 0 {
		t.Errorf("SearchText without ServerId = %v %v", ids, err)
	}
	if hits, _ := p.SearchTextHits(ctx, inbox.RemoteID, "  ", 10); len(hits) != 0 {
		t.Errorf("empty text: %+v", hits)
	}
	// Another folder: nothing.
	if hits, _ := p.SearchTextHits(ctx, eastest.Sent, "quarterly", 10); len(hits) != 0 {
		t.Errorf("other folder: %+v", hits)
	}

	// With ServerId (some servers): SearchText names the message.
	s.SearchServerIDs = true
	ids, err := p.SearchText(ctx, inbox.RemoteID, "lunch", 10)
	if err != nil || len(ids) != 1 {
		t.Fatalf("ids %v %v", ids, err)
	}
	if hits, _ := p.SearchTextHits(ctx, inbox.RemoteID, "lunch", 10); len(hits) != 1 || hits[0].ID != ids[0] {
		t.Errorf("hits with ServerId: %+v", hits)
	}
}

func TestSearchTextOldProtocol(t *testing.T) {
	s := newFake(t)
	s.Versions = "2.5"
	p := newProvider(t, s, nil)
	ctx := testCtx(t)
	fs, _ := p.ListFolders(ctx)
	inbox := folderByRole(t, fs, domain.RoleInbox)
	s.AddMail(eastest.Inbox, testMIME("a@x", "Quarterly report", ""), false)
	hits, err := p.SearchTextHits(ctx, inbox.RemoteID, "quarterly", 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("EAS 2.5 cannot search: %+v %v", hits, err)
	}
}
