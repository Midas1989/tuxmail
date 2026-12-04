// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Midas1989/Mailclient/internal/auth"
)

func cookieByName(resp *http.Response, suffix string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if strings.HasSuffix(c.Name, suffix) {
			return c
		}
	}
	return nil
}

// "Stay signed in on this device": session and CSRF cookie live
// remember_lifetime (the installed web app survives being closed); without it
// the CSRF cookie ends with the browser and the session cookie after 12 h.
func TestLoginRememberCookies(t *testing.T) {
	e := newEnv(t, Options{})
	e.user("rita", auth.RoleUser)

	b := e.browser()
	b.fetchCSRF()
	resp, m := b.do("POST", "/api/auth/login", map[string]any{"username": "rita", "password": pw, "remember": true})
	if resp.StatusCode != 200 || m["status"] != "ok" {
		t.Fatal(resp.Status, m)
	}
	sess, csrf := cookieByName(resp, sessionCookie), cookieByName(resp, csrfCookie)
	const days90 = 90 * 24 * 3600
	if sess == nil || sess.MaxAge != days90 || csrf == nil || csrf.MaxAge != days90 || !sess.HttpOnly {
		t.Fatalf("remembered cookies: %+v %+v", sess, csrf)
	}

	b2 := e.browser()
	b2.fetchCSRF()
	resp, _ = b2.do("POST", "/api/auth/login", map[string]any{"username": "rita", "password": pw})
	sess, csrf = cookieByName(resp, sessionCookie), cookieByName(resp, csrfCookie)
	if sess == nil || sess.MaxAge != 12*3600 || csrf == nil || csrf.MaxAge != 0 {
		t.Fatalf("normal cookies: %+v %+v", sess, csrf)
	}

	// The login page offers it (rememberDays) only when it is switched on.
	_, cfg := e.browser().do("GET", "/api/auth/config", nil)
	if cfg["rememberDays"] != float64(90) {
		t.Fatalf("rememberDays %v", cfg["rememberDays"])
	}
}
