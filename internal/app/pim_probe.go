// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Midas1989/Mailclient/internal/pim/ical"
)

// Kinds of a calendar address found by ProbeCalendarURL.
const (
	CalendarProbeICS     = "ics"     // a calendar file (ICS/webcal feed): subscribe
	CalendarProbeCalDAV  = "caldav"  // a CalDAV server: connect with a login
	CalendarProbeUnknown = "unknown" // reachable, but neither
)

// CalendarProbe is what ProbeCalendarURL found at an address.
type CalendarProbe struct {
	Kind string `json:"kind"`
	// URL is the address to use, with the scheme that worked
	// (webcal://x and x become https://x or http://x).
	URL string `json:"url"`
	// Name is the calendar's own name (X-WR-CALNAME) of an ICS feed.
	Name string `json:"name,omitempty"`
	// Insecure is set for plain http: a CalDAV login would be sent in clear text.
	Insecure bool `json:"insecure,omitempty"`
}

// probeCandidates lists the addresses to try for what the user typed:
// webcal:// and an address without scheme try https first, then http.
func probeCandidates(raw string) ([]string, error) {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(s)
	var out []string
	switch {
	case strings.HasPrefix(lower, "webcals://"):
		out = []string{"https://" + s[len("webcals://"):]}
	case strings.HasPrefix(lower, "webcal://"):
		rest := s[len("webcal://"):]
		out = []string{"https://" + rest, "http://" + rest}
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
		out = []string{s}
	case strings.Contains(s, "://"):
		return nil, invalid("unsupported address %q: use https://, http:// or webcal://", SanitizeErrorText(s))
	default:
		out = []string{"https://" + s, "http://" + s}
	}
	for i, c := range out {
		u, err := url.Parse(c)
		if err != nil || u.Host == "" || strings.ContainsAny(u.Host, " \t") {
			return nil, invalid("not a valid address: %q", SanitizeErrorText(s))
		}
		if u.Path == "" {
			u.Path = "/"
		}
		out[i] = u.String()
	}
	return out, nil
}

// ProbeCalendarURL finds out what an address the user pasted is: an ICS
// feed to subscribe to or a CalDAV server to log in to, and which scheme
// (https or http) answers. Nothing is stored.
func (a *App) ProbeCalendarURL(ctx context.Context, raw string) (CalendarProbe, error) {
	cands, err := probeCandidates(raw)
	if err != nil {
		return CalendarProbe{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	hc := a.pimHTTP()
	if hc == nil {
		hc = http.DefaultClient
	}
	var lastErr error
	for _, c := range cands {
		p, err := probeOne(ctx, hc, c)
		if err != nil {
			lastErr = err
			continue // not reachable with this scheme: try the next
		}
		p.URL, p.Insecure = c, strings.HasPrefix(c, "http://")
		if p.Kind == CalendarProbeICS && strings.HasPrefix(c, "http://") {
			p.Insecure = false // a public feed has no login to protect
		}
		return p, nil
	}
	return CalendarProbe{}, Errorf(http.StatusBadRequest, CodeInvalidInput, "address not reachable: %s", connectionMessage(lastErr))
}

// probeOne asks one address. An error means it could not be reached at all.
func probeOne(ctx context.Context, hc *http.Client, target string) (CalendarProbe, error) {
	// 1. A calendar file answers a plain GET with BEGIN:VCALENDAR.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return CalendarProbe{}, err
	}
	req.Header.Set("Accept", "text/calendar, */*;q=0.5")
	resp, err := hc.Do(req)
	if err != nil {
		return CalendarProbe{}, err
	}
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	_ = resp.Body.Close()
	body := bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), " \t\r\n")
	if resp.StatusCode == http.StatusOK && bytes.HasPrefix(bytes.ToUpper(body[:min(len(body), 15)]), []byte("BEGIN:VCALENDAR")) {
		p := CalendarProbe{Kind: CalendarProbeICS}
		if root, err := ical.Parse(string(head)); err == nil {
			p.Name = root.Text("X-WR-CALNAME")
		}
		return p, nil
	}
	davHeader := resp.Header.Get("DAV")
	if resp.StatusCode == http.StatusUnauthorized || strings.Contains(davHeader, "calendar-access") {
		return CalendarProbe{Kind: CalendarProbeCalDAV}, nil // a login is asked for: a DAV server (Radicale, Baïkal, …)
	}
	// 2. A WebDAV server answers PROPFIND (207) or asks for a login.
	if isDAV(ctx, hc, target) {
		return CalendarProbe{Kind: CalendarProbeCalDAV}, nil
	}
	// 3. Servers like Nextcloud announce CalDAV at /.well-known/caldav.
	if u, err := url.Parse(target); err == nil {
		u.Path, u.RawQuery = "/.well-known/caldav", ""
		if isDAV(ctx, hc, u.String()) {
			return CalendarProbe{Kind: CalendarProbeCalDAV}, nil
		}
	}
	return CalendarProbe{Kind: CalendarProbeUnknown}, nil
}

// isDAV reports whether target answers a PROPFIND like a (Cal)DAV server.
func isDAV(ctx context.Context, hc *http.Client, target string) bool {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", target, strings.NewReader(`<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`))
	if err != nil {
		return false
	}
	req.Header.Set("Depth", "0")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	resp, err := hc.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusMultiStatus || resp.StatusCode == http.StatusUnauthorized || strings.Contains(resp.Header.Get("DAV"), "calendar-access")
}
