// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"regexp"
	"strings"
	"sync"
)

// KnownCode are the triggers and virtual tables TuxMail itself ever created
// (all migrations, current and dropped ones), by object name. The values are
// the statements in the normalised form of NormalizeSchemaSQL. A database that
// is not ours (a backup to restore) must not contain any other trigger or
// virtual table: they run SQL on their own and a crafted one can make every
// statement expensive (audit 2026-11-13 I-3).
type KnownCode struct {
	Triggers      map[string][]string
	VirtualTables map[string][]string
}

var (
	// "CREATE TRIGGER name ... END;" (a trigger body may contain semicolons).
	reTrigger = regexp.MustCompile(`(?is)\bCREATE\s+TRIGGER\s+(?:IF\s+NOT\s+EXISTS\s+)?"?(\w+)"?.*?\bEND\s*;`)
	reVirtual = regexp.MustCompile(`(?is)\bCREATE\s+VIRTUAL\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?"?(\w+)"?[^;]*;`)
	reComment = regexp.MustCompile(`(?m)--[^\n]*$`)
	reSpace   = regexp.MustCompile(`\s+`)

	knownOnce sync.Once
	known     KnownCode
)

// NormalizeSchemaSQL makes a CREATE statement comparable: comments removed,
// whitespace collapsed, "IF NOT EXISTS" and the final semicolon dropped,
// lower case.
func NormalizeSchemaSQL(s string) string {
	s = reComment.ReplaceAllString(s, "")
	s = reSpace.ReplaceAllString(strings.TrimSpace(s), " ")
	s = strings.TrimSuffix(s, ";")
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Replace(s, " if not exists", "", 1)
	return s
}

// KnownSchemaCode returns the triggers and virtual tables of all embedded
// migrations. The result must not be modified.
func KnownSchemaCode() KnownCode {
	knownOnce.Do(func() {
		known = KnownCode{Triggers: map[string][]string{}, VirtualTables: map[string][]string{}}
		ms, err := loadMigrations(migrationFS)
		if err != nil {
			return
		}
		for _, m := range ms {
			body := reComment.ReplaceAllString(m.sql, "")
			for _, x := range reTrigger.FindAllStringSubmatch(body, -1) {
				known.Triggers[strings.ToLower(x[1])] = append(known.Triggers[strings.ToLower(x[1])], NormalizeSchemaSQL(x[0]))
			}
			for _, x := range reVirtual.FindAllStringSubmatch(body, -1) {
				known.VirtualTables[strings.ToLower(x[1])] = append(known.VirtualTables[strings.ToLower(x[1])], NormalizeSchemaSQL(x[0]))
			}
		}
	})
	return known
}
