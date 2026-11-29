// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"encoding/json"
	"testing"
)

// TestAppPasskeyChallengeBoundToHost: M-6, server side. The app origin
// (android:apk-key-hash:...) is the same for every server that lists the app,
// so a malicious server could relay the challenge of this server to the app.
// What ties an assertion to this server is the RP ID hash (checked) and the
// relying party stored with the challenge (checked on completion).
func TestAppPasskeyChallengeBoundToHost(t *testing.T) {
	e := passkeyEnv(t, fastLogin, withAndroidApp)
	_, a := enrolPasskey(t, e, "anna")
	a.Origin = appOrigin

	// Relay: the app signs the challenge of this server for the relayer's RP ID.
	relayed := *a
	relayed.RPID = "relay.example"
	if r, m := appLogin(t, e, &relayed, "192.0.2.50", nil); r.StatusCode != 401 || m["access_token"] != nil {
		t.Fatalf("relayed to another rpId: %s %v", r.Status, m)
	}

	// A challenge issued for host A cannot be completed once this server is
	// addressed as host B (the stored relying party no longer matches).
	n := e.native("192.0.2.51")
	_, bm := n.do("POST", "/api/device/passkey/begin", nil)
	body := map[string]any{"challengeId": bm["challengeId"], "credential": json.RawMessage(a.Get(js(t, bm["publicKey"]))),
		"device_name": "x", "scope": "data"}
	old := e.cfg.PublicURL
	e.cfg.PublicURL = "https://other.example"
	r, m := n.do("POST", "/api/device/passkey/login", body)
	e.cfg.PublicURL = old
	if r.StatusCode != 401 || m["access_token"] != nil {
		t.Fatalf("challenge for another host: %s %v", r.Status, m)
	}
	// The challenge is consumed by the failed attempt.
	if r, _ := n.do("POST", "/api/device/passkey/login", body); r.StatusCode != 401 {
		t.Fatalf("reuse: %s", r.Status)
	}
	// Control: the same flow on the configured host works.
	if r, m := appLogin(t, e, a, "192.0.2.52", nil); r.StatusCode != 200 {
		t.Fatalf("control: %s %v", r.Status, m)
	}
}
