// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Browser for links (desktop app only). Links in mails open in the system
// default browser; the owner may choose another program instead. The web view
// never passes a program: the path comes from a native file dialog opened here
// (ChooseLinkBrowser) and is stored as an app setting. OpenLink only accepts
// http(s) URLs and starts the stored program with the URL as its only argument
// (no shell).

const keyLinkBrowser = "link_browser"

// maxLinkLen bounds the URL that is handed to another program.
const maxLinkLen = 8192

// LinkBrowserInfo is what the settings page shows.
type LinkBrowserInfo struct {
	// Supported is false outside the desktop app.
	Supported bool `json:"supported"`
	// Path is the chosen program; empty: system default browser.
	Path string `json:"path"`
	// Name is the program name for display ("Firefox").
	Name string `json:"name"`
}

// Results of OpenLink.
const (
	// LinkOpenedCustom: the chosen browser was started.
	LinkOpenedCustom = "custom"
	// LinkUseDefault: the caller opens the URL with the system default browser.
	LinkUseDefault = "default"
)

// linkBrowser holds the hooks of the feature; tests replace them.
type linkBrowser struct {
	mu     sync.Mutex
	choose func(ctx context.Context, title string) (string, error) // native file dialog
	start  func(name string, args ...string) error
	goos   string
}

// SetFileChooser sets the native "choose a program" dialog (the Wails shell
// passes runtime.OpenFileDialog). Ignored outside the desktop mode.
func (a *App) SetFileChooser(f func(ctx context.Context, title string) (string, error)) {
	if a.opts.Mode != ModeDesktop {
		return
	}
	a.lb.mu.Lock()
	a.lb.choose = f
	a.lb.mu.Unlock()
}

func (a *App) linkBrowserSupported() bool { return a.opts.Mode == ModeDesktop }

func (l *linkBrowser) os() string {
	if l.goos != "" {
		return l.goos
	}
	return runtime.GOOS
}

// validateLinkURL accepts only plain http(s) URLs with a host and without
// control characters or blanks.
func validateLinkURL(raw string) (string, error) {
	if raw == "" || len(raw) > maxLinkLen {
		return "", invalid("invalid link")
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return "", invalid("invalid link")
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", invalid("invalid link")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return "", invalid("only http and https links can be opened")
	}
	return raw, nil
}

// checkBrowserProgram reports whether path is an existing program that may be
// used: an absolute path to a regular executable file (Windows: .exe); on
// macOS also an .app bundle.
func checkBrowserProgram(goos, path string) error {
	if path == "" || !filepath.IsAbs(path) {
		return invalid("choose a program")
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return invalid("choose a program")
		}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return invalid("the program does not exist")
	}
	if fi.IsDir() {
		if goos == "darwin" && strings.EqualFold(filepath.Ext(path), ".app") {
			if _, err := os.Stat(filepath.Join(path, "Contents", "Info.plist")); err == nil {
				return nil
			}
		}
		return invalid("this is not a program")
	}
	if !fi.Mode().IsRegular() {
		return invalid("this is not a program")
	}
	if goos == "windows" {
		if !strings.EqualFold(filepath.Ext(path), ".exe") {
			return invalid("choose an .exe file")
		}
		return nil
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return invalid("this file is not executable")
	}
	return nil
}

func browserName(path string) string {
	n := filepath.Base(path)
	for _, ext := range []string{".exe", ".app"} {
		if strings.EqualFold(filepath.Ext(n), ext) {
			n = n[:len(n)-len(ext)]
		}
	}
	return n
}

func (a *App) storedLinkBrowser(ctx context.Context) string {
	var p string
	if ok, err := a.st.GetAppSetting(ctx, keyLinkBrowser, &p); err != nil || !ok {
		return ""
	}
	return p
}

// LinkBrowser returns the chosen browser (empty: system default).
func (a *App) LinkBrowser(ctx context.Context) (LinkBrowserInfo, error) {
	if !a.linkBrowserSupported() {
		return LinkBrowserInfo{}, nil
	}
	p := a.storedLinkBrowser(ctx)
	if p == "" {
		return LinkBrowserInfo{Supported: true}, nil
	}
	return LinkBrowserInfo{Supported: true, Path: p, Name: browserName(p)}, nil
}

// ChooseLinkBrowser opens the native file dialog and stores the chosen
// program if it is usable. Cancelling keeps the current setting.
func (a *App) ChooseLinkBrowser(ctx context.Context) (LinkBrowserInfo, error) {
	if !a.linkBrowserSupported() {
		return LinkBrowserInfo{}, notSupported("choosing a browser")
	}
	a.lb.mu.Lock()
	choose := a.lb.choose
	a.lb.mu.Unlock()
	if choose == nil {
		return LinkBrowserInfo{}, notSupported("choosing a browser")
	}
	p, err := choose(ctx, "Browser")
	if err != nil {
		return LinkBrowserInfo{}, err
	}
	if p == "" {
		return a.LinkBrowser(ctx)
	}
	p = filepath.Clean(p)
	if err := checkBrowserProgram(a.lb.os(), p); err != nil {
		return LinkBrowserInfo{}, err
	}
	if err := a.st.SetAppSetting(ctx, keyLinkBrowser, p); err != nil {
		return LinkBrowserInfo{}, err
	}
	return a.LinkBrowser(ctx)
}

// ResetLinkBrowser goes back to the system default browser.
func (a *App) ResetLinkBrowser(ctx context.Context) error {
	if !a.linkBrowserSupported() {
		return notSupported("choosing a browser")
	}
	return a.st.DeleteAppSetting(ctx, keyLinkBrowser)
}

// OpenLink starts the chosen browser with the URL. It answers LinkUseDefault
// when none is chosen or it cannot be started: the caller then opens the URL
// with the system default browser.
func (a *App) OpenLink(ctx context.Context, rawURL string) (string, error) {
	if !a.linkBrowserSupported() {
		return "", notSupported("choosing a browser")
	}
	link, err := validateLinkURL(rawURL)
	if err != nil {
		return "", err
	}
	p := a.storedLinkBrowser(ctx)
	if p == "" {
		return LinkUseDefault, nil
	}
	goos := a.lb.os()
	if checkBrowserProgram(goos, p) != nil {
		return LinkUseDefault, nil
	}
	start := a.lb.start
	if start == nil {
		start = startBrowser
	}
	if goos == "darwin" && strings.EqualFold(filepath.Ext(p), ".app") {
		err = start("open", "-a", p, link)
	} else {
		err = start(p, link)
	}
	if err != nil {
		return LinkUseDefault, nil
	}
	return LinkOpenedCustom, nil
}

// startBrowser starts the chosen program and does not wait for it.
func startBrowser(name string, args ...string) error {
	cmd := exec.Command(name, args...) // #nosec G204 -- the program was chosen by the user in a native file dialog and checked (checkBrowserProgram); the URL is validated http(s) and is passed as one argument, no shell
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
