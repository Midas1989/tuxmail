// SPDX-License-Identifier: AGPL-3.0-or-later

package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Format is the kind of package a desktop release offers for a platform.
type Format string

const (
	// FormatWindowsSetup is the setup program (TuxMail-<v>-windows-<arch>-setup.exe).
	FormatWindowsSetup Format = "setup"
	// FormatMacDMG is the disk image (TuxMail-<v>-macos-<arch>.dmg).
	FormatMacDMG Format = "dmg"
	// FormatAppImage is the Linux AppImage (TuxMail-<v>-linux-<arch>.AppImage).
	FormatAppImage Format = "appimage"
	// FormatDeb is the Debian package (tuxmail_<v>-1_<arch>.deb).
	FormatDeb Format = "deb"
	// FormatRPM is the RPM package (tuxmail-<v>-1.<arch>.rpm).
	FormatRPM Format = "rpm"
	// FormatNone: no package for how this copy of TuxMail was installed
	// (portable archive, built from source); only the release page is offered.
	FormatNone Format = ""
)

const (
	// DefaultMaxDownload bounds one downloaded package (the biggest release
	// asset is far below this).
	DefaultMaxDownload int64 = 600 << 20
	downloadBase             = "https://github.com/" + Repo + "/releases/download/"
)

// DesktopAssetName is the file name of the package of a release.
func DesktopAssetName(version, goos, goarch string, f Format) (string, error) {
	v, ok := ParseVersion(version)
	if !ok || !v.IsRelease() {
		return "", fmt.Errorf("update: not a release version: %q", version)
	}
	if goarch != "amd64" && goarch != "arm64" {
		return "", fmt.Errorf("update: no desktop package for %s", goarch)
	}
	switch {
	case f == FormatWindowsSetup && goos == "windows":
		return fmt.Sprintf("TuxMail-%s-windows-%s-setup.exe", v, goarch), nil
	case f == FormatMacDMG && goos == "darwin":
		return fmt.Sprintf("TuxMail-%s-macos-%s.dmg", v, goarch), nil
	case f == FormatAppImage && goos == "linux":
		return fmt.Sprintf("TuxMail-%s-linux-%s.AppImage", v, goarch), nil
	case f == FormatDeb && goos == "linux":
		return fmt.Sprintf("tuxmail_%s-1_%s.deb", v, goarch), nil
	case f == FormatRPM && goos == "linux":
		arch := "x86_64"
		if goarch == "arm64" {
			arch = "aarch64"
		}
		return fmt.Sprintf("tuxmail-%s-1.%s.rpm", v, arch), nil
	}
	return "", fmt.Errorf("update: no %q package for %s", f, goos)
}

// AndroidAssetNames are the APKs of a release in order of preference (the
// signed release build first). The app only opens the download in the browser.
func AndroidAssetNames(version string) ([]string, error) {
	v, ok := ParseVersion(version)
	if !ok || !v.IsRelease() {
		return nil, fmt.Errorf("update: not a release version: %q", version)
	}
	return []string{fmt.Sprintf("TuxMail-%s-foss.apk", v), fmt.Sprintf("TuxMail-%s-foss-debug.apk", v)}, nil
}

// DetectFormat finds out how this copy of TuxMail was installed, so that the
// matching package is offered. appImage is $APPIMAGE, exe the running binary,
// osRelease the content of /etc/os-release (only read on Linux).
func DetectFormat(goos, appImage, exe, osRelease string) Format {
	switch goos {
	case "windows":
		return FormatWindowsSetup
	case "darwin":
		return FormatMacDMG
	case "linux":
		if appImage != "" {
			return FormatAppImage
		}
		if filepath.ToSlash(exe) == "/usr/bin/tuxmail" {
			return packageFormat(osRelease)
		}
	}
	return FormatNone
}

// packageFormat picks .deb or .rpm from os-release (ID and ID_LIKE).
func packageFormat(osRelease string) Format {
	ids := ""
	for _, line := range strings.Split(osRelease, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && (k == "ID" || k == "ID_LIKE") {
			ids += " " + strings.ToLower(strings.Trim(v, `"'`))
		}
	}
	for _, id := range strings.Fields(ids) {
		switch id {
		case "debian", "ubuntu":
			return FormatDeb
		case "fedora", "rhel", "centos", "suse", "opensuse", "opensuse-leap", "sles":
			return FormatRPM
		}
	}
	return FormatNone
}

