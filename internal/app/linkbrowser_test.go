// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Midas1989/Mailclient/internal/store"
)

func TestValidateLinkURL(t *testing.T) {
	for _, ok := range []string{"http://example.com", "https://example.com/a?b=c&d=e#f", "HTTPS://Example.com:8443/x"} {
		if _, err := validateLinkURL(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "javascript:alert(1)", "file:///etc/passwd", "ftp://example.com", "mailto:a@b.c", "data:text/html,x",
		"//example.com", "example.com", "https://", "http://exa mple.com", "https://example.com/\n--flag", "https://example.com/\x00", "https://example.com/\x7f", "-https://x"} {
		if _, err := validateLinkURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestCheckBrowserProgram(t *testing.T) {
	d := t.TempDir()
	mk := func(name string, mode os.FileMode) string {
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exe := mk("firefox", 0o755)
	plain := mk("notes.txt", 0o644)
	winexe := mk("chrome.exe", 0o644)
	app := filepath.Join(d, "Safari.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	mk(filepath.Join("Safari.app", "Contents", "Info.plist"), 0o644)
	bare := filepath.Join(d, "Empty.app")
	_ = os.Mkdir(bare, 0o755)

	cases := []struct {
		goos, path string
		ok         bool
	}{
		{"linux", exe, true},
		{"linux", plain, false},
		{"linux", d, false},
		{"linux", filepath.Join(d, "missing"), false},
		{"linux", "firefox", false},
		{"linux", "", false},
		{"linux", app, false},
		{"darwin", app, true},
		{"darwin", bare, false},
		{"darwin", exe, true},
		{"windows", winexe, true},
		{"windows", exe, false},
	}
	for _, c := range cases {
		if err := checkBrowserProgram(c.goos, c.path); (err == nil) != c.ok {
			t.Errorf("%s %s: err=%v want ok=%v", c.goos, c.path, err, c.ok)
		}
	}
}

type lbFixture struct {
	a      *App
	chosen string
	starts [][]string
}

func newLBFixture(t *testing.T, mode string) *lbFixture {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "tuxmail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &lbFixture{a: &App{st: st, opts: Options{Mode: mode}}}
	f.a.lb.goos = "linux"
	f.a.lb.choose = func(context.Context, string) (string, error) { return f.chosen, nil }
	f.a.lb.start = func(name string, args ...string) error {
		f.starts = append(f.starts, append([]string{name}, args...))
		return nil
	}
	return f
}

func TestLinkBrowserChooseAndOpen(t *testing.T) {
	ctx := context.Background()
	f := newLBFixture(t, ModeDesktop)
	d := t.TempDir()
	exe := filepath.Join(d, "firefox")
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	txt := filepath.Join(d, "a.txt")
	_ = os.WriteFile(txt, []byte("x"), 0o644)

	if info, _ := f.a.LinkBrowser(ctx); !info.Supported || info.Path != "" {
		t.Fatalf("initial: %+v", info)
	}
	if r, err := f.a.OpenLink(ctx, "https://example.com/"); err != nil || r != LinkUseDefault || len(f.starts) != 0 {
		t.Fatalf("default: %q %v %v", r, err, f.starts)
	}
	// A non-executable file is not stored.
	f.chosen = txt
	if _, err := f.a.ChooseLinkBrowser(ctx); err == nil {
		t.Fatal("text file accepted")
	}
	if info, _ := f.a.LinkBrowser(ctx); info.Path != "" {
		t.Fatalf("stored %q", info.Path)
	}
	// Cancel keeps the setting.
	f.chosen = ""
	if info, err := f.a.ChooseLinkBrowser(ctx); err != nil || info.Path != "" {
		t.Fatalf("cancel: %+v %v", info, err)
	}
	f.chosen = exe
	info, err := f.a.ChooseLinkBrowser(ctx)
	if err != nil || info.Path != exe || info.Name != "firefox" {
		t.Fatalf("choose: %+v %v", info, err)
	}
	if r, err := f.a.OpenLink(ctx, "https://example.com/?a=1&b=2"); err != nil || r != LinkOpenedCustom {
		t.Fatalf("open: %q %v", r, err)
	}
	if want := [][]string{{exe, "https://example.com/?a=1&b=2"}}; !reflect.DeepEqual(f.starts, want) {
		t.Fatalf("starts %v", f.starts)
	}
	// Bad URLs never reach the program.
	for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd", "https://x/\n"} {
		if _, err := f.a.OpenLink(ctx, bad); err == nil {
			t.Errorf("%q opened", bad)
		}
	}
	if len(f.starts) != 1 {
		t.Fatalf("starts %v", f.starts)
	}
	// A failing start falls back to the default browser.
	f.a.lb.start = func(string, ...string) error { return errors.New("boom") }
	if r, err := f.a.OpenLink(ctx, "https://example.com/"); err != nil || r != LinkUseDefault {
		t.Fatalf("fallback: %q %v", r, err)
	}
	// The program vanished: default.
	_ = os.Remove(exe)
	f.a.lb.start = func(string, ...string) error { t.Fatal("started a missing program"); return nil }
	if r, _ := f.a.OpenLink(ctx, "https://example.com/"); r != LinkUseDefault {
		t.Fatalf("missing: %q", r)
	}
	if err := f.a.ResetLinkBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	if info, _ := f.a.LinkBrowser(ctx); info.Path != "" {
		t.Fatalf("after reset %+v", info)
	}
}

func TestLinkBrowserMacApp(t *testing.T) {
	ctx := context.Background()
	f := newLBFixture(t, ModeDesktop)
	f.a.lb.goos = "darwin"
	app := filepath.Join(t.TempDir(), "Firefox.app")
	_ = os.MkdirAll(filepath.Join(app, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("x"), 0o644)
	f.chosen = app
	if info, err := f.a.ChooseLinkBrowser(ctx); err != nil || info.Name != "Firefox" {
		t.Fatalf("%+v %v", info, err)
	}
	if r, _ := f.a.OpenLink(ctx, "https://example.com/"); r != LinkOpenedCustom {
		t.Fatal(r)
	}
	if want := [][]string{{"open", "-a", app, "https://example.com/"}}; !reflect.DeepEqual(f.starts, want) {
		t.Fatalf("starts %v", f.starts)
	}
}

func TestLinkBrowserNotInServerMode(t *testing.T) {
	ctx := context.Background()
	f := newLBFixture(t, ModeServer)
	if info, err := f.a.LinkBrowser(ctx); err != nil || info.Supported {
		t.Fatalf("%+v %v", info, err)
	}
	if _, err := f.a.ChooseLinkBrowser(ctx); AsError(err).Code != CodeNotSupported {
		t.Fatal(err)
	}
	if _, err := f.a.OpenLink(ctx, "https://example.com/"); AsError(err).Code != CodeNotSupported {
		t.Fatal(err)
	}
	if err := f.a.ResetLinkBrowser(ctx); AsError(err).Code != CodeNotSupported {
		t.Fatal(err)
	}
}
