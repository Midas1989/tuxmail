// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/Midas1989/Mailclient/internal/update"
)

// Update of the desktop app itself (not the server: that is
// internal/server/api_admin_update.go). The app looks at GitHub at start and
// daily; a click downloads the package of this platform, checks its SHA-256
// against checksums.txt of the release and starts the installer. Only the
// desktop mode does this; the server mode and the terminal commands answer
// "not supported".

const keyAppUpdateAuto = "app_update_auto"

// AppUpdateInfo is what the notice and the settings page show.
type AppUpdateInfo struct {
	// Supported is false outside the desktop app.
	Supported bool `json:"supported"`
	// AutoCheck: look for updates at start and daily (default on).
	AutoCheck bool   `json:"autoCheck"`
	Current   string `json:"current"`
	// Latest is empty while nothing has been looked up (or it failed).
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	// DevBuild: a development build never gets updates offered.
	DevBuild bool `json:"devBuild"`
	// Method is how the update is applied: installer (Windows setup), dmg
	// (macOS disk image), appimage (replace the file, then restart), package
	// (.deb/.rpm: shows a command) or browser (open the release page).
	Method     string `json:"method"`
	ReleaseURL string `json:"releaseUrl"`
	CheckedAt  string `json:"checkedAt,omitempty"`
	// Error is "unreachable" or "no_release" when the last look-up failed.
	Error string `json:"error,omitempty"`
}

// AppUpdateResult is the outcome of AppUpdateInstall.
type AppUpdateResult struct {
	// Action: launched (setup started), opened (disk image opened), restart
	// (AppImage replaced, restart to use it), command (package downloaded, run
	// Command) or browser (open ReleaseURL).
	Action     string `json:"action"`
	Version    string `json:"version"`
	Path       string `json:"path,omitempty"`
	Command    string `json:"command,omitempty"`
	ReleaseURL string `json:"releaseUrl"`
}

// appUpdater is the state of the update feature of one App. The zero value
// uses the real system; tests replace the hooks.
type appUpdater struct {
	mu       sync.Mutex
	checker  update.Checker
	installs bool // an installation is running

	goos, goarch string
	exe          func() (string, error)
	appImage     string // $APPIMAGE; empty: read the environment
	osRelease    func() string
	fetch        func(ctx context.Context, version, name, dir string) (string, error)
	start        func(name string, args ...string) error
	cacheDir     string
	downloadDir  string
}

func (u *appUpdater) sys() (goos, goarch string) {
	if u.goos != "" {
		return u.goos, u.goarch
	}
	return runtime.GOOS, runtime.GOARCH
}

func (u *appUpdater) format() update.Format {
	goos, _ := u.sys()
	exe := ""
	if u.exe != nil {
		exe, _ = u.exe()
	} else {
		exe, _ = os.Executable()
	}
	img := u.appImage
	if img == "" {
		img = os.Getenv("APPIMAGE")
	}
	rel := ""
	if goos == "linux" {
		if u.osRelease != nil {
			rel = u.osRelease()
		} else if b, err := os.ReadFile("/etc/os-release"); err == nil {
			rel = string(b)
		}
	}
	return update.DetectFormat(goos, img, exe, rel)
}

func methodOf(f update.Format) string {
	switch f {
	case update.FormatWindowsSetup:
		return "installer"
	case update.FormatMacDMG:
		return "dmg"
	case update.FormatAppImage:
		return "appimage"
	case update.FormatDeb, update.FormatRPM:
		return "package"
	}
	return "browser"
}

func (u *appUpdater) dirs() (cache, downloads string) {
	cache = u.cacheDir
	if cache == "" {
		base, err := os.UserCacheDir()
		if err != nil || base == "" {
			base = os.TempDir()
		}
		cache = filepath.Join(base, "tuxmail", "update")
	}
	downloads = u.downloadDir
	if downloads == "" {
		if home, err := os.UserHomeDir(); err == nil {
			if fi, err := os.Stat(filepath.Join(home, "Downloads")); err == nil && fi.IsDir() {
				downloads = filepath.Join(home, "Downloads")
			}
		}
	}
	if downloads == "" {
		downloads = cache
	}
	return cache, downloads
}

func (a *App) appUpdateSupported() bool {
	return a.opts.Mode == ModeDesktop && !a.opts.ReadOnly
}

func (a *App) appUpdateAuto(ctx context.Context) bool {
	on := true
	var v bool
	if ok, err := a.st.GetAppSetting(ctx, keyAppUpdateAuto, &v); err == nil && ok {
		on = v
	}
	return on
}

// AppUpdateStatus returns the update state. refresh looks at GitHub now
// (the button "Jetzt suchen"); without it a cached answer is used, and
// nothing at all is asked while the automatic check is off.
func (a *App) AppUpdateStatus(ctx context.Context, refresh bool) (AppUpdateInfo, error) {
	info := AppUpdateInfo{Current: a.opts.Version, Method: "browser"}
	if !a.appUpdateSupported() {
		return info, nil
	}
	info.Supported = true
	info.AutoCheck = a.appUpdateAuto(ctx)
	info.Method = methodOf(a.upd.format())
	if !info.AutoCheck && !refresh {
		return info, nil
	}
	if _, dev := update.Newer(a.opts.Version, "999.0.0"); dev {
		info.DevBuild = true // a development build is never offered an update
		return info, nil
	}
	res := a.upd.latest(ctx, refresh)
	if !res.CheckedAt.IsZero() {
		info.CheckedAt = res.CheckedAt.UTC().Format(time.RFC3339)
	}
	if res.Err != nil {
		info.Error = "unreachable"
		if errors.Is(res.Err, update.ErrNoRelease) {
			info.Error = "no_release"
		}
	}
	if res.Release.Version != "" {
		info.Latest = res.Release.Version
		info.ReleaseURL = res.Release.URL
		info.Available, _ = update.Newer(a.opts.Version, res.Release.Version)
	}
	return info, nil
}

