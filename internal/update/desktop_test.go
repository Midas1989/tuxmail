// SPDX-License-Identifier: AGPL-3.0-or-later

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopAssetName(t *testing.T) {
	cases := []struct {
		goos, arch string
		f          Format
		want       string
	}{
		{"windows", "amd64", FormatWindowsSetup, "TuxMail-1.2.3-windows-amd64-setup.exe"},
		{"windows", "arm64", FormatWindowsSetup, "TuxMail-1.2.3-windows-arm64-setup.exe"},
		{"darwin", "arm64", FormatMacDMG, "TuxMail-1.2.3-macos-arm64.dmg"},
		{"darwin", "amd64", FormatMacDMG, "TuxMail-1.2.3-macos-amd64.dmg"},
		{"linux", "amd64", FormatAppImage, "TuxMail-1.2.3-linux-amd64.AppImage"},
		{"linux", "arm64", FormatDeb, "tuxmail_1.2.3-1_arm64.deb"},
		{"linux", "amd64", FormatRPM, "tuxmail-1.2.3-1.x86_64.rpm"},
		{"linux", "arm64", FormatRPM, "tuxmail-1.2.3-1.aarch64.rpm"},
	}
	for _, c := range cases {
		got, err := DesktopAssetName("v1.2.3", c.goos, c.arch, c.f)
		if err != nil || got != c.want {
			t.Errorf("%s/%s/%s: %q, %v; want %q", c.goos, c.arch, c.f, got, err, c.want)
		}
	}
	for _, bad := range []struct {
		v, goos, arch string
		f             Format
	}{
		{"1.2.3", "windows", "amd64", FormatDeb},
		{"1.2.3", "linux", "amd64", FormatMacDMG},
		{"1.2.3", "linux", "386", FormatAppImage},
		{"1.2.3-dev.abc", "linux", "amd64", FormatAppImage},
		{"dev", "linux", "amd64", FormatAppImage},
		{"1.2.3", "linux", "amd64", FormatNone},
	} {
		if n, err := DesktopAssetName(bad.v, bad.goos, bad.arch, bad.f); err == nil {
			t.Errorf("%+v accepted: %q", bad, n)
		}
	}
}

func TestAndroidAssetNames(t *testing.T) {
	n, err := AndroidAssetNames("1.2.3")
	if err != nil || len(n) != 2 || n[0] != "TuxMail-1.2.3-foss.apk" || n[1] != "TuxMail-1.2.3-foss-debug.apk" {
		t.Fatalf("%v %v", n, err)
	}
	if _, err := AndroidAssetNames("x"); err == nil {
		t.Fatal("bad version accepted")
	}
}

