// SPDX-License-Identifier: AGPL-3.0-or-later

package eas

import (
	"context"
	"strings"

	"github.com/Midas1989/Mailclient/internal/domain"
)

// Server-side text search for mails kept with header only (domain.TextSearcher,
// domain.TextHitSearcher): the EAS Search command (store "Mailbox", query
// And{CollectionId, FreeText}), available from protocol 12.0.
//
// A mailbox search result carries Search:LongId and AirSync:CollectionId;
// AirSync:ServerId only on some servers. Whether the ServerId of a sync can
// be recovered from the LongId is not defined, so a hit without ServerId is
// described by its header data (received time, subject, sender) and the sync
// engine matches it to a local mail of the folder; ambiguous matches are
// skipped (see internal/sync/headersonly.go).

const (
	searchMinVersion = "12.0"
	searchMaxHits    = 50
)

var (
	_ domain.TextSearcher    = (*Provider)(nil)
	_ domain.TextHitSearcher = (*Provider)(nil)
)

// SearchTextHits implements domain.TextHitSearcher. Servers older than
// 12.0 cannot search: no hits, no error.
func (p *Provider) SearchTextHits(ctx context.Context, folderRemoteID, text string, limit int) ([]domain.TextHit, error) {
	text = strings.TrimSpace(text)
	if text == "" || folderRemoteID == "" || !p.c.versionAtLeast(ctx, searchMinVersion) {
		return nil, nil
	}
	if limit <= 0 || limit > searchMaxHits {
		limit = searchMaxHits
	}
	res, err := p.c.searchMailbox(ctx, text, folderRemoteID, limit, false)
	if err != nil {
		return nil, err
	}
	var out []domain.TextHit
	for _, r := range res {
		if r.Class != "" && r.Class != "Email" {
			continue
		}
		if r.CollectionID != "" && r.CollectionID != folderRemoteID {
			continue // another folder: not this one
		}
		h := domain.TextHit{ID: r.ServerID, Subject: strings.TrimSpace(r.Properties.TextOf("Email:Subject")),
			ReceivedAt: parseEASTime(r.Properties.TextOf("Email:DateReceived"))}
		if from := parseAddressList(r.Properties.TextOf("Email:From")); len(from) > 0 {
			h.FromEmail = strings.ToLower(strings.TrimSpace(from[0].Email))
		}
		if h.ID == "" && h.ReceivedAt.IsZero() {
			continue // cannot be located
		}
		out = append(out, h)
	}
	return out, nil
}

// SearchText implements domain.TextSearcher: the ServerIds of the hits the
// server named (hits without ServerId need SearchTextHits).
func (p *Provider) SearchText(ctx context.Context, folderRemoteID, text string, limit int) ([]string, error) {
	hits, err := p.SearchTextHits(ctx, folderRemoteID, text, limit)
	var ids []string
	for i := len(hits) - 1; i >= 0; i-- { // newest last, as TextSearcher says
		if hits[i].ID != "" {
			ids = append(ids, hits[i].ID)
		}
	}
	return ids, err
}
