// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/Midas1989/Mailclient/internal/store"
)

// Limits for the check of a backup's database before it is used (audit
// 2026-11-13 I-3; the same idea as the Thunderbird address book import).
// A backup may come from an untrusted uploader: its SQLite file is foreign
// input. A view in place of a table, a trigger or a virtual table of another
// module can make each of the restore's statements arbitrarily expensive.
// Variables so tests can adjust them.
var (
	// SnapshotCheckTimeout bounds the whole check (quick_check reads the file).
	SnapshotCheckTimeout = 10 * time.Minute
	// MaxSnapshotObjects bounds the number of schema objects (tables, indexes,
	// triggers); TuxMail itself has a few hundred.
	MaxSnapshotObjects = 5000
)

// ErrBadSnapshot is returned (wrapping ErrTampered) for a backup database that
// is damaged or contains schema objects TuxMail never creates.
var ErrBadSnapshot = errors.New("backup: the database in the backup is not acceptable")

// CheckSnapshot verifies the database of an extracted backup before anything
// is read from it: it is opened read-only, and the check fails for
//   - a damaged file (PRAGMA quick_check),
//   - views and temp objects,
//   - triggers and virtual tables other than TuxMail's own (by name and text),
//   - an unreasonable number of schema objects,
//
// all under SnapshotCheckTimeout. Restore calls it first.
func CheckSnapshot(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, SnapshotCheckTimeout)
	defer cancel()
	if strings.ContainsAny(path, "?#") {
		return fmt.Errorf("%w: path", ErrBadSnapshot)
	}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "trusted_schema(0)")
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()+"?"+q.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	rows, err := db.QueryContext(ctx, `SELECT type, name, COALESCE(sql, '') FROM sqlite_master LIMIT ?`, MaxSnapshotObjects+1)
	if err != nil {
		return fmt.Errorf("%w: %w: %v", ErrTampered, ErrBadSnapshot, err)
	}
	defer rows.Close()
	known := store.KnownSchemaCode()
	n := 0
	for rows.Next() {
		var typ, name, def string
		if err := rows.Scan(&typ, &name, &def); err != nil {
			return fmt.Errorf("%w: %w: %v", ErrTampered, ErrBadSnapshot, err)
		}
		if n++; n > MaxSnapshotObjects {
			return fmt.Errorf("%w: %w: more than %d schema objects", ErrTampered, ErrBadSnapshot, MaxSnapshotObjects)
		}
		norm := store.NormalizeSchemaSQL(def)
		lname := strings.ToLower(name)
		switch typ {
		case "table":
			if strings.HasPrefix(norm, "create virtual table") && !contains(known.VirtualTables[lname], norm) {
				return fmt.Errorf("%w: %w: virtual table %q", ErrTampered, ErrBadSnapshot, name)
			}
		case "index":
		case "trigger":
			if !contains(known.Triggers[lname], norm) {
				return fmt.Errorf("%w: %w: trigger %q", ErrTampered, ErrBadSnapshot, name)
			}
		default: // view, and anything else
			return fmt.Errorf("%w: %w: %s %q", ErrTampered, ErrBadSnapshot, typ, name)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: %w: %v", ErrTampered, ErrBadSnapshot, err)
	}
	_ = rows.Close()

	var res string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&res); err != nil || res != "ok" {
		if ctx.Err() != nil {
			return fmt.Errorf("%w: %w: check timed out", ErrTampered, ErrBadSnapshot)
		}
		return fmt.Errorf("%w: %w: integrity check: %q %v", ErrTampered, ErrBadSnapshot, res, err)
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