func (u *appUpdater) latest(ctx context.Context, refresh bool) update.Result {
	if u.checker.Client == nil {
		u.checker.Client = &http.Client{Timeout: 15 * time.Second}
	}
	return u.checker.Latest(ctx, refresh)
}

// SetAppUpdateAuto switches the automatic check on or off.
func (a *App) SetAppUpdateAuto(ctx context.Context, on bool) error {
	if !a.appUpdateSupported() {
		return notSupported("app update")
	}
	return a.st.SetAppSetting(ctx, keyAppUpdateAuto, on)
}

// AppUpdateInstall downloads the newest release for this platform, verifies
// it and hands it over: it starts the installer, opens the disk image,
// replaces the AppImage or (deb/rpm) leaves the package in the download folder
// and returns the command. The version is the one GitHub reports now, never
// one the caller names.
func (a *App) AppUpdateInstall(ctx context.Context) (AppUpdateResult, error) {
	if !a.appUpdateSupported() {
		return AppUpdateResult{}, notSupported("app update")
	}
	u := &a.upd
	u.mu.Lock()
	if u.installs {
		u.mu.Unlock()
		return AppUpdateResult{}, Errorf(http.StatusConflict, CodeConflict, "an update is already running")
	}
	u.installs = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.installs = false
		u.mu.Unlock()
	}()

	res := u.latest(ctx, false)
	if res.Release.Version == "" {
		return AppUpdateResult{}, Errorf(http.StatusBadGateway, "update_unreachable", "the newest version could not be looked up")
	}
	if newer, _ := update.Newer(a.opts.Version, res.Release.Version); !newer {
		return AppUpdateResult{}, Errorf(http.StatusConflict, CodeConflict, "TuxMail is up to date")
	}
	version := res.Release.Version
	out := AppUpdateResult{Version: version, ReleaseURL: res.Release.URL, Action: "browser"}

	format := u.format()
	if format == update.FormatNone {
		return out, nil
	}
	goos, goarch := u.sys()
	name, err := update.DesktopAssetName(version, goos, goarch, format)
	if err != nil {
		return out, nil // no package for this architecture: the release page
	}
	cache, downloads := u.dirs()
	dir := cache
	if format == update.FormatDeb || format == update.FormatRPM {
		dir = downloads
	}
	update.CleanDir(cache, 24*time.Hour)
	fetch := u.fetch
	if fetch == nil {
		d := &update.Downloader{Client: &http.Client{}}
		fetch = d.Fetch
	}
	path, err := fetch(ctx, version, name, dir)
	if err != nil {
		return AppUpdateResult{}, Errorf(http.StatusBadGateway, "update_download", "%s", err.Error())
	}
	out.Path = path

	start := u.start
	if start == nil {
		start = startDetached
	}
	switch format {
	case update.FormatWindowsSetup:
		if err := start(path); err != nil {
			return AppUpdateResult{}, Errorf(http.StatusInternalServerError, CodeInternal, "the setup could not be started: %v", err)
		}
		out.Action = "launched"
	case update.FormatMacDMG:
		if err := start("open", path); err != nil {
			return AppUpdateResult{}, Errorf(http.StatusInternalServerError, CodeInternal, "the disk image could not be opened: %v", err)
		}
		out.Action = "opened"
	case update.FormatAppImage:
		target, err := u.appImagePath()
		if err != nil {
			return AppUpdateResult{}, err
		}
		if err := update.ReplaceFile(path, target); err != nil {
			return AppUpdateResult{}, Errorf(http.StatusInternalServerError, CodeInternal, "%s", err.Error())
		}
		_ = os.Remove(path)
		out.Path = target
		out.Action = "restart"
	case update.FormatDeb, update.FormatRPM:
		out.Action = "command"
		out.Command = update.InstallCommand(format, path)
	}
	return out, nil
}

func (u *appUpdater) appImagePath() (string, error) {
	p := u.appImage
	if p == "" {
		p = os.Getenv("APPIMAGE")
	}
	if p == "" || !filepath.IsAbs(p) {
		return "", Errorf(http.StatusConflict, CodeConflict, "this is not a running AppImage")
	}
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() { // #nosec G703 -- $APPIMAGE is set by the AppImage runtime for this process
		return "", Errorf(http.StatusConflict, CodeConflict, "the AppImage file is not there")
	}
	return p, nil
}

// AppUpdateRestart starts the replaced AppImage (after a second, when this
// process is gone); the frontend then quits the old instance.
func (a *App) AppUpdateRestart(ctx context.Context) error {
	if !a.appUpdateSupported() {
		return notSupported("app update")
	}
	p, err := a.upd.appImagePath()
	if err != nil {
		return err
	}
	if a.upd.start == nil {
		return startDetached("sh", "-c", `sleep 1; exec "$0"`, p)
	}
	return a.upd.start("restart", p)
}

// startDetached starts a program (a fixed name, or a file in our own download
// folder) and does not wait for it.
func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...) // #nosec G204 -- fixed program or a checked file we just downloaded
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
