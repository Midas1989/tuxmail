// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// craftSQL opens the extracted database read-write and runs the statements.
func craftSQL(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// TestCheckSnapshotRejectsCraftedDatabases (audit 2026-11-13 I-3): a backup's
// database with a view, trigger or virtual table that TuxMail never creates is
// refused quickly, by both restore modes, before any statement runs on it.
func TestCheckSnapshotRejectsCraftedDatabases(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	arc, _ := e.create(t, Scope{Mode: ModeFull, Secrets: true}, "pw", nil)

	// The untouched database of a real backup is accepted (all its own
	// triggers and FTS tables are known).
	ex, err := Extract(ctx, src(arc, "a"), "pw", nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckSnapshot(ctx, ex.DBPath()); err != nil {
		t.Fatalf("genuine database refused: %v", err)
	}
	ex.Close()

	bomb := `WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT x AS id FROM c`
	cases := map[string][]string{
		"view":             {`CREATE VIEW evil AS SELECT 1`},
		"view for a table": {`ALTER TABLE signatures RENAME TO signatures_old`, `CREATE VIEW signatures AS ` + bomb},
		"unknown trigger":  {`CREATE TRIGGER evil AFTER DELETE ON accounts BEGIN DELETE FROM messages; END`},
		"known name, other body": {
			`DROP TRIGGER fts_docs_ad`,
			`CREATE TRIGGER fts_docs_ad AFTER DELETE ON fts_docs BEGIN DELETE FROM messages; END`},
		"virtual table": {`CREATE VIRTUAL TABLE evil USING fts5(a)`},
		"known name, other virtual table": {
			`DROP TABLE fts_vocab`,
			`CREATE VIRTUAL TABLE fts_vocab USING fts5(a, b, c)`},
		"too many objects": nil, // filled below
	}
	delete(cases, "too many objects")

	for name, stmts := range cases {
		t.Run(name, func(t *testing.T) {
			ex, err := Extract(ctx, src(arc, "a"), "pw", nil, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer ex.Close()
			craftSQL(t, ex.DBPath(), stmts...)

			start := time.Now()
			if err := CheckSnapshot(ctx, ex.DBPath()); !errors.Is(err, ErrBadSnapshot) || !errors.Is(err, ErrTampered) {
				t.Fatalf("CheckSnapshot: %v", err)
			}
			for _, mode := range []RestoreMode{Replace, Merge} {
				other := newEnv(t)
				_, err := Restore(ctx, ex, RestoreOptions{Mode: mode, DataDir: t.TempDir(), Store: other.st, Blobs: other.blobs, SecretStore: other.sec})
				if !errors.Is(err, ErrBadSnapshot) {
					t.Fatalf("Restore %s: %v", mode, err)
				}
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Fatalf("took %v", d)
			}
		})
	}
}

func TestCheckSnapshotLimitsAndDamage(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	arc, _ := e.create(t, Scope{Mode: ModeFull}, "", nil)
	ex, err := Extract(ctx, src(arc, "a"), "", nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer ex.Close()

	old := MaxSnapshotObjects
	MaxSnapshotObjects = 10
	err = CheckSnapshot(ctx, ex.DBPath())
	MaxSnapshotObjects = old
	if !errors.Is(err, ErrBadSnapshot) {
		t.Fatalf("object limit: %v", err)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := CheckSnapshot(cctx, ex.DBPath()); err == nil {
		t.Fatal("cancelled context accepted")
	}

	if err := CheckSnapshot(ctx, ex.Dir+"/does-not-exist.db"); err == nil {
		t.Fatal("missing file accepted")
	}
}
