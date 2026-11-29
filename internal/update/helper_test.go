// SPDX-License-Identifier: AGPL-3.0-or-later

package update

// Runs the root helper deploy/systemd/tuxmail-update.sh against a fake system:
// the paths are redirected to a temporary directory and curl, systemctl and
// runuser are stubs, so that no network, systemd or root is needed.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

const stubCurl = `#!/bin/bash
# Fake curl: release files come from $FAKE_RELEASES/<tag>/<file>; the health URL answers like the service.
out=""; url=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out=$2; shift 2 ;;
    --connect-timeout|--max-time|--retry|--max-filesize|--proto|--proto-redir|--unix-socket) shift 2 ;;
    --) shift; url=$1; shift ;;
    -*) shift ;;
    *) url=$1; shift ;;
  esac
done
echo "$url" >>"$FAKE_ROOT/curl.log"
case "$url" in
  *healthz*)
    v=$(basename "$(readlink -f "$FAKE_ROOT/opt/current")")
    [ "$v" != "${FAIL_HEALTH_VERSION:-none}" ] || exit 22
    printf '{"status":"ok","version":"%s"}' "$v"; exit 0 ;;
  https://github.com/Midas1989/tuxmail/releases/download/*)
    rel=${url#https://github.com/Midas1989/tuxmail/releases/download/}
    [ -f "$FAKE_RELEASES/$rel" ] || exit 22
    cp "$FAKE_RELEASES/$rel" "$out"; exit 0 ;;
esac
echo "unexpected URL $url" >&2; exit 99
`

const stubSystemctl = `#!/bin/bash
echo "systemctl $*" >>"$FAKE_ROOT/systemctl.log"
case "$1" in
  is-active) exit 0 ;;
  start) [ "${FAIL_START_VERSION:-none}" != "$(basename "$(readlink -f "$FAKE_ROOT/opt/current")")" ] || exit 1 ;;
esac
exit 0
`

const stubRunuser = `#!/bin/bash
shift 3
exec "$@"
`

const stubBackup = `#!/bin/bash
echo "backup $*" >>"$FAKE_ROOT/backup.log"
exit "${FAKE_BACKUP_RC:-0}"
`

type fakeSystem struct {
	t        *testing.T
	root     string
	releases string
	script   string
	env      []string
}

func tarGz(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func newFakeSystem(t *testing.T) *fakeSystem {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	for _, tool := range []string{"bash", "tar", "flock", "sha256sum", "sort", "find", "mktemp"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool, "missing")
		}
	}
	root := t.TempDir()
	f := &fakeSystem{t: t, root: root, releases: filepath.Join(root, "releases")}
	for _, d := range []string{"opt/versions/1.2.1", "data/update", "bin", "releases/v1.3.0"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "opt/versions/1.2.1"), filepath.Join(root, "opt/current")); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"curl": stubCurl, "systemctl": stubSystemctl, "runuser": stubRunuser, "backup": stubBackup} {
		if err := os.WriteFile(filepath.Join(root, "bin", name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src, err := os.ReadFile("../../deploy/systemd/tuxmail-update.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(src)
	for variable, value := range map[string]string{
		"INSTALL_DIR": filepath.Join(root, "opt"), "DATA_DIR": filepath.Join(root, "data"),
		"BACKUP_BIN": filepath.Join(root, "bin/backup"), "HEALTH_RETRIES": "2", "HEALTH_DELAY": "0",
	} {
		re := regexp.MustCompile(`(?m)^` + variable + `=.*$`)
		if !re.MatchString(script) {
			t.Fatal("variable", variable, "not found in the script")
		}
		script = re.ReplaceAllLiteralString(script, variable+"="+value)
	}
	f.script = filepath.Join(root, "tuxmail-update.sh")
	if err := os.WriteFile(f.script, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f.env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+":"+os.Getenv("PATH"), "FAKE_ROOT="+root, "FAKE_RELEASES="+f.releases)
	return f
}

// release publishes version v with the given archive entries and the true checksums.
func (f *fakeSystem) release(v string, entries map[string]string) {
	f.t.Helper()
	dir := filepath.Join(f.releases, "v"+v)
	os.MkdirAll(dir, 0o755)
	asset := "tuxmail_" + v + "_linux_" + map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[unameM(f.t)] + ".tar.gz"
	data := tarGz(f.t, entries)
	if err := os.WriteFile(filepath.Join(dir, asset), data, 0o644); err != nil {
		f.t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	line := hex.EncodeToString(sum[:]) + "  " + asset + "\n" + strings.Repeat("0", 64) + "  other.zip\n"
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(line), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func unameM(t *testing.T) string {
	out, err := exec.Command("uname", "-m").Output()
	if err != nil {
		t.Fatal(err)
	}
	m := strings.TrimSpace(string(out))
	if m != "x86_64" && m != "aarch64" {
		t.Skip("unsupported machine", m)
	}
	return m
}

func goodRelease(v string) map[string]string {
	return map[string]string{"tuxmail": "#!/bin/sh\necho \"TuxMail " + v + "\"\n", "LICENSE": "x"}
}

func (f *fakeSystem) request(body string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, "data/update/request.json"), []byte(body), 0o640); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSystem) run(extraEnv ...string) (string, map[string]string) {
	f.t.Helper()
	cmd := exec.Command("bash", f.script)
	cmd.Env = append(f.env, extraEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Logf("script exit: %v", err)
	}
	status := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(f.root, "data/update/status.json")); err == nil {
		if err := json.Unmarshal(raw, &status); err != nil {
			f.t.Fatalf("status.json is not valid JSON: %q: %v", raw, err)
		}
	}
	if _, err := os.Stat(filepath.Join(f.root, "data/update/request.json")); err == nil {
		f.t.Error("request file must be removed")
	}
	return string(out), status
}

func (f *fakeSystem) current() string {
	target, err := os.Readlink(filepath.Join(f.root, "opt/current"))
	if err != nil {
		f.t.Fatal(err)
	}
	return filepath.Base(target)
}

func (f *fakeSystem) log(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.root, name))
	return string(b)
}

