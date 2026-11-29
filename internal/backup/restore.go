// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Midas1989/Mailclient/internal/domain"
	"github.com/Midas1989/Mailclient/internal/store"
	"github.com/Midas1989/Mailclient/internal/store/blob"
)

// Extracted is a verified archive unpacked into a temporary directory.
type Extracted struct {
	Dir      string
	Manifest *Manifest
	// Blobs is a blob store on the extracted blobs (archive + bases).
	Blobs *blob.Store
}

// Close removes the temporary directory.
func (e *Extracted) Close() error { return os.RemoveAll(e.Dir) }

// DBPath is the extracted database snapshot.
func (e *Extracted) DBPath() string { return filepath.Join(e.Dir, filepath.FromSlash(dbName)) }

// Secrets returns the extracted secrets (nil if the archive has none).
func (e *Extracted) Secrets() (map[string][]byte, error) {
	b, err := os.ReadFile(filepath.Join(e.Dir, secretsName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var enc map[string]string
	if err := json.Unmarshal(b, &enc); err != nil {
		return nil, fmt.Errorf("%w: secrets: %v", ErrTampered, err)
	}
	out := make(map[string][]byte, len(enc))
	for k, v := range enc {
		raw, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return nil, fmt.Errorf("%w: secrets: %v", ErrTampered, err)
		}
		out[k] = raw
	}
	return out, nil
}

// Source is an archive to read (the newest first, then its bases).
type Source struct {
	Open func() (io.ReadCloser, error)
	Name string
}

// FileSource opens a local archive file.
func FileSource(p string) Source {
	return Source{Name: filepath.Base(p), Open: func() (io.ReadCloser, error) { return os.Open(p) }} // #nosec G304 -- backup file chosen by the user
}

// Extract unpacks and verifies an archive and, for incremental archives,
// the blobs of its bases (in any order; matched by manifest id).
func Extract(ctx context.Context, src Source, passphrase string, bases []Source, tempDir string) (*Extracted, error) {
	dir, err := os.MkdirTemp(tempDir, "tuxmail-restore-*")
	if err != nil {
		return nil, err
	}
	ex := &Extracted{Dir: dir}
	fail := func(err error) (*Extracted, error) {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	m, err := extractOne(ctx, src, passphrase, dir, true)
	if err != nil {
		return fail(err)
	}
	ex.Manifest = m
	want := m.BaseID
	seen := map[string]bool{m.ID: true}
	for want != "" {
		found := false
		for _, b := range bases {
			bm, err := peek(b, passphrase)
			if err != nil || bm.ID != want || seen[bm.ID] {
				continue
			}
			if _, err := extractOne(ctx, b, passphrase, dir, false); err != nil {
				return fail(fmt.Errorf("base %s: %w", b.Name, err))
			}
			seen[bm.ID] = true
			want, found = bm.BaseID, true
			break
		}
		if !found {
			return fail(fmt.Errorf("%w (id %s)", ErrMissingBase, want))
		}
	}
	bs, err := blob.New(filepath.Join(dir, "blobs"))
	if err != nil {
		return fail(err)
	}
	ex.Blobs = bs
	for _, h := range m.Blobs {
		if ok, _ := bs.Has(h); !ok {
			if m.Incremental() {
				return fail(fmt.Errorf("%w: blob %s is missing", ErrMissingBase, h))
			}
			return fail(fmt.Errorf("%w: blob %s is missing", ErrTampered, h))
		}
	}
	return ex, nil
}

func peek(src Source, passphrase string) (*Manifest, error) {
	rc, err := src.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return Inspect(rc, passphrase)
}

// extractOne unpacks one archive into dir. full also extracts the regular
// files (db, secrets); bases only contribute blobs.
func extractOne(ctx context.Context, src Source, passphrase, dir string, full bool) (*Manifest, error) {
	lim := &extractLimits{total: MaxExtractBytes}
	rc, err := src.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	ar, err := openReader(rc, passphrase)
	if err != nil {
		return nil, err
	}
	defer ar.close()
	m, err := ar.manifest()
	if err != nil {
		return nil, err
	}
	sums := map[string]FileEntry{}
	for _, f := range m.Files {
		sums[f.Path] = f
	}
	if err := lim.checkManifest(m); err != nil {
		return nil, err
	}
	got := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := ar.next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := path.Clean(h.Name)
		// filepath.IsLocal rejects "..", absolute, drive and UNC paths;
		// backslashes would be separators on Windows (zip-slip, AUDIT-C).
		if h.Typeflag != '0' && h.Typeflag != 0 || strings.HasPrefix(name, "..") || strings.HasPrefix(name, "/") ||
			strings.Contains(name, `\`) || !filepath.IsLocal(filepath.FromSlash(name)) {
			return nil, fmt.Errorf("%w: unexpected entry %q", ErrTampered, h.Name)
		}
		switch {
		case strings.HasPrefix(name, blobPrefix):
			hash := path.Base(name)
			if !blob.ValidHash(hash) || name != blobPrefix+hash[0:2]+"/"+hash[2:4]+"/"+hash {
				return nil, fmt.Errorf("%w: bad blob entry %q", ErrTampered, name)
			}
			dst := filepath.Join(dir, "blobs", hash[0:2], hash[2:4], hash)
			if err := writeEntry(dst, ar, h.Size, MaxBlobEntryBytes, lim); err != nil {
				return nil, err
			}
			if err := verifyBlob(dst, hash); err != nil {
				return nil, err
			}
		case !full:
			// Bases only contribute blobs; the rest is read (to advance
			// the stream) but never stored. It still counts against the
			// extraction limits.
			if err := copyLimited(io.Discard, ar, h.Size, MaxExtractBytes, lim); err != nil {
				return nil, err
			}
		default:
			fe, ok := sums[name]
			if !ok {
				return nil, fmt.Errorf("%w: %q is not listed in the manifest", ErrTampered, name)
			}
			// The header size must equal the manifest size BEFORE anything
			// is written (NC-03).
			if h.Size != fe.Size {
				return nil, fmt.Errorf("%w: size of %s does not match the manifest", ErrTampered, name)
			}
			dst := filepath.Join(dir, filepath.FromSlash(name))
			if err := writeEntry(dst, ar, h.Size, MaxExtractBytes, lim); err != nil {
				return nil, err
			}
			sum, size, err := fileSum(dst)
			if err != nil {
				return nil, err
			}
			if sum != fe.SHA256 || size != fe.Size {
				return nil, fmt.Errorf("%w: checksum of %s does not match", ErrTampered, name)
			}
			got[name] = true
		}
	}
	if full {
		for _, f := range m.Files {
			if !got[f.Path] {
				return nil, fmt.Errorf("%w: %s is missing", ErrTampered, f.Path)
			}
		}
	}
	return m, nil
}

// Extraction limits (NC-03). A restore unpacks an archive that may come from
// an untrusted uploader into a temporary directory; without bounds a few KiB
// of zstd expand into gigabytes of disk. The variables are exported so
// operators and tests can adjust them.
var (
	// MaxExtractBytes bounds the bytes one archive may expand to (and the
	// size of any single non-blob entry): twice the upload limit of the app
	// (8 GiB, app.MaxIOUpload).
	MaxExtractBytes int64 = 16 << 30
	// MaxBlobEntryBytes bounds a single blob entry (a stored zstd file of
	// one message; the largest importable message is 256 MiB).
	MaxBlobEntryBytes int64 = 512 << 20
	// MaxServerRestoreBytes bounds RestoreServer, which restores a whole
	// data directory for an administrator (no uploader involved).
	MaxServerRestoreBytes int64 = 1 << 40
	// ExpansionSlack and MaxExpansionRatio bound how far an archive may
	// expand relative to the compressed bytes read so far: out <= slack +
	// ratio*in. Real data stays far below (SQLite ~5-20x, blobs are
	// already compressed); a zero-filled bomb is stopped early.
	ExpansionSlack    int64 = 32 << 20
	MaxExpansionRatio int64 = 1000
)

// ErrTooLarge is wrapped (together with ErrTampered) when an archive exceeds
// the extraction limits.
var ErrTooLarge = errors.New("backup: archive expands beyond the extraction limits")

func tooLarge(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", ErrTampered, ErrTooLarge, fmt.Sprintf(format, args...))
}

// extractLimits is the running account of one archive extraction.
type extractLimits struct {
	total int64 // bytes the archive may expand to
	used  int64 // bytes written/read so far
}

// checkManifest rejects a manifest that already declares more than allowed.
func (l *extractLimits) checkManifest(m *Manifest) error {
	var sum int64
	for _, f := range m.Files {
		if f.Size < 0 || f.Size > l.total || sum > l.total-f.Size {
			return tooLarge("%s declares %d bytes", f.Path, f.Size)
		}
		sum += f.Size
	}
	return nil
}

// reserve accounts for an entry of the declared size before it is copied.
func (l *extractLimits) reserve(name string, size, entryMax int64) error {
	switch {
	case size < 0:
		return fmt.Errorf("%w: negative size for %s", ErrTampered, name)
	case size > entryMax:
		return tooLarge("%s declares %d bytes (limit %d)", name, size, entryMax)
	case size > l.total-l.used:
		return tooLarge("%s would exceed the %d byte total", name, l.total)
	}
	return nil
}

// copyLimited copies exactly size bytes of the current entry. The declared
// size is checked against the limits first; while copying, the bytes written
// are held against the compressed bytes consumed (expansion ratio).
func copyLimited(dst io.Writer, ar *reader, size, entryMax int64, l *extractLimits) error {
	if err := l.reserve("entry", size, entryMax); err != nil {
		return err
	}
	buf := make([]byte, 256<<10)
	var n int64
	src := io.LimitReader(ar.tr, size)
	for {
		k, rerr := src.Read(buf)
		if k > 0 {
			if _, werr := dst.Write(buf[:k]); werr != nil {
				return werr
			}
			n += int64(k)
			l.used += int64(k)
			if ar.in != nil && l.used > ExpansionSlack+MaxExpansionRatio*ar.in.n.Load() {
				return tooLarge("archive expands by more than %dx", MaxExpansionRatio)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fmt.Errorf("%w: %v", ErrTampered, rerr)
		}
	}
	if n != size {
		return fmt.Errorf("%w: truncated entry", ErrTampered)
	}
	return nil
}

func writeEntry(dst string, ar *reader, size, entryMax int64, l *extractLimits) error {
	// Reject oversized entries before a file is even created.
	if err := l.reserve(filepath.Base(dst), size, entryMax); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- entry name was checked with IsLocal and is joined to the temporary extraction directory
	if err != nil {
		return err
	}
	err = copyLimited(f, ar, size, entryMax, l)
	cerr := f.Close()
	if err != nil {
		return err
	}
	return cerr
}

// verifyBlob decompresses a blob file and compares its content hash.
func verifyBlob(p, hash string) error {
	bs, err := blob.New(filepath.Dir(filepath.Dir(filepath.Dir(p))))
	if err != nil {
		return err
	}
	rc, err := bs.Open(hash)
	if err != nil {
		return fmt.Errorf("%w: blob %s: %v", ErrTampered, hash, err)
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return fmt.Errorf("%w: blob %s: %v", ErrTampered, hash, err)
	}
	if hex.EncodeToString(h.Sum(nil)) != hash {
		return fmt.Errorf("%w: blob %s has wrong content", ErrTampered, hash)
	}
	return nil
}

// Verify reads a complete archive (and its bases) and checks every checksum.
func Verify(ctx context.Context, src Source, passphrase string, bases []Source, tempDir string) (*Manifest, error) {
	ex, err := Extract(ctx, src, passphrase, bases, tempDir)
	if err != nil {
		return nil, err
	}
	defer ex.Close()
	return ex.Manifest, nil
}

// ==== restore ==================================================================

// RestoreMode decides how the backup is applied.
type RestoreMode string

const (
	// Replace rebuilds the data directory from the backup.
	Replace RestoreMode = "replace"
	// Merge adds accounts and settings of the backup to the existing data.
	Merge RestoreMode = "merge"
)

// RestoreOptions configure Restore.
type RestoreOptions struct {
	Mode RestoreMode
	// Accounts limits the restore to these accounts of the backup (ids as in
	// the manifest; empty: all).
	Accounts []int64
	// ConfigOnly restores accounts, identities, signatures and settings but
	// no mail, calendar or contact data.
	ConfigOnly bool
	// Secrets restores the credentials if the archive has them.
	Secrets bool

	// Replace: the data directory (the store must be closed). The previous
	// database is kept as tuxmail.db.before-restore-<time>.
	DataDir string
	// Merge: the live store, blob store and secret store.
	Store       *store.Store
	Blobs       *blob.Store
	SecretStore domain.SecretStore
	// OnMessage is called for every merged message (e.g. to index it).
	OnMessage func(ctx context.Context, messageID int64)
	Now       func() time.Time
}

// RestoreResult reports what was restored.
type RestoreResult struct {
	Mode     RestoreMode `json:"mode"`
	Accounts int         `json:"accounts"`
	Messages int         `json:"messages"`
	Blobs    int         `json:"blobs"`
	Secrets  int         `json:"secrets"`
	// KeysUntrusted counts certificates and keys of the backup that were
	// merged without their trust (M-5); KeysSkipped counts own keys and
	// private keys that a merge does not import.
	KeysUntrusted   int            `json:"keysUntrusted,omitempty"`
	KeysSkipped     int            `json:"keysSkipped,omitempty"`
	Counts          map[string]int `json:"counts,omitempty"`
	SchemaFrom      int            `json:"schemaFrom"`
	SchemaTo        int            `json:"schemaTo"`
	Warnings        []string       `json:"warnings,omitempty"`
	RestartRequired bool           `json:"restartRequired,omitempty"`
}

// Restore applies an extracted archive.
func Restore(ctx context.Context, ex *Extracted, opts RestoreOptions) (*RestoreResult, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if ex.Manifest.Server {
		return nil, errors.New("backup: this is a full-server backup; use RestoreServer")
	}
	res := &RestoreResult{Mode: opts.Mode, SchemaFrom: ex.Manifest.SchemaVersion, Counts: map[string]int{}}
	if ex.Manifest.HasMessenger() {
		res.Warnings = append(res.Warnings, "messenger")
	}
	switch opts.Mode {
	case Replace:
		return res, restoreReplace(ctx, ex, opts, res)
	case Merge:
		return res, restoreMerge(ctx, ex, opts, res)
	}
	return nil, fmt.Errorf("backup: unknown restore mode %q", opts.Mode)
}

func restoreReplace(ctx context.Context, ex *Extracted, opts RestoreOptions, res *RestoreResult) error {
	if opts.DataDir == "" {
		return errors.New("backup: replace needs the data directory")
	}
	if err := os.MkdirAll(opts.DataDir, 0o700); err != nil {
		return err
	}
	// Prepare the new database next to the extracted one (schema
	// migration, account selection) before touching the data directory.
	if err := CheckSnapshot(ctx, ex.DBPath()); err != nil {
		return err
	}
	src, err := store.Open(ctx, ex.DBPath())
	if err != nil {
		return fmt.Errorf("backup: open snapshot: %w", err)
	}
	if v, err := src.SchemaVersion(ctx); err == nil {
		res.SchemaTo = v
	}
	if len(opts.Accounts) > 0 {
		if _, err := src.DB().ExecContext(ctx, `DELETE FROM accounts WHERE id NOT IN (`+placeholders(len(opts.Accounts))+`)`, idArgs(opts.Accounts)...); err != nil {
			_ = src.Close()
			return err
		}
	}
	if opts.ConfigOnly {
		for _, q := range []string{`DELETE FROM messages`, `DELETE FROM chats`, `DELETE FROM cal_objects`, `DELETE FROM contacts`, `DELETE FROM conversations`} {
			if _, err := src.DB().ExecContext(ctx, q); err != nil {
				_ = src.Close()
				return err
			}
		}
	}
	accs, _ := src.ListAccounts(ctx)
	res.Accounts = len(accs)
	_ = src.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM messages`).Scan(&res.Messages)
	prepared := filepath.Join(ex.Dir, "prepared.db")
	if err := src.Backup(ctx, prepared); err != nil {
		_ = src.Close()
		return err
	}
	_ = src.Close()

	dbPath := filepath.Join(opts.DataDir, "tuxmail.db")
	if _, err := os.Stat(dbPath); err == nil {
		keep := dbPath + ".before-restore-" + opts.Now().UTC().Format("20060102-150405")
		if err := os.Rename(dbPath, keep); err != nil {
			return err
		}
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(dbPath + suffix)
	}
	if err := moveFile(prepared, dbPath); err != nil {
		return err
	}
	bs, err := blob.New(filepath.Join(opts.DataDir, "blobs"))
	if err != nil {
		return err
	}
	n, err := copyBlobs(ex.Blobs, bs, ex.Manifest.Blobs)
	res.Blobs = n
	if err != nil {
		return err
	}
	if opts.Secrets && opts.SecretStore != nil {
		sec, err := ex.Secrets()
		if err != nil {
			return err
		}
		for k, v := range sec {
			if err := opts.SecretStore.Set(k, v); err != nil {
				res.Warnings = append(res.Warnings, "secret "+k+": "+err.Error())
				continue
			}
			res.Secrets++
		}
	}
	return nil
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src) // #nosec G304 -- paths inside TuxMail's own temporary and data directories
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- paths inside TuxMail's own temporary and data directories
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyBlobs(from, to *blob.Store, hashes []string) (int, error) {
	n := 0
	for _, h := range hashes {
		if ok, _ := to.Has(h); ok {
			continue
		}
		rc, err := from.Open(h)
		if err != nil {
			return n, err
		}
		_, err = to.Put(rc)
		_ = rc.Close()
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// restoreMerge adds the selected accounts (with identities, folders,
// messages, calendars and address books) and missing settings to the
// live store. Ids are remapped; nothing existing is overwritten.
func restoreMerge(ctx context.Context, ex *Extracted, opts RestoreOptions, res *RestoreResult) error {
	if opts.Store == nil {
		return errors.New("backup: merge needs the live store")
	}
	if err := CheckSnapshot(ctx, ex.DBPath()); err != nil {
		return err
	}
	src, err := store.Open(ctx, ex.DBPath())
	if err != nil {
		return fmt.Errorf("backup: open snapshot: %w", err)
	}
	defer src.Close()
	if v, err := src.SchemaVersion(ctx); err == nil {
		res.SchemaTo = v
	}
	dst := opts.Store
	var secrets map[string][]byte
	if opts.Secrets {
		if secrets, err = ex.Secrets(); err != nil {
			return err
		}
	}
	// Signatures (shared by identities).
	sigMap := map[int64]int64{}
	sigs, err := src.ListSignatures(ctx)
	if err != nil {
		return err
	}
	have, _ := dst.ListSignatures(ctx)
	for _, s := range sigs {
		// Signature images live in the blob store.
		if opts.Blobs != nil && ex.Blobs != nil && len(s.Images) > 0 {
			hashes := make([]string, 0, len(s.Images))
			for _, im := range s.Images {
				if ok, _ := ex.Blobs.Has(im.BlobHash); ok {
					hashes = append(hashes, im.BlobHash)
				}
			}
			if _, err := copyBlobs(ex.Blobs, opts.Blobs, hashes); err != nil {
				return err
			}
		}
		var id int64
		for _, h := range have {
			if h.Name == s.Name && h.HTML == s.HTML && h.Plain == s.Plain {
				id = h.ID
			}
		}
		if id == 0 {
			old := s.ID
			s.ID = 0
			if id, err = dst.CreateSignature(ctx, s); err != nil {
				return err
			}
			s.ID = old
		}
		sigMap[s.ID] = id
	}
	accs, err := src.ListAccounts(ctx)
	if err != nil {
		return err
	}
	existing, _ := dst.ListAccounts(ctx)
	for _, acc := range accs {
		if len(opts.Accounts) > 0 && !slices.Contains(opts.Accounts, acc.ID) {
			continue
		}
		oldID, oldRef := acc.ID, acc.SecretRef
		acc.ID, acc.SecretRef, acc.SortOrder = 0, "", len(existing)+res.Accounts
		newID, err := dst.CreateAccount(ctx, acc)
		if err != nil {
			return err
		}
		res.Accounts++
		if v, ok := secrets[oldRef]; ok && oldRef != "" && opts.SecretStore != nil {
			ref := fmt.Sprintf("account:%d", newID)
			if err := opts.SecretStore.Set(ref, v); err == nil {
				acc.ID, acc.SecretRef = newID, ref
				if err := dst.UpdateAccount(ctx, acc); err != nil {
					return err
				}
				res.Secrets++
			}
		}
		folderMap, err := mergeFolders(ctx, src, dst, oldID, newID)
		if err != nil {
			return err
		}
		ids, err := src.ListIdentities(ctx, oldID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			sent, drafts, _ := src.IdentityFolders(ctx, id.ID)
			id.ID, id.AccountID = 0, newID
			id.DefaultSignatureID, id.ReplySignatureID = sigMap[id.DefaultSignatureID], sigMap[id.ReplySignatureID]
			id.SMTPAccountID = 0
			nid, err := dst.CreateIdentity(ctx, id)
			if err != nil {
				return err
			}
			_ = dst.SetIdentityFolders(ctx, nid, folderMap[sent], folderMap[drafts])
		}
		if !opts.ConfigOnly {
			n, err := mergeMessages(ctx, src, dst, ex.Blobs, opts, oldID, newID, folderMap)
			res.Messages += n
			if err != nil {
				return err
			}
			if err := mergePIM(ctx, src, dst, oldID, newID, res); err != nil {
				return err
			}
		}
	}
	if !opts.ConfigOnly && len(opts.Accounts) == 0 {
		if err := mergePIM(ctx, src, dst, 0, 0, res); err != nil {
			return err
		}
	}
	// Settings and workflows that do not exist yet.
	// Workflows from a backup must be confirmed again before they may run
	// external actions (webhook, send, ...): external_confirmed is reset
	// (AUDIT-C).
	//
	// M-5: a merged backup must not grant trust. S/MIME certificates come in
	// untrusted (source 'backup'), PGP trust is capped at "unknown", and
	// own keys with their private-key references are not imported at all
	// (a full restore of the own backup is the Replace mode).
	for _, q := range []struct{ table, cols, sel, where, downgraded string }{
		{"app_settings", "key, value_json, updated_at", "key, value_json, updated_at", "", ""},
		{"smime_certs", "fingerprint, email, subject, issuer, not_before, not_after, der, own, trusted, source, secret_ref, created_at", "fingerprint, email, subject, issuer, not_before, not_after, der, 0, 0, 'backup', NULL, created_at",
			"own = 0 AND (secret_ref IS NULL OR secret_ref = '')", "trusted <> 0"},
		{"pgp_keys", "fingerprint, email, user_id, public_key, source, secret_ref, created_at, updated_at", "fingerprint, email, user_id, public_key, 'manual', NULL, created_at, updated_at",
			"source <> 'own' AND (secret_ref IS NULL OR secret_ref = '')", ""},
		{"pgp_trust", "address, fingerprint, level, source, first_seen, last_seen, verified_at, seen_count", "address, fingerprint, 'unknown', 'manual', first_seen, last_seen, NULL, seen_count",
			"source <> 'own' AND fingerprint NOT IN (SELECT fingerprint FROM pgp_keys WHERE source = 'own' OR secret_ref <> '')", "level <> 'unknown'"},
		{"workflows", "id, name, enabled, yaml, external_confirmed, created_at, updated_at", "id, name, enabled, yaml, 0, created_at, updated_at", "", ""},
	} {
		where := ""
		if q.where != "" {
			where = ` WHERE ` + q.where
			var total, kept int
			_ = src.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+q.table).Scan(&total)      // #nosec G202 -- constants above
			_ = src.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+q.table+where).Scan(&kept) // #nosec G202 -- constants above
			res.KeysSkipped += total - kept
		}
		if q.downgraded != "" {
			var n int
			_ = src.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+q.table+` WHERE (`+q.downgraded+`)`+strings.Replace(where, " WHERE ", " AND ", 1)).Scan(&n) // #nosec G202 -- constants above
			res.KeysUntrusted += n
		}
		rows, err := src.DB().QueryContext(ctx, `SELECT `+q.sel+` FROM `+q.table+where) // #nosec G202 -- table and column lists are constants above
		if err != nil {
			continue
		}
		cols := strings.Split(q.cols, ", ")
		var batch [][]any
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if rows.Scan(ptrs...) == nil {
				batch = append(batch, vals)
			}
		}
		_ = rows.Close()
		for _, vals := range batch {
			r, err := dst.DB().ExecContext(ctx, `INSERT OR IGNORE INTO `+q.table+`(`+q.cols+`) VALUES (`+placeholders(len(cols))+`)`, vals...)
			if err == nil {
				if n, _ := r.RowsAffected(); n > 0 {
					res.Counts[q.table]++
				}
			}
		}
	}
	// M-5: private keys (OpenPGP, S/MIME) are not imported by a merge.
	for ref := range secrets {
		if strings.HasPrefix(ref, "pgp:") || strings.HasPrefix(ref, "smime:") {
			res.KeysSkipped++
		}
	}
	if v, ok := secrets["ai:api-key"]; ok && opts.SecretStore != nil {
		if _, err := opts.SecretStore.Get("ai:api-key"); err != nil {
			if opts.SecretStore.Set("ai:api-key", v) == nil {
				res.Secrets++
			}
		}
	}
	return nil
}

