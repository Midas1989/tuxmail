// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Midas1989/Mailclient/internal/store"
)

type updFixture struct {
	a      *App
	hits   *atomic.Int32
	dir    string
	fetch  []string // names asked for
	starts [][]string
}

func newUpdFixture(t *testing.T, version, latest string) *updFixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "tuxmail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &updFixture{hits: new(atomic.Int32), dir: t.TempDir()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		w.Write([]byte(`{"tag_name":"v` + latest + `","published_at":"2026-11-01T10:00:00Z"}`))
	}))
	t.Cleanup(srv.Close)
	f.a = &App{st: st, opts: Options{Mode: ModeDesktop, Version: version}}
	f.a.upd.checker.APIBase = srv.URL
	f.a.upd.cacheDir = filepath.Join(f.dir, "cache")
	f.a.upd.downloadDir = filepath.Join(f.dir, "dl")
	f.a.upd.exe = func() (string, error) { return "/usr/bin/tuxmail", nil }
	f.a.upd.osRelease = func() string { return "ID=debian\n" }
	f.a.upd.goos, f.a.upd.goarch = "linux", "amd64"
	f.a.upd.fetch = func(_ context.Context, v, name, dir string) (string, error) {
		f.fetch = append(f.fetch, v+"/"+name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		p := filepath.Join(dir, name)
		return p, os.WriteFile(p, []byte("pkg"), 0o600)
	}
	f.a.upd.start = func(name string, args ...string) error {
		f.starts = append(f.starts, append([]string{name}, args...))
		return nil
	}
	return f
}

