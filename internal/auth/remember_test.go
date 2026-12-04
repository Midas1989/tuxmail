// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Midas1989/Mailclient/internal/config"
)

// "Stay signed in on this device": the session survives the 2 h idle and 12 h
// limits, lasts remember_lifetime from the last use by a person, is listed,
// survives Cleanup while in use and gives no other rights than a web session.
func TestRememberedWebSession(t *testing.T) {
	s, clk := newTestService(t)
	mustUser(t, s, "rita", RoleUser, goodPW)
	ctx := context.Background()
	active := WithUserActivity(ctx)
	res, err := s.Login(ctx, LoginRequest{Login: "rita", Password: goodPW, Client: ClientInfo{IP: "192.0.2.1", Remember: true}})
	if err != nil {
		t.Fatal(err)
	}
	tok := res.Token
	if !res.Session.Remembered() || res.Session.Kind != KindWeb {
		t.Fatalf("session %+v", res.Session)
	}
	if d := res.Session.ExpiresAt.Sub(clk.Now()); d < 89*24*time.Hour {
		t.Fatalf("expiry in %v", d)
	}

	// Closed app for three days, then used again: still signed in, expiry moved on.
	clk.Add(72 * time.Hour)
	if err := s.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	sess, _, err := s.Authenticate(active, tok, "192.0.2.1")
	if err != nil {
		t.Fatal("remembered session ended after 3 days:", err)
	}
	if !sess.Renewed || sess.ExpiresAt.Sub(clk.Now()) < 89*24*time.Hour {
		t.Fatalf("not renewed: %+v", sess)
	}
	if list, _ := s.ListSessions(ctx, sess.UserID); len(list) != 1 || !list[0].Remembered() {
		t.Fatalf("listed %+v", list)
	}
	if err := s.CheckSession(ctx, sess.UserID, sess.ID); err != nil {
		t.Fatal(err)
	}

	// 89 days without use: still there; 91 days: gone.
	clk.Add(89 * 24 * time.Hour)
	if _, _, err := s.Authenticate(ctx, tok, "192.0.2.1"); err != nil {
		t.Fatal("ended before remember_lifetime:", err)
	}
	clk.Add(2 * 24 * time.Hour)
	if err := s.CheckSession(ctx, sess.UserID, sess.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after remember_lifetime: %v", err)
	}
	if _, _, err := s.Authenticate(ctx, tok, "192.0.2.1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after remember_lifetime: %v", err)
	}

	// Without the choice: the normal limits.
	res, err = s.Login(ctx, LoginRequest{Login: "rita", Password: goodPW, Client: ClientInfo{IP: "192.0.2.1"}})
	if err != nil || res.Session.Remembered() {
		t.Fatalf("normal login: %v %+v", err, res.Session)
	}
	clk.Add(3 * time.Hour)
	if _, _, err := s.Authenticate(ctx, res.Token, "192.0.2.1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("normal session after 3 h idle: %v", err)
	}
}

// A device token cannot be made a remembered web session, and with
// remember_lifetime 0 the option is off (also for sessions made before).
func TestRememberOffAndDevice(t *testing.T) {
	s, clk := newTestService(t, func(c *config.Config) { c.Auth.RememberLifetime = 0 })
	mustUser(t, s, "olga", RoleUser, goodPW)
	ctx := context.Background()
	res, err := s.Login(ctx, LoginRequest{Login: "olga", Password: goodPW, Client: ClientInfo{IP: "192.0.2.1", Remember: true}})
	if err != nil || res.Session.Remembered() {
		t.Fatalf("remember while off: %v %+v", err, res.Session)
	}
	clk.Add(3 * time.Hour)
	if _, _, err := s.Authenticate(ctx, res.Token, "192.0.2.1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session with remember off after 3 h idle: %v", err)
	}

	s2, _ := newTestService(t)
	mustUser(t, s2, "dora", RoleUser, goodPW)
	dev, err := s2.Login(ctx, LoginRequest{Login: "dora", Password: goodPW, Kind: KindDevice,
		Client: ClientInfo{IP: "192.0.2.1", DeviceName: "Handy", PubKey: make([]byte, 32), Remember: true}})
	if err != nil || dev.Session.Remembered() || dev.Session.HasScope(ScopeRemember) {
		t.Fatalf("device token: %v %+v", err, dev.Session)
	}
}