// InstallCommand is the command that installs a downloaded .deb/.rpm.
func InstallCommand(f Format, path string) string {
	q := "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	switch f {
	case FormatDeb:
		return "sudo apt install " + q
	case FormatRPM:
		return "sudo dnf install " + q
	}
	return ""
}

// downloadHosts are the hosts a download may come from: the release page and
// the places GitHub redirects release assets to.
var downloadHosts = map[string]bool{
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
}

// Downloader fetches a release package and checks it before anybody may use it.
type Downloader struct {
	// Client defaults to a client without total timeout (the context limits
	// the download); its redirect policy is always replaced by ours.
	Client *http.Client
	// MaxSize bounds the package (default DefaultMaxDownload).
	MaxSize int64

	// base replaces the release download URL in tests, extraHosts allows
	// their httptest hosts (plain http only together with base).
	base       string
	extraHosts map[string]bool
}

func (d *Downloader) hostOK(u *url.URL) bool {
	if d.base != "" && d.extraHosts[u.Host] {
		return u.Scheme == "http" || u.Scheme == "https"
	}
	return u.Scheme == "https" && downloadHosts[strings.ToLower(u.Hostname())] && u.Port() == ""
}

func (d *Downloader) client() *http.Client {
	c := &http.Client{}
	if d.Client != nil {
		*c = *d.Client
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("update: too many redirects")
		}
		if !d.hostOK(req.URL) {
			return fmt.Errorf("update: redirect to %s refused", req.URL.Host)
		}
		return nil
	}
	return c
}

func (d *Downloader) url(version, name string) string {
	if d.base != "" {
		return d.base + "/v" + version + "/" + name
	}
	return downloadBase + "v" + version + "/" + name
}

func (d *Downloader) get(ctx context.Context, rawURL string) (*http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !d.hostOK(u) {
		return nil, fmt.Errorf("update: download from %q refused", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := d.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("update: download: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("update: download: %s", resp.Status)
	}
	return resp, nil
}

// Fetch downloads the asset name of the release version into dir, checks its
// SHA-256 against the release's checksums.txt and returns the path. The file
// is created 0600; nothing is made executable or started here. A file that
// fails the check is deleted. The checksum list comes from the same release
// as the package; where it was not published the update is refused.
func (d *Downloader) Fetch(ctx context.Context, version, name, dir string) (string, error) {
	v, ok := ParseVersion(version)
	if !ok || !v.IsRelease() {
		return "", fmt.Errorf("update: not a release version: %q", version)
	}
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("update: bad asset name %q", name)
	}
	limit := d.MaxSize
	if limit <= 0 {
		limit = DefaultMaxDownload
	}

	resp, err := d.get(ctx, d.url(v.String(), "checksums.txt"))
	if err != nil {
		return "", err
	}
	sums, err := ParseChecksums(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return "", err
	}
	want, ok := sums[name]
	if !ok {
		return "", fmt.Errorf("update: %s is not in checksums.txt", name)
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	resp, err = d.get(ctx, d.url(v.String(), name))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return "", fmt.Errorf("update: %s is larger than %d bytes", name, limit)
	}
	f, err := os.CreateTemp(dir, "download-*.part")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	fail := func(err error) (string, error) {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fail(fmt.Errorf("update: download: %w", err))
	}
	if n > limit {
		return fail(fmt.Errorf("update: %s is larger than %d bytes", name, limit))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := VerifyFile(tmp, want); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	final := filepath.Join(dir, name)
	_ = os.Remove(final)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return final, nil
}

// CleanDir removes packages and partial downloads older than maxAge from dir
// (only files this package creates).
func CleanDir(dir string, maxAge time.Duration) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !(strings.HasSuffix(n, ".part") || strings.HasPrefix(n, "TuxMail-") || strings.HasPrefix(n, "tuxmail")) {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > maxAge {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
}

// ReplaceFile atomically replaces target with the file src: the content is
// written next to target (same file system), made executable and renamed
// over it. A running AppImage keeps working (its old file stays open).
func ReplaceFile(src, target string) error {
	in, err := os.Open(src) // #nosec G304 -- src is our own verified download in the temp dir
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(target), ".tuxmail-update-*")
	if err != nil {
		return fmt.Errorf("update: cannot write next to %s: %w", target, err)
	}
	name := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o755); err != nil { // #nosec G302 -- the replaced AppImage must be executable
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, target); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