func TestHelperUpdates(t *testing.T) {
	f := newFakeSystem(t)
	f.release("1.3.0", goodRelease("1.3.0"))
	f.request(`{"version":"1.3.0"}`)
	out, st := f.run()
	if st["state"] != "ok" || st["version"] != "1.3.0" || st["from"] != "1.2.1" {
		t.Fatal(out, st)
	}
	if f.current() != "1.3.0" {
		t.Fatal("current =", f.current())
	}
	if !strings.Contains(f.log("backup.log"), "--full pre-upgrade 5 1.2.1-to-1.3.0") {
		t.Fatal("backup call:", f.log("backup.log"))
	}
	for _, u := range strings.Fields(f.log("curl.log")) {
		if !strings.HasPrefix(u, "https://github.com/Midas1989/tuxmail/releases/download/v1.3.0/") && !strings.Contains(u, "healthz") {
			t.Error("download from outside the release:", u)
		}
	}
	if st, err := os.Stat(filepath.Join(f.root, "opt/versions/1.3.0/tuxmail")); err != nil || st.Mode()&0o111 == 0 {
		t.Fatal("binary missing or not executable", err)
	}
	if entries, _ := filepath.Glob(filepath.Join(f.root, "opt/.update.??????")); len(entries) != 0 {
		t.Fatal("work directory left behind", entries)
	}
	if entries, _ := filepath.Glob(filepath.Join(f.root, "opt/versions/.stage.*")); len(entries) != 0 {
		t.Fatal("stage left behind", entries)
	}
}

func TestHelperProceedsWithoutBackupKey(t *testing.T) {
	f := newFakeSystem(t)
	f.release("1.3.0", goodRelease("1.3.0"))
	f.request(`{"version":"1.3.0"}`)
	if _, st := f.run("FAKE_BACKUP_RC=3"); st["state"] != "ok" {
		t.Fatal(st)
	}
}

func TestHelperBackupFailureChangesNothing(t *testing.T) {
	f := newFakeSystem(t)
	f.release("1.3.0", goodRelease("1.3.0"))
	f.request(`{"version":"1.3.0"}`)
	out, st := f.run("FAKE_BACKUP_RC=1")
	if st["state"] != "failed" || st["step"] != "backup" || f.current() != "1.2.1" {
		t.Fatal(out, st, f.current())
	}
	if !strings.Contains(f.log("systemctl.log"), "systemctl start tuxmail.service") {
		t.Fatal("service not started again:", f.log("systemctl.log"))
	}
}

func TestHelperRejectsRequests(t *testing.T) {
	for name, body := range map[string]string{
		"url":          `{"version":"1.3.0","url":"https://evil.example/x"}`,
		"shell":        `{"version":"1.3.0; touch /tmp/x"}`,
		"traversal":    `{"version":"../../1.3.0"}`,
		"leading zero": `{"version":"01.3.0"}`,
		"prefix v":     `{"version":"v1.3.0"}`,
		"prerelease":   `{"version":"1.3.0-rc.1"}`,
		"garbage":      `not json`,
		"downgrade":    `{"version":"1.2.0"}`,
		"same":         `{"version":"1.2.1"}`,
		"empty":        ``,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSystem(t)
			f.release("1.3.0", goodRelease("1.3.0"))
			f.request(body)
			out, st := f.run()
			if st["state"] != "failed" || st["step"] != "prepare" || f.current() != "1.2.1" {
				t.Fatal(out, st)
			}
			if f.log("curl.log") != "" {
				t.Fatal("something was downloaded:", f.log("curl.log"))
			}
			if strings.Contains(st["message"], "evil") || strings.Contains(out, "evil.example") {
				t.Fatal("request content echoed")
			}
		})
	}
}

