// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Midas1989/Mailclient/internal/auth"
	"github.com/Midas1989/Mailclient/internal/config"
	"github.com/Midas1989/Mailclient/internal/update"
)

const updateAPI = "/api/admin/update"

// fakeUpdateHost points the helper and container checks at a temporary
// directory: helper installs tuxmail-update and its path unit there,
// container adds a /.dockerenv.
func fakeUpdateHost(t *testing.T, helper, container bool) {
	t.Helper()
	dir := t.TempDir()
	h, u, c := updateHelperPaths, updatePathUnitPaths, containerMarkers
	t.Cleanup(func() { updateHelperPaths, updatePathUnitPaths, containerMarkers = h, u, c })
	updateHelperPaths = []string{filepath.Join(dir, "tuxmail-update")}
	updatePathUnitPaths = []string{filepath.Join(dir, "tuxmail-update.path")}
	containerMarkers = []string{filepath.Join(dir, ".dockerenv")}
	touch := func(p string) {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if helper {
		touch(updateHelperPaths[0])
		touch(updatePathUnitPaths[0])
	}
	if container {
		touch(containerMarkers[0])
	}
}

// updateEnv runs a server with a fake GitHub that announces `latest`;
// with selfUpdate the helper counts as installed and enabled.
func updateEnv(t *testing.T, version, latest string, selfUpdate bool, hits *atomic.Int32) (*env, *browser) {
	t.Helper()
	fakeUpdateHost(t, selfUpdate, false)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		json.NewEncoder(w).Encode(map[string]any{"tag_name": "v" + latest})
	}))
	t.Cleanup(gh.Close)
	e := newEnv(t, Options{Version: version, UpdateChecker: &update.Checker{APIBase: gh.URL, Client: gh.Client()}}, func(c *config.Config) {
		c.Update.SelfUpdate = selfUpdate
	})
	e.user("root", auth.RoleAdmin)
	e.user("alice", auth.RoleUser)
	admin := e.browser()
	admin.login("root")
	return e, admin
}

func TestAdminUpdateStatus(t *testing.T) {
	var hits atomic.Int32
	e, admin := updateEnv(t, "1.2.1", "1.3.0", true, &hits)
	resp, m := admin.do("GET", updateAPI, nil)
	if resp.StatusCode != http.StatusOK || m["current"] != "1.2.1" || m["latest"] != "1.3.0" || m["available"] != true || m["selfUpdate"] != true || m["devBuild"] != false {
		t.Fatal(resp.StatusCode, m)
	}
	if m["releaseUrl"] != "https://github.com/Midas1989/tuxmail/releases/tag/v1.3.0" {
		t.Fatal(m["releaseUrl"])
	}
	// The second call comes from the cache.
	admin.do("GET", updateAPI, nil)
	if hits.Load() != 1 {
		t.Fatal("GitHub asked", hits.Load(), "times")
	}

	// Not for ordinary users, not without a session.
	alice := e.browser()
	alice.login("alice")
	if resp, _ := alice.do("GET", updateAPI, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatal("user:", resp.StatusCode)
	}
	if resp, _ := e.browser().do("GET", updateAPI, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatal("anonymous:", resp.StatusCode)
	}
}

func TestAdminUpdateStatusDevBuildAndDisabled(t *testing.T) {
	var hits atomic.Int32
	_, admin := updateEnv(t, "1.2.0-dev.abc1234", "1.3.0", true, &hits)
	_, m := admin.do("GET", updateAPI, nil)
	if m["available"] != false || m["devBuild"] != true {
		t.Fatal(m)
	}

	hits.Store(0)
	gh := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer gh.Close()
	e := newEnv(t, Options{Version: "1.2.1", UpdateChecker: &update.Checker{APIBase: gh.URL, Client: gh.Client()}}, func(c *config.Config) { c.Update.Check = false })
	e.user("root", auth.RoleAdmin)
	b := e.browser()
	b.login("root")
	_, m = b.do("GET", updateAPI, nil)
	if m["enabled"] != false || m["selfUpdate"] != false || m["latest"] != nil || hits.Load() != 0 {
		t.Fatal(m, hits.Load())
	}
	resp, m := b.do("POST", updateAPI, map[string]any{"version": "1.3.0", "reauth": map[string]string{"password": pw}})
	if resp.StatusCode != http.StatusConflict || m["error"] != "update_unsupported" {
		t.Fatal(resp.StatusCode, m)
	}
}