func TestAppUpdateStatusAvailable(t *testing.T) {
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	info, err := f.a.AppUpdateStatus(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Supported || !info.AutoCheck || !info.Available || info.Latest != "1.3.0" || info.Method != "package" || info.Current != "1.2.0" {
		t.Fatalf("%+v", info)
	}
	if !strings.HasSuffix(info.ReleaseURL, "/releases/tag/v1.3.0") {
		t.Errorf("url %s", info.ReleaseURL)
	}
}

func TestAppUpdateStatusUpToDateAndDev(t *testing.T) {
	f := newUpdFixture(t, "1.3.0", "1.3.0")
	if info, _ := f.a.AppUpdateStatus(context.Background(), false); info.Available || info.DevBuild || info.Latest != "1.3.0" {
		t.Fatalf("%+v", info)
	}
	for _, v := range []string{"dev", "1.3.0-dev.abc1234", ""} {
		d := newUpdFixture(t, v, "1.9.0")
		info, _ := d.a.AppUpdateStatus(context.Background(), true)
		if info.Available || !info.DevBuild || d.hits.Load() != 0 {
			t.Errorf("%q: %+v hits %d", v, info, d.hits.Load())
		}
	}
}

func TestAppUpdateAutoOffAsksNothing(t *testing.T) {
	ctx := context.Background()
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	if err := f.a.SetAppUpdateAuto(ctx, false); err != nil {
		t.Fatal(err)
	}
	info, _ := f.a.AppUpdateStatus(ctx, false)
	if info.AutoCheck || info.Latest != "" || f.hits.Load() != 0 {
		t.Fatalf("%+v hits %d", info, f.hits.Load())
	}
	// "Jetzt suchen" still works while the automatic check is off.
	info, _ = f.a.AppUpdateStatus(ctx, true)
	if info.AutoCheck || !info.Available || f.hits.Load() != 1 {
		t.Fatalf("%+v hits %d", info, f.hits.Load())
	}
	if err := f.a.SetAppUpdateAuto(ctx, true); err != nil {
		t.Fatal(err)
	}
	if info, _ = f.a.AppUpdateStatus(ctx, false); !info.AutoCheck {
		t.Fatal("auto not restored")
	}
}

func TestAppUpdateNotInServerMode(t *testing.T) {
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	f.a.opts.Mode = ModeServer
	ctx := context.Background()
	if info, _ := f.a.AppUpdateStatus(ctx, true); info.Supported || f.hits.Load() != 0 {
		t.Fatalf("%+v", info)
	}
	if _, err := f.a.AppUpdateInstall(ctx); err == nil {
		t.Fatal("install in server mode")
	}
	if f.a.SetAppUpdateAuto(ctx, false) == nil || f.a.AppUpdateRestart(ctx) == nil {
		t.Fatal("settings/restart in server mode")
	}
}

func TestAppUpdateInstallDebShowsCommand(t *testing.T) {
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	r, err := f.a.AppUpdateInstall(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(f.dir, "dl", "tuxmail_1.3.0-1_amd64.deb")
	if r.Action != "command" || r.Path != want || r.Command != "sudo apt install '"+want+"'" || len(f.starts) != 0 {
		t.Fatalf("%+v starts %v", r, f.starts)
	}
	f.a.upd.osRelease = func() string { return "ID=fedora\n" }
	if r, err = f.a.AppUpdateInstall(context.Background()); err != nil || !strings.HasPrefix(r.Command, "sudo dnf install ") || !strings.HasSuffix(r.Path, "tuxmail-1.3.0-1.x86_64.rpm") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestAppUpdateInstallPerPlatform(t *testing.T) {
	ctx := context.Background()
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	f.a.upd.goos, f.a.upd.goarch = "windows", "arm64"
	r, err := f.a.AppUpdateInstall(ctx)
	if err != nil || r.Action != "launched" || len(f.starts) != 1 || f.starts[0][0] != filepath.Join(f.dir, "cache", "TuxMail-1.3.0-windows-arm64-setup.exe") {
		t.Fatalf("%+v %v %v", r, err, f.starts)
	}
	f = newUpdFixture(t, "1.2.0", "1.3.0")
	f.a.upd.goos = "darwin"
	r, err = f.a.AppUpdateInstall(ctx)
	if err != nil || r.Action != "opened" || len(f.starts) != 1 || f.starts[0][0] != "open" || !strings.HasSuffix(f.starts[0][1], "TuxMail-1.3.0-macos-amd64.dmg") {
		t.Fatalf("%+v %v %v", r, err, f.starts)
	}
}

func TestAppUpdateInstallAppImageReplaces(t *testing.T) {
	ctx := context.Background()
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	img := filepath.Join(f.dir, "TuxMail.AppImage")
	os.WriteFile(img, []byte("old"), 0o755)
	f.a.upd.appImage = img
	r, err := f.a.AppUpdateInstall(ctx)
	if err != nil || r.Action != "restart" || r.Path != img {
		t.Fatalf("%+v %v", r, err)
	}
	b, _ := os.ReadFile(img)
	if fi, _ := os.Stat(img); string(b) != "pkg" || fi.Mode().Perm() != 0o755 {
		t.Fatalf("%q %v", b, fi.Mode())
	}
	if ents, _ := os.ReadDir(filepath.Join(f.dir, "cache")); len(ents) != 0 {
		t.Errorf("download kept: %v", ents)
	}
	if err := f.a.AppUpdateRestart(ctx); err != nil || len(f.starts) != 1 || f.starts[0][1] != img {
		t.Fatalf("restart %v %v", err, f.starts)
	}
}

func TestAppUpdateInstallRefusesWhenNotNewer(t *testing.T) {
	f := newUpdFixture(t, "1.3.0", "1.3.0")
	if _, err := f.a.AppUpdateInstall(context.Background()); err == nil || len(f.fetch) != 0 {
		t.Fatalf("err %v fetch %v", err, f.fetch)
	}
	g := newUpdFixture(t, "dev", "1.3.0")
	if _, err := g.a.AppUpdateInstall(context.Background()); err == nil || len(g.fetch) != 0 {
		t.Fatalf("dev: err %v fetch %v", err, g.fetch)
	}
}

func TestAppUpdateInstallPortableOpensReleasePage(t *testing.T) {
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	f.a.upd.exe = func() (string, error) { return "/home/u/portable/tuxmail", nil }
	r, err := f.a.AppUpdateInstall(context.Background())
	if err != nil || r.Action != "browser" || !strings.HasSuffix(r.ReleaseURL, "/v1.3.0") || len(f.fetch) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestAppUpdateInstallDownloadError(t *testing.T) {
	f := newUpdFixture(t, "1.2.0", "1.3.0")
	f.a.upd.fetch = func(context.Context, string, string, string) (string, error) { return "", os.ErrPermission }
	if _, err := f.a.AppUpdateInstall(context.Background()); err == nil {
		t.Fatal("download error swallowed")
	}
	if len(f.starts) != 0 {
		t.Fatal("started after a failed download")
	}
}
