// SPDX-License-Identifier: AGPL-3.0-or-later

// Package update looks up the newest TuxMail release on GitHub and offers the
// pieces the update needs: version comparison, the names of the release
// assets and the SHA-256 check against checksums.txt.
//
// The server only asks and shows ("version X available"). Installing is done
// by the root helper tuxmail-update (deploy/systemd/tuxmail-update.sh), which
// repeats the version and checksum rules in shell; the two must stay in step.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Repo is the only repository releases are taken from.
	Repo = "Midas1989/tuxmail"
	// DefaultAPIBase is the GitHub API (tests point it at an httptest server).
	DefaultAPIBase = "https://api.github.com"
	// DefaultCacheTTL is how long a check result is reused.
	DefaultCacheTTL = 6 * time.Hour
	// failureTTL is how long a failed check is reused, so that an unreachable
	// GitHub is not asked on every page view.
	failureTTL = 10 * time.Minute
	// minRefresh is the shortest interval between two real requests, however
	// often a refresh is demanded.
	minRefresh = time.Minute
	userAgent  = "TuxMail-Update"
	maxBody    = 1 << 20
)

// ReleaseURL is the public page of a release (built here, never taken from
// the API answer).
func ReleaseURL(version string) string {
	return "https://github.com/" + Repo + "/releases/tag/v" + version
}

// Version is a parsed MAJOR.MINOR.PATCH[-pre] version.
type Version struct {
	Major, Minor, Patch int
	// Pre is the pre-release part ("dev.abc1234"), empty for a release.
	Pre string
}

var versionRe = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

// ParseVersion parses "1.2.3", "v1.2.3" and "1.2.3-dev.abc". Anything else
// (including "dev") is not a version.
func ParseVersion(s string) (Version, bool) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}, false
	}
	var v Version
	nums := [3]*int{&v.Major, &v.Minor, &v.Patch}
	for i, p := range nums {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Version{}, false
		}
		*p = n
	}
	v.Pre = m[4]
	return v, true
}

// IsRelease reports whether v has no pre-release part.
func (v Version) IsRelease() bool { return v.Pre == "" }

func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// Compare orders the numeric part only: -1, 0 or 1. A pre-release sorts below
// its release (1.2.0-dev < 1.2.0); two pre-releases of the same number are
// equal, they are never offered an update from.
func Compare(a, b Version) int {
	for _, d := range [3]int{a.Major - b.Major, a.Minor - b.Minor, a.Patch - b.Patch} {
		if d != 0 {
			if d < 0 {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.Pre == "" && b.Pre != "":
		return 1
	case a.Pre != "" && b.Pre == "":
		return -1
	}
	return 0
}

// Newer reports whether latest is a release newer than current. A development
// build (a pre-release such as 1.2.0-dev.abc1234, or an unparsable name like
// "dev") never gets an update offered: it is not built from a release.
// devBuild tells these cases apart from "up to date".
func Newer(current, latest string) (newer, devBuild bool) {
	cur, ok := ParseVersion(current)
	if !ok || !cur.IsRelease() {
		return false, true
	}
	lat, ok := ParseVersion(latest)
	if !ok || !lat.IsRelease() {
		return false, false
	}
	return Compare(lat, cur) > 0, false
}

// AssetName is the server archive of a release for this platform.
func AssetName(version, goos, goarch string) (string, error) {
	v, ok := ParseVersion(version)
	if !ok || !v.IsRelease() {
		return "", fmt.Errorf("update: not a release version: %q", version)
	}
	if goos != "linux" {
		return "", fmt.Errorf("update: no server package for %s", goos)
	}
	switch goarch {
	case "amd64", "arm64":
	default:
		return "", fmt.Errorf("update: no server package for %s", goarch)
	}
	return fmt.Sprintf("tuxmail_%s_linux_%s.tar.gz", v, goarch), nil
}

// Release is the newest published release.
type Release struct {
	Version     string    `json:"version"` // without "v"
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"publishedAt,omitzero"`
}

// Result is what a check brings back; Err is the reason it failed (the last
// good Release stays in Release).
type Result struct {
	Release   Release
	CheckedAt time.Time
	Err       error
}

// Checker asks GitHub for the latest release and remembers the answer.
type Checker struct {
	// Client defaults to a client with a 15 s timeout on the default
	// transport, which goes through the outbound guard of internal/netguard.
	Client *http.Client
	// APIBase defaults to DefaultAPIBase.
	APIBase string
	// TTL defaults to DefaultCacheTTL.
	TTL time.Duration
	// Now defaults to time.Now.
	Now func() time.Time

	mu      sync.Mutex
	last    Result
	fetched time.Time
	have    bool
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Latest returns the cached result or asks GitHub. refresh asks again unless
// the last request is less than a minute old.
func (c *Checker) Latest(ctx context.Context, refresh bool) Result {
	c.mu.Lock()
	defer c.mu.Unlock()
	ttl := c.TTL
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	now := c.now()
	if c.have {
		age := now.Sub(c.fetched)
		switch {
		case age >= 0 && age < minRefresh:
			return c.last
		case !refresh && age >= 0 && c.last.Err == nil && age < ttl:
			return c.last
		case !refresh && age >= 0 && c.last.Err != nil && age < failureTTL:
			return c.last
		}
	}
	rel, err := c.fetch(ctx)
	res := Result{Release: c.last.Release, CheckedAt: now, Err: err}
	if err == nil {
		res.Release = rel
	}
	c.last, c.fetched, c.have = res, now, true
	return res
}

type apiRelease struct {
	TagName     string    `json:"tag_name"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
}

// ErrNoRelease means the answer held no usable stable release.
var ErrNoRelease = errors.New("update: no stable release found")

func (c *Checker) fetch(ctx context.Context) (Release, error) {
	base := c.APIBase
	if base == "" {
		base = DefaultAPIBase
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("update: release check: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return Release{}, fmt.Errorf("update: release check: %s", resp.Status)
	}
	var raw apiRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&raw); err != nil {
		return Release{}, fmt.Errorf("update: release check: %w", err)
	}
	v, ok := ParseVersion(raw.TagName)
	if raw.Draft || raw.Prerelease || !ok || !v.IsRelease() || !strings.HasPrefix(raw.TagName, "v") {
		return Release{}, ErrNoRelease
	}
	return Release{Version: v.String(), URL: ReleaseURL(v.String()), PublishedAt: raw.PublishedAt}, nil
}

// ParseChecksums reads sha256sum output ("<hex>  <name>", "<hex> *<name>")
// into name -> lowercase hex. Malformed lines are skipped.
func ParseChecksums(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(r, maxBody))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if len(line) < 66 {
			continue
		}
		sum, rest := line[:64], line[64:]
		if _, err := hex.DecodeString(sum); err != nil || (!strings.HasPrefix(rest, "  ") && !strings.HasPrefix(rest, " *")) {
			continue
		}
		out[rest[2:]] = strings.ToLower(sum)
	}
	return out, sc.Err()
}

// VerifyFile compares the SHA-256 of the file at path with want (hex).
func VerifyFile(path, want string) error {
	f, err := os.Open(path) // #nosec G304 -- path of our own download, chosen by the caller
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return fmt.Errorf("update: checksum mismatch for %s", path)
	}
	return nil
}
