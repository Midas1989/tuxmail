// SPDX-License-Identifier: AGPL-3.0-or-later

package sync

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Midas1989/Mailclient/internal/domain"
	"github.com/Midas1989/Mailclient/internal/store"
)

// batchCounting counts single and batched body downloads of the IMAP provider.
type batchCounting struct {
	domain.MailProvider
	raw, batch, batched *atomic.Int32
	failBatch           bool
}

func (c *batchCounting) FetchRaw(ctx context.Context, ref domain.RemoteRef) (io.ReadCloser, error) {
	c.raw.Add(1)
	return c.MailProvider.FetchRaw(ctx, ref)
}

func (c *batchCounting) FetchRawBatch(ctx context.Context, folder string, ids []string, max int64) (map[string][]byte, error) {
	c.batch.Add(1)
	c.batched.Add(int32(len(ids)))
	if c.failBatch {
		return nil, fmt.Errorf("server does not like big FETCH commands")
	}
	return c.MailProvider.(domain.BatchFetcher).FetchRawBatch(ctx, folder, ids, max)
}

// The bodies of a first sync come in a few batched requests instead of one
// round trip per mail; a batch that fails falls back to single downloads.
func TestBodiesDownloadedInBatches(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("failBatch=%v", fail), func(t *testing.T) {
			srv := newTestServer(t)
			ctx := context.Background()
			ext := srv.ext(t)
			now := time.Now().Truncate(time.Second)
			const n = 40 // small: the test also runs under the race detector
			for i := range n {
				appendMail(t, ctx, ext, "INBOX", mail(fmt.Sprintf("m%d@x", i), "Carol <carol@example.org>", "Alice <alice@example.org>", fmt.Sprintf("Mail %d", i), now.Add(-time.Duration(i)*time.Hour), "", fmt.Sprintf("Inhalt %d", i)))
			}
			var raw, batch, batched atomic.Int32
			e := newEnv(t, srv, func(c *Config) {
				reg := NewRegistry()
				reg.Register(domain.KindIMAP, func(ctx context.Context, a domain.Account, cr Credentials, o ProviderOptions) (domain.MailProvider, error) {
					p, err := IMAPFactory(ctx, a, cr, o)
					if err != nil {
						return nil, err
					}
					return &batchCounting{MailProvider: p, raw: &raw, batch: &batch, batched: &batched, failBatch: fail}, nil
				})
				c.Providers = reg
				c.BackfillBatch = 300 // the default (the test environment uses 2)
			})
			// Longer than e.eventually: with the race detector the first sync of many mails is slow.
			deadline := time.Now().Add(60 * time.Second)
			for {
				done := true
				for i := range n {
					if !e.has(fmt.Sprintf("m%d@x", i)) || e.msg(fmt.Sprintf("m%d@x", i)).BlobHash == "" {
						done = false
						break
					}
				}
				if done {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("timeout waiting for all bodies")
				}
				time.Sleep(20 * time.Millisecond)
			}
			e.eventually("idle", e.idle)
			if fail {
				if raw.Load() < n {
					t.Errorf("fallback: %d single downloads for %d mails", raw.Load(), n)
				}
				return
			}
			if raw.Load() != 0 || batch.Load() > 2 || batched.Load() != n {
				t.Errorf("%d single downloads, %d batch requests for %d mails (want 0, at most 2, %d)", raw.Load(), batch.Load(), batched.Load(), n)
			}
		})
	}
}

// New mail of an incremental sync is loaded in one batched request.
func TestNewMailBodiesPrefetched(t *testing.T) {
	srv := newTestServer(t)
	ctx := context.Background()
	ext := srv.ext(t)
	var raw, batch, batched atomic.Int32
	e := newEnv(t, srv, func(c *Config) {
		reg := NewRegistry()
		reg.Register(domain.KindIMAP, func(ctx context.Context, a domain.Account, cr Credentials, o ProviderOptions) (domain.MailProvider, error) {
			p, err := IMAPFactory(ctx, a, cr, o)
			if err != nil {
				return nil, err
			}
			return &batchCounting{MailProvider: p, raw: &raw, batch: &batch, batched: &batched}, nil
		})
		c.Providers = reg
	})
	e.eventually("idle", e.idle)
	raw.Store(0)
	batch.Store(0)
	now := time.Now().Truncate(time.Second)
	for i := range 10 {
		appendMail(t, ctx, ext, "INBOX", mail(fmt.Sprintf("neu%d@x", i), "Carol <carol@example.org>", "Alice <alice@example.org>", "Neu", now, "", fmt.Sprintf("neuer Inhalt %d", i)))
	}
	e.mgr.SyncNow(e.acc)
	e.eventually("new mail with bodies", func() bool {
		for i := range 10 {
			id := fmt.Sprintf("neu%d@x", i)
			if !e.has(id) || e.msg(id).BlobHash == "" {
				return false
			}
		}
		return true
	})
	if raw.Load() != 0 || batch.Load() == 0 {
		t.Errorf("%d single downloads, %d batch requests for 10 new mails", raw.Load(), batch.Load())
	}
}

// bodyBatches keeps the order and starts a new batch at a folder change, at
// bodyBatchMessages mails and before bodyBatchBytes would be exceeded.
func TestBodyBatchesSplit(t *testing.T) {
	var tasks []store.BodyTask
	for i := range bodyBatchMessages + 5 {
		tasks = append(tasks, store.BodyTask{FolderRemoteID: "INBOX", RemoteRef: fmt.Sprint(i), Size: 1000})
	}
	tasks = append(tasks,
		store.BodyTask{FolderRemoteID: "Archiv", RemoteRef: "a", Size: bodyBatchBytes - 10},
		store.BodyTask{FolderRemoteID: "Archiv", RemoteRef: "b", Size: 100},
		store.BodyTask{FolderRemoteID: "INBOX", RemoteRef: "z", Size: 10},
	)
	got := bodyBatches(tasks)
	var sizes []int
	var order []string
	for _, g := range got {
		sizes = append(sizes, len(g))
		for _, t := range g {
			if t.FolderRemoteID != g[0].FolderRemoteID {
				panic("mixed folders in a batch")
			}
			order = append(order, t.RemoteRef)
		}
	}
	if fmt.Sprint(sizes) != fmt.Sprint([]int{bodyBatchMessages, 5, 1, 1, 1}) {
		t.Fatalf("batch sizes %v", sizes)
	}
	for i, tk := range tasks {
		if order[i] != tk.RemoteRef {
			t.Fatalf("order changed at %d: %v", i, order)
		}
	}
}