func mergeFolders(ctx context.Context, src, dst *store.Store, oldAcc, newAcc int64) (map[int64]int64, error) {
	folders, err := src.ListFolders(ctx, oldAcc)
	if err != nil {
		return nil, err
	}
	m := map[int64]int64{}
	// Parents first: repeat until all are placed.
	pending := folders
	for len(pending) > 0 {
		var next []domain.Folder
		for _, f := range pending {
			if f.ParentID != 0 && m[f.ParentID] == 0 {
				next = append(next, f)
				continue
			}
			old := f.ID
			st, _ := src.FolderSyncState(ctx, old)
			f.ID, f.AccountID, f.ParentID = 0, newAcc, m[f.ParentID]
			id, err := dst.UpsertFolder(ctx, f)
			if err != nil {
				return nil, err
			}
			m[old] = id
			if st != "" {
				_ = dst.SetFolderSyncState(ctx, id, st)
			}
		}
		if len(next) == len(pending) {
			break // broken parent chain
		}
		pending = next
	}
	return m, nil
}

func mergeMessages(ctx context.Context, src, dst *store.Store, blobs *blob.Store, opts RestoreOptions, oldAcc, newAcc int64, folderMap map[int64]int64) (int, error) {
	n := 0
	for oldFolder, newFolder := range folderMap {
		for off := 0; ; off += 500 {
			ms, err := src.ListMessagesInFolder(ctx, oldFolder, 500, off)
			if err != nil {
				return n, err
			}
			for _, msg := range ms {
				if err := ctx.Err(); err != nil {
					return n, err
				}
				locs, _ := src.Locations(ctx, msg.ID)
				addrs, _ := src.MessageAddresses(ctx, msg.ID)
				oldID := msg.ID
				msg.ID, msg.AccountID, msg.ConversationID = 0, newAcc, 0
				id, created, err := dst.UpsertMessage(ctx, msg)
				if err != nil {
					return n, err
				}
				for _, l := range locs {
					if l.FolderID == oldFolder {
						if err := dst.AddLocation(ctx, store.Location{MessageID: id, FolderID: newFolder, RemoteRef: l.RemoteRef}); err != nil {
							return n, err
						}
					}
				}
				if !created {
					continue
				}
				for i := range addrs {
					addrs[i].PersonID = 0
				}
				if err := dst.SetMessageAddresses(ctx, id, addrs); err != nil {
					return n, err
				}
				if msg.BlobHash != "" && opts.Blobs != nil {
					if _, err := copyBlobs(blobs, opts.Blobs, []string{msg.BlobHash}); err != nil {
						return n, err
					}
				}
				_ = oldID
				n++
				if opts.OnMessage != nil {
					opts.OnMessage(ctx, id)
				}
			}
			if len(ms) < 500 {
				break
			}
		}
		_, _, _ = dst.RefreshFolderCounts(ctx, newFolder)
	}
	return n, nil
}