func TestHelperWithoutRequestDoesNothing(t *testing.T) {
	f := newFakeSystem(t)
	out, st := f.run()
	if len(st) != 0 || out != "" {
		t.Fatal(out, st)
	}
}

func TestHelperChecksumMismatch(t *testing.T) {
	f := newFakeSystem(t)
	f.release("1.3.0", goodRelease("1.3.0"))
	// A different archive under the same name: the published checksum no longer matches.
	asset := "tuxmail_1.3.0_linux_" + map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[unameM(t)] + ".tar.gz"
	if err := os.WriteFile(filepath.Join(f.releases, "v1.3.0", asset), tarGz(t, goodRelease("6.6.6")), 0o644); err != nil {
		t.Fatal(err)
	}
	f.request(`{"version":"1.3.0"}`)
	out, st := f.run()
	if st["state"] != "failed" || st["step"] != "verify" || f.current() != "1.2.1" {
		t.Fatal(out, st)
	}
	if f.log("systemctl.log") != "" || f.log("backup.log") != "" {
		t.Fatal("the service was touched before the checksum was verified")
	}
	if _, err := os.Stat(filepath.Join(f.root, "opt/versions/1.3.0")); err == nil {
		t.Fatal("version installed")
	}
}

func TestHelperMissingChecksumEntry(t *testing.T) {
	f := newFakeSystem(t)
	f.release("1.3.0", goodRelease("1.3.0"))
	os.WriteFile(filepath.Join(f.releases, "v1.3.0", "checksums.txt"), []byte(strings.Repeat("0", 64)+"  other.zip\n"), 0o644)
	f.request(`{"version":"1.3.0"}`)
	if _, st := f.run(); st["state"] != "failed" || st["step"] != "verify" {
		t.Fatal(st)
	}
}

func TestHelperDownloadFailure(t *testing.T) {
	f := newFakeSystem(t)
	f.request(`{"version":"1.3.0"}`) // not published
	if _, st := f.run(); st["state"] != "failed" || st["step"] != "download" || f.current() != "1.2.1" {
		t.Fatal(st)
	}
}

func TestHelperRejectsBadArchives(t *testing.T) {
	for name, entries := range map[string]map[string]string{
		"traversal":  {"../evil": "x", "tuxmail": "#!/bin/sh\necho TuxMail 1.3.0\n"},
		"absolute":   {"/etc/evil": "x", "tuxmail": "#!/bin/sh\necho TuxMail 1.3.0\n"},
		"no program": {"README.md": "x"},
		"wrong ver":  goodRelease("1.9.9"),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSystem(t)
			f.release("1.3.0", entries)
			f.request(`{"version":"1.3.0"}`)
			out, st := f.run()
			if st["state"] != "failed" || st["step"] != "extract" || f.current() != "1.2.1" {
				t.Fatal(out, st)
			}
			if f.log("systemctl.log") != "" {
				t.Fatal("the service was touched before the archive was accepted")
			}
		})
	}
}

func TestHelperRollsBack(t *testing.T) {
	for name, env := range map[string]string{"unhealthy": "FAIL_HEALTH_VERSION=1.3.0", "no start": "FAIL_START_VERSION=1.3.0"} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSystem(t)
			f.release("1.3.0", goodRelease("1.3.0"))
			f.request(`{"version":"1.3.0"}`)
			out, st := f.run(env)
			if st["state"] != "rolled_back" || st["step"] != "restart" || f.current() != "1.2.1" {
				t.Fatal(out, st, f.current())
			}
			if !strings.Contains(st["message"], "1.2.1") {
				t.Fatal(st["message"])
			}
		})
	}
}

func TestHelperPrunesOldVersions(t *testing.T) {
	f := newFakeSystem(t)
	for _, v := range []string{"1.0.0", "1.1.0"} {
		dir := filepath.Join(f.root, "opt/versions", v)
		os.MkdirAll(dir, 0o755)
	}
	// 1.0.0 is the oldest, 1.2.1 (active) and 1.1.0 are newer.
	old := []struct {
		v string
		d int
	}{{"1.0.0", -300}, {"1.1.0", -200}, {"1.2.1", -100}}
	for _, o := range old {
		p := filepath.Join(f.root, "opt/versions", o.v)
		tm := time.Now().Add(time.Duration(o.d) * time.Second)
		os.Chtimes(p, tm, tm)
	}
	f.release("1.3.0", goodRelease("1.3.0"))
	f.request(`{"version":"1.3.0"}`)
	if _, st := f.run(); st["state"] != "ok" {
		t.Fatal(st)
	}
	left, _ := filepath.Glob(filepath.Join(f.root, "opt/versions/*"))
	names := []string{}
	for _, l := range left {
		names = append(names, filepath.Base(l))
	}
	if len(names) != 3 || strings.Contains(strings.Join(names, " "), "1.0.0") {
		t.Fatal("versions left:", names)
	}
}
