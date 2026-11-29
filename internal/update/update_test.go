// SPDX-License-Identifier: AGPL-3.0-or-later

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{"1.2.3": "1.2.3", "v1.2.3": "1.2.3", "1.2.0-dev.abc1234": "1.2.0-dev.abc1234", "0.0.0-dev": "0.0.0-dev", "1.2.3+build5": "1.2.3"} {
		v, ok := ParseVersion(in)
		if !ok || v.String() != want {
			t.Errorf("ParseVersion(%q) = %v %v, want %s", in, v, ok, want)
		}
	}
	for _, in := range []string{"", "dev", "1.2", "1.2.3.4", "01.2.3", "1.2.x", "v", "1.2.3-", "1.2.3 ; rm", "../1.2.3"} {
		if _, ok := ParseVersion(in); ok {
			t.Errorf("ParseVersion(%q) accepted", in)
		}
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		cur, lat   string
		newer, dev bool
	}{
		{"1.2.1", "1.2.2", true, false},
		{"1.2.1", "1.3.0", true, false},
		{"1.2.1", "2.0.0", true, false},
		{"1.9.0", "1.10.0", true, false},
		{"1.2.1", "1.2.1", false, false},
		{"1.2.1", "1.2.0", false, false},
		{"1.2.1", "1.3.0-rc.1", false, false},
		{"1.2.0-dev.abc", "1.2.0", false, true},
		{"0.0.0-dev", "1.2.0", false, true},
		{"dev", "1.2.0", false, true},
		{"1.2.1", "garbage", false, false},
	}
	for _, c := range cases {
		n, d := Newer(c.cur, c.lat)
		if n != c.newer || d != c.dev {
			t.Errorf("Newer(%q,%q) = %v,%v want %v,%v", c.cur, c.lat, n, d, c.newer, c.dev)
		}
	}
}

func TestAssetName(t *testing.T) {
	if n, err := AssetName("1.2.1", "linux", "arm64"); err != nil || n != "tuxmail_1.2.1_linux_arm64.tar.gz" {
		t.Fatal(n, err)
	}
	for _, c := range [][3]string{{"1.2.1", "windows", "amd64"}, {"1.2.1", "linux", "386"}, {"1.2.1-dev", "linux", "amd64"}, {"x", "linux", "amd64"}} {
		if _, err := AssetName(c[0], c[1], c[2]); err == nil {
			t.Errorf("AssetName%v accepted", c)
		}
	}
}

func releaseServer(t *testing.T, status int, body string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/repos/"+Repo+"/releases/latest" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("User-Agent") != "TuxMail-Update" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestCheckerCachesAndRefreshes(t *testing.T) {
	var hits atomic.Int32
	ts := releaseServer(t, 200, `{"tag_name":"v1.3.0","html_url":"https://evil.example/x","published_at":"2026-11-01T10:00:00Z"}`, &hits)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	c := &Checker{APIBase: ts.URL, Now: func() time.Time { return now }}
	ctx := context.Background()

	r := c.Latest(ctx, false)
	if r.Err != nil || r.Release.Version != "1.3.0" {
		t.Fatal(r)
	}
	if r.Release.URL != "https://github.com/Midas1989/tuxmail/releases/tag/v1.3.0" {
		t.Fatal("URL must be built locally, got", r.Release.URL)
	}
	now = now.Add(5 * time.Hour)
	c.Latest(ctx, false)
	if hits.Load() != 1 {
		t.Fatal("within TTL no new request, hits", hits.Load())
	}
	c.Latest(ctx, true)
	if hits.Load() != 2 {
		t.Fatal("refresh after a minute asks again, hits", hits.Load())
	}
	c.Latest(ctx, true)
	if hits.Load() != 2 {
		t.Fatal("refresh is rate limited, hits", hits.Load())
	}
	now = now.Add(7 * time.Hour)
	c.Latest(ctx, false)
	if hits.Load() != 3 {
		t.Fatal("TTL expired, hits", hits.Load())
	}
}

func TestCheckerFailures(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
	}{
		"http error": {500, `oops`},
		"not json":   {200, `<html>`},
		"prerelease": {200, `{"tag_name":"v1.3.0","prerelease":true}`},
		"draft":      {200, `{"tag_name":"v1.3.0","draft":true}`},
		"bad tag":    {200, `{"tag_name":"nightly"}`},
		"pre tag":    {200, `{"tag_name":"v1.3.0-rc.1"}`},
		"no v":       {200, `{"tag_name":"1.3.0"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var hits atomic.Int32
			ts := releaseServer(t, c.status, c.body, &hits)
			ck := &Checker{APIBase: ts.URL}
			r := ck.Latest(context.Background(), false)
			if r.Err == nil || r.Release.Version != "" {
				t.Fatal("expected failure", r)
			}
			ck.Latest(context.Background(), false)
			if hits.Load() != 1 {
				t.Fatal("a failure is cached too, hits", hits.Load())
			}
		})
	}
}

func TestCheckerKeepsLastGoodReleaseOnFailure(t *testing.T) {
	var fail atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "down", 503)
			return
		}
		w.Write([]byte(`{"tag_name":"v1.3.0"}`))
	}))
	defer ts.Close()
	now := time.Now()
	c := &Checker{APIBase: ts.URL, Now: func() time.Time { return now }}
	c.Latest(context.Background(), false)
	fail.Store(true)
	now = now.Add(7 * time.Hour)
	r := c.Latest(context.Background(), false)
	if r.Err == nil || r.Release.Version != "1.3.0" {
		t.Fatal(r)
	}
}

func TestCheckerUnreachable(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	url := ts.URL
	ts.Close()
	c := &Checker{APIBase: url}
	if r := c.Latest(context.Background(), false); r.Err == nil {
		t.Fatal("expected error")
	}
}

func TestParseChecksumsAndVerify(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "tuxmail_1.3.0_linux_amd64.tar.gz")
	if err := os.WriteFile(file, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("payload"))
	good := hex.EncodeToString(sum[:])
	other := strings.Repeat("ab", 32)
	text := good + "  tuxmail_1.3.0_linux_amd64.tar.gz\r\n" +
		strings.ToUpper(other) + " *tuxmail_1.3.0_linux_arm64.tar.gz\n" +
		"short  line\n" + strings.Repeat("zz", 32) + "  bad.tar.gz\n" + good + " nospace.tar.gz\n"
	m, err := ParseChecksums(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["tuxmail_1.3.0_linux_amd64.tar.gz"] != good || m["tuxmail_1.3.0_linux_arm64.tar.gz"] != other {
		t.Fatal(m)
	}
	if err := VerifyFile(file, m["tuxmail_1.3.0_linux_amd64.tar.gz"]); err != nil {
		t.Fatal(err)
	}
	if err := VerifyFile(file, m["tuxmail_1.3.0_linux_arm64.tar.gz"]); err == nil {
		t.Fatal("mismatch accepted")
	}
	if err := VerifyFile(filepath.Join(dir, "missing"), good); err == nil {
		t.Fatal("missing file accepted")
	}
}