// mergePIM copies the calendars and address books of an account (0: the
// local ones) with their objects.
func mergePIM(ctx context.Context, src, dst *store.Store, oldAcc, newAcc int64, res *RestoreResult) error {
	cals, err := src.ListAccountCalendars(ctx, oldAcc)
	if err != nil {
		return err
	}
	for _, c := range cals {
		objs, err := src.ListCalObjects(ctx, c.ID)
		if err != nil {
			return err
		}
		c.ID, c.AccountID, c.SyncToken = 0, newAcc, ""
		if newAcc == 0 {
			c.RemoteID = ""
		}
		id, err := dst.CreateCalendar(ctx, c)
		if err != nil {
			return err
		}
		for _, o := range objs {
			o.ID, o.CalendarID = 0, id
			if _, _, err := dst.UpsertCalObject(ctx, o); err != nil {
				return err
			}
			res.Counts["events"]++
		}
	}
	books, err := src.ListAccountAddressbooks(ctx, oldAcc)
	if err != nil {
		return err
	}
	for _, b := range books {
		cs, err := src.ListContacts(ctx, b.ID)
		if err != nil {
			return err
		}
		b.ID, b.AccountID, b.SyncToken = 0, newAcc, ""
		if newAcc == 0 {
			b.RemoteID = ""
		}
		id, err := dst.CreateAddressbook(ctx, b)
		if err != nil {
			return err
		}
		for _, c := range cs {
			c.ID, c.AddressbookID, c.PersonID = 0, id, 0
			if _, _, err := dst.UpsertContact(ctx, c); err != nil {
				return err
			}
			res.Counts["contacts"]++
		}
	}
	return nil
}