func TestDetectFormat(t *testing.T) {
	deb := "NAME=\"Ubuntu\"\nID=ubuntu\nID_LIKE=debian\n"
	rpm := "ID=\"fedora\"\n"
	suse := "ID=opensuse-tumbleweed\nID_LIKE=\"suse opensuse\"\n"
	arch := "ID=arch\n"
	cases := []struct {
		goos, appimage, exe, rel string
		want                     Format
	}{
		{"windows", "", `C:\x\TuxMail.exe`, "", FormatWindowsSetup},
		{"darwin", "", "/Applications/TuxMail.app/Contents/MacOS/tuxmail", "", FormatMacDMG},
		{"linux", "/home/u/TuxMail.AppImage", "/tmp/.mount_x/usr/bin/tuxmail", deb, FormatAppImage},
		{"linux", "", "/usr/bin/tuxmail", deb, FormatDeb},
		{"linux", "", "/usr/bin/tuxmail", rpm, FormatRPM},
		{"linux", "", "/usr/bin/tuxmail", suse, FormatRPM},
		{"linux", "", "/usr/bin/tuxmail", arch, FormatNone},
		{"linux", "", "/home/u/portable/tuxmail", deb, FormatNone},
		{"freebsd", "", "/usr/bin/tuxmail", deb, FormatNone},
	}
	for _, c := range cases {
		if got := DetectFormat(c.goos, c.appimage, c.exe, c.rel); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestInstallCommand(t *testing.T) {
	if got := InstallCommand(FormatDeb, "/home/u/Downloads/a b.deb"); got != "sudo apt install '/home/u/Downloads/a b.deb'" {
		t.Error(got)
	}
	if got := InstallCommand(FormatRPM, "/x/it's.rpm"); got != `sudo dnf install '/x/it'\''s.rpm'` {
		t.Error(got)
	}
	if InstallCommand(FormatAppImage, "/x") != "" {
		t.Error("command for AppImage")
	}
}

// assetServer serves checksums.txt and the given files under /v<version>/.
func assetServer(t *testing.T, version string, files map[string][]byte, sums map[string]string) (*Downloader, *httptest.Server) {
	t.Helper()
	mux := http.NewServeMux()
	var list strings.Builder
	for name, data := range files {
		sum := sums[name]
		if sum == "" {
			h := sha256.Sum256(data)
			sum = hex.EncodeToString(h[:])
		}
		list.WriteString(sum + "  " + name + "\n")
		mux.HandleFunc("/v"+version+"/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(data) })
	}
	mux.HandleFunc("/v"+version+"/checksums.txt", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(list.String())) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return &Downloader{base: srv.URL, extraHosts: map[string]bool{u.Host: true}}, srv
}

func TestFetchVerifies(t *testing.T) {
	data := []byte(strings.Repeat("payload", 1000))
	name := "TuxMail-1.2.3-linux-amd64.AppImage"
	d, _ := assetServer(t, "1.2.3", map[string][]byte{name: data}, nil)
	dir := filepath.Join(t.TempDir(), "up")
	p, err := d.Fetch(context.Background(), "1.2.3", name, dir)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != string(data) || p != filepath.Join(dir, name) {
		t.Fatalf("path %s, %d bytes", p, len(got))
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm()&0o111 != 0 {
		t.Errorf("downloaded file is executable: %v", fi.Mode())
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("leftovers: %v", ents)
	}
}

func TestFetchRejectsBadChecksum(t *testing.T) {
	name := "TuxMail-1.2.3-macos-arm64.dmg"
	d, _ := assetServer(t, "1.2.3", map[string][]byte{name: []byte("evil")}, map[string]string{name: strings.Repeat("0", 64)})
	dir := t.TempDir()
	if _, err := d.Fetch(context.Background(), "1.2.3", name, dir); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("rejected file kept: %v", ents)
	}
}

func TestFetchRejectsOversize(t *testing.T) {
	name := "TuxMail-1.2.3-linux-amd64.AppImage"
	d, _ := assetServer(t, "1.2.3", map[string][]byte{name: make([]byte, 5000)}, nil)
	d.MaxSize = 4096
	dir := t.TempDir()
	if _, err := d.Fetch(context.Background(), "1.2.3", name, dir); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("err = %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("rejected file kept: %v", ents)
	}
}

func TestFetchOversizeWithoutContentLength(t *testing.T) {
	name := "a.dmg"
	big := make([]byte, 5000)
	h := sha256.Sum256(big)
	mux := http.NewServeMux()
	mux.HandleFunc("/v1.2.3/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(hex.EncodeToString(h[:]) + "  " + name + "\n"))
	})
	mux.HandleFunc("/v1.2.3/"+name, func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush() // chunked: no Content-Length
		w.Write(big)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	d := &Downloader{base: srv.URL, extraHosts: map[string]bool{u.Host: true}, MaxSize: 4096}
	if _, err := d.Fetch(context.Background(), "1.2.3", name, t.TempDir()); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("err = %v", err)
	}
}

func TestFetchNeedsChecksumEntry(t *testing.T) {
	d, _ := assetServer(t, "1.2.3", map[string][]byte{"other.dmg": []byte("x")}, nil)
	if _, err := d.Fetch(context.Background(), "1.2.3", "TuxMail-1.2.3-macos-arm64.dmg", t.TempDir()); err == nil || !strings.Contains(err.Error(), "checksums.txt") {
		t.Fatalf("err = %v", err)
	}
}

func TestFetchRefusesBadNamesAndVersions(t *testing.T) {
	d, _ := assetServer(t, "1.2.3", nil, nil)
	for _, n := range []string{"", "../x", "a/b", `a\b`, ".hidden"} {
		if _, err := d.Fetch(context.Background(), "1.2.3", n, t.TempDir()); err == nil {
			t.Errorf("name %q accepted", n)
		}
	}
	if _, err := d.Fetch(context.Background(), "1.2.3-dev.x", "a", t.TempDir()); err == nil {
		t.Error("dev version accepted")
	}
}

func TestFetchRefusesForeignHosts(t *testing.T) {
	// Default downloader: only github.com over https. A redirect to another host is refused.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/file", http.StatusFound)
	}))
	defer redirect.Close()
	ru, _ := url.Parse(redirect.URL)
	d := &Downloader{base: redirect.URL, extraHosts: map[string]bool{ru.Host: true}} // other is not allowed
	if _, err := d.Fetch(context.Background(), "1.2.3", "a.dmg", t.TempDir()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("redirect err = %v", err)
	}
	for _, raw := range []string{"http://github.com/x", "https://evil.example/x", "https://github.com:8443/x", "https://github.com.evil.example/x"} {
		if _, err := (&Downloader{}).get(context.Background(), raw); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
}

func TestReplaceFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "TuxMail.AppImage")
	src := filepath.Join(dir, "src")
	os.WriteFile(target, []byte("old"), 0o755)
	os.WriteFile(src, []byte("new"), 0o600)
	if err := ReplaceFile(src, target); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(target)
	fi, _ := os.Stat(target)
	if string(b) != "new" || fi.Mode().Perm() != 0o755 {
		t.Fatalf("%q %v", b, fi.Mode())
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 2 {
		t.Errorf("leftovers: %v", ents)
	}
	if err := ReplaceFile(src, filepath.Join(dir, "nodir", "x")); err == nil {
		t.Error("replace into missing dir succeeded")
	}
}
