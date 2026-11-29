// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const probeICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nX-WR-CALNAME:Schulferien\r\nBEGIN:VEVENT\r\nUID:1\r\nDTSTART:20261221T000000Z\r\nSUMMARY:Ferien\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

// What the user pastes decides nothing: the address itself tells whether it
// is a feed or a CalDAV server, and which scheme answers.
func TestProbeCalendarURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/feed.ics":
			_, _ = w.Write([]byte("\xef\xbb\xbf" + probeICS))
		case strings.HasPrefix(r.URL.Path, "/radicale"):
			w.Header().Set("WWW-Authenticate", `Basic realm="Radicale"`)
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/.well-known/caldav" && r.Method == "PROPFIND":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/nextcloud":
			_, _ = w.Write([]byte("<html>Login</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	// A second server without the well-known entry: plain web page.
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>Hallo</html>"))
	}))
	defer web.Close()

	a := newPlainApp(t)
	ctx := context.Background()
	cases := []struct {
		in, kind, url, name string
		insecure            bool
	}{
		{"webcal://" + host + "/feed.ics", CalendarProbeICS, "http://" + host + "/feed.ics", "Schulferien", false},
		{host + "/feed.ics", CalendarProbeICS, "http://" + host + "/feed.ics", "Schulferien", false},
		{"  " + srv.URL + "/feed.ics ", CalendarProbeICS, srv.URL + "/feed.ics", "Schulferien", false},
		{srv.URL + "/radicale/anna/", CalendarProbeCalDAV, srv.URL + "/radicale/anna/", "", true},
		{srv.URL + "/nextcloud", CalendarProbeCalDAV, srv.URL + "/nextcloud", "", true},
		{web.URL, CalendarProbeUnknown, web.URL + "/", "", true},
	}
	for _, c := range cases {
		p, err := a.ProbeCalendarURL(ctx, c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if p.Kind != c.kind || p.URL != c.url || p.Name != c.name || p.Insecure != c.insecure {
			t.Errorf("%q: got %+v, want kind=%s url=%s name=%q insecure=%v", c.in, p, c.kind, c.url, c.name, c.insecure)
		}
	}

	if _, err := a.ProbeCalendarURL(ctx, "webcals://"+host+"/feed.ics"); err == nil {
		t.Error("webcals fell back to http")
	}
	if _, err := a.ProbeCalendarURL(ctx, "ftp://"+host); err == nil {
		t.Error("ftp accepted")
	}
	if _, err := a.ProbeCalendarURL(ctx, ""); err == nil {
		t.Error("empty address accepted")
	}
}