func TestAdminUpdateRequest(t *testing.T) {
	var hits atomic.Int32
	e, admin := updateEnv(t, "1.2.1", "1.3.0", true, &hits)
	dir := filepath.Join(e.cfg.DataDir, "update")
	reauth := map[string]string{"password": pw}

	// Step-up is required.
	resp, m := admin.do("POST", updateAPI, map[string]any{"version": "1.3.0"})
	if resp.StatusCode != http.StatusForbidden || m["error"] != "reauth_required" {
		t.Fatal(resp.StatusCode, m)
	}
	if resp, m = admin.do("POST", updateAPI, map[string]any{"version": "1.3.0", "reauth": map[string]string{"password": "wrong password here"}}); resp.StatusCode == http.StatusAccepted {
		t.Fatal("wrong password accepted", m)
	}
	// Only the newest release as announced; nothing else reaches the file.
	for _, v := range []string{"1.2.1", "1.9.9", "1.3.0; rm -rf /", "../../etc", "", "v1.3.0"} {
		resp, m = admin.do("POST", updateAPI, map[string]any{"version": v, "reauth": reauth})
		if resp.StatusCode != http.StatusConflict || m["error"] != "update_not_available" {
			t.Errorf("version %q: %d %v", v, resp.StatusCode, m)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "request.json")); err == nil {
		t.Fatal("request file written for a refused request")
	}

	resp, m = admin.do("POST", updateAPI, map[string]any{"version": "1.3.0", "reauth": reauth})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatal(resp.StatusCode, m)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "request.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]string
	if err := json.Unmarshal(raw, &req); err != nil || len(req) != 1 || req["version"] != "1.3.0" {
		t.Fatalf("request file: %q %v", raw, err)
	}
	_, m = admin.do("GET", updateAPI, nil)
	run, _ := m["run"].(map[string]any)
	if run["state"] != "queued" || run["version"] != "1.3.0" || run["from"] != "1.2.1" {
		t.Fatal(m["run"])
	}

	// A second request while the first one waits.
	resp, m = admin.do("POST", updateAPI, map[string]any{"version": "1.3.0", "reauth": reauth})
	if resp.StatusCode != http.StatusConflict || m["error"] != "update_running" {
		t.Fatal(resp.StatusCode, m)
	}

	entries, err := e.svc.QueryAudit(context.Background(), auth.AuditFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, en := range entries {
		if en.Action == "update.request" && en.Success && strings.Contains(en.Details, "to=1.3.0") && en.Actor == "root" {
			found = true
		}
	}
	if !found {
		t.Fatal("no audit entry update.request", entries)
	}
}

func TestAdminUpdateRequestNeedsHelper(t *testing.T) {
	var hits atomic.Int32
	e, admin := updateEnv(t, "1.2.1", "1.3.0", false, &hits)
	resp, m := admin.do("POST", updateAPI, map[string]any{"version": "1.3.0", "reauth": map[string]string{"password": pw}})
	if resp.StatusCode != http.StatusConflict || m["error"] != "update_unsupported" {
		t.Fatal(resp.StatusCode, m)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.DataDir, "update")); err == nil {
		t.Fatal("update directory created")
	}
}

func TestAdminUpdateRunStatusFromHelper(t *testing.T) {
	var hits atomic.Int32
	e, admin := updateEnv(t, "1.3.0", "1.3.0", true, &hits)
	dir := filepath.Join(e.cfg.DataDir, "update")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(s), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"state":"ok","version":"1.3.0","from":"1.2.1","step":"done","message":"fertig","updatedAt":"` + time.Now().UTC().Format(time.RFC3339) + `"}`)
	_, m := admin.do("GET", updateAPI, nil)
	run, _ := m["run"].(map[string]any)
	if run["state"] != "ok" || run["version"] != "1.3.0" || m["available"] != false {
		t.Fatal(m)
	}

	// A stuck run is flagged, and a new request is possible then.
	write(`{"state":"running","version":"1.9.0","step":"download","updatedAt":"2020-01-01T00:00:00Z"}`)
	_, m = admin.do("GET", updateAPI, nil)
	if run, _ = m["run"].(map[string]any); run["stalled"] != true {
		t.Fatal(m)
	}
	// Garbage in the file is not passed on.
	write(`{"state":"ok","version":"<script>","step":"` + strings.Repeat("x", 500) + `","updatedAt":"2026-01-01T00:00:00Z"}`)
	_, m = admin.do("GET", updateAPI, nil)
	run, _ = m["run"].(map[string]any)
	if run["version"] != "" && run["version"] != nil || len(run["step"].(string)) != 40 {
		t.Fatal(run)
	}
	write(`not json`)
	if _, m = admin.do("GET", updateAPI, nil); m["run"] != nil {
		t.Fatal(m["run"])
	}
}

// The page says why there is no button: container, helper not installed
// (server brought to 1.3.0 without the 1.3.0 playbook) or not enabled.
func TestAdminUpdateSetupReason(t *testing.T) {
	cases := []struct {
		name                  string
		helper, container, on bool
		setup                 string
	}{
		{"ready", true, false, true, "ready"},
		{"helper missing although enabled", false, false, true, "missing"},
		{"helper missing", false, false, false, "missing"},
		{"helper not enabled", true, false, false, "not_enabled"},
		{"container", false, true, false, "container"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var hits atomic.Int32
			_, admin := updateEnv(t, "1.3.0", "1.3.1", c.on, &hits)
			fakeUpdateHost(t, c.helper, c.container)
			_, m := admin.do("GET", updateAPI, nil)
			if m["setup"] != c.setup || m["selfUpdate"] != (c.setup == "ready") {
				t.Fatalf("got setup=%v selfUpdate=%v", m["setup"], m["selfUpdate"])
			}
			if c.setup != "ready" {
				resp, m := admin.do("POST", updateAPI, map[string]any{"version": "1.3.1", "reauth": map[string]string{"password": pw}})
				if resp.StatusCode != http.StatusConflict || m["error"] != "update_unsupported" {
					t.Fatalf("request without a working helper: %d %v", resp.StatusCode, m)
				}
			}
		})
	}
}
