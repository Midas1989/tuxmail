// SPDX-License-Identifier: AGPL-3.0-or-later

package app_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Midas1989/Mailclient/internal/app"
	"github.com/Midas1989/Mailclient/internal/providers/davtest"
)

// ncDavMux serves CalDAV and CardDAV of one Nextcloud-like host below
// /remote.php/dav/ from two davtest servers and records the credentials.
func ncDavMux(t *testing.T, cal, card *davtest.Server) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var users []string
	proxy := func(target string) *httputil.ReverseProxy {
		u, _ := url.Parse(target)
		return httputil.NewSingleHostReverseProxy(u)
	}
	calP, cardP := proxy(cal.URL), proxy(card.URL)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); ok && p != "" {
			mu.Lock()
			users = append(users, u)
			mu.Unlock()
		}
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if strings.HasPrefix(r.URL.Path, "/remote.php/dav") {
			r.URL.Path = "/alice/"
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/alice/contacts/"), bytes.Contains(body, []byte("addressbook-home-set")), r.Method == "REPORT" && bytes.Contains(body, []byte("addressbook")):
			cardP.ServeHTTP(w, r)
		default:
			calP.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), users...) }
}

func TestCloudDavSetupAndSelection(t *testing.T) {
	ctx := context.Background()
	f := newCloudFixture(t)
	_, nc := addNextcloud(t, f)
	cal := davtest.NewCalDAV(davtest.Options{SyncCollection: true, Second: true})
	defer cal.Close()
	card := davtest.NewCardDAV(davtest.Options{Second: true})
	defer card.Close()
	cal.Store.Put(davtest.SecondCalendarPath+"p.ics", "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:x\nBEGIN:VEVENT\nUID:p-1\nDTSTAMP:20261101T000000Z\n"+
		"DTSTART:20261104T100000Z\nDTEND:20261104T110000Z\nSUMMARY:Private one\nEND:VEVENT\nEND:VCALENDAR\n")
	card.Store.Put(davtest.AddressBookPath+"a.vcf", "BEGIN:VCARD\nVERSION:3.0\nUID:a\nFN:Anna Alt\nN:Alt;Anna;;;\nEND:VCARD\n")
	mux, users := ncDavMux(t, cal, card)
	// Point the Nextcloud account at the combined test host.
	acc := must[app.Account](t)(f.st.GetAccount(ctx, nc.ID))
	acc.Extra["server"] = mux.URL
	if err := f.st.UpdateAccount(ctx, acc); err != nil {
		t.Fatal(err)
	}

	found := must[app.DavCollections](t)(f.a.DiscoverCloudDav(ctx, nc.ID))
	if len(found.Calendars) != 2 || len(found.AddressBooks) != 2 || !found.Calendars[0].Enabled || found.Calendars[1].Name != "Private" {
		t.Fatalf("discovery %+v", found)
	}
	work, private := found.Calendars[0].URL, found.Calendars[1].URL
	contacts, family := found.AddressBooks[0].URL, found.AddressBooks[1].URL

	// Unknown collections and empty selections are refused.
	if _, err := f.a.SetupCloudDav(ctx, app.CloudDavSetupInput{CloudAccountID: nc.ID, Calendars: []string{mux.URL + "/evil/"}}); err == nil {
		t.Fatal("foreign collection accepted")
	}
	if _, err := f.a.SetupCloudDav(ctx, app.CloudDavSetupInput{CloudAccountID: nc.ID}); err == nil {
		t.Fatal("empty selection accepted")
	}

	dacc := must[app.Account](t)(f.a.SetupCloudDav(ctx, app.CloudDavSetupInput{CloudAccountID: nc.ID,
		Calendars: []string{work}, AddressBooks: []string{contacts}}))
	if dacc.Kind != "caldav" || dacc.Extra["cloudAccountId"] == "" {
		t.Fatalf("account %+v", dacc)
	}
	if got := users(); len(got) == 0 || got[0] != nc.User {
		t.Fatalf("DAV login did not use the cloud login: %v", got)
	}
	calNames := func() []string {
		var out []string
		for _, c := range must[[]app.PimCalendar](t)(f.a.ListCalendars(ctx)) {
			if c.Kind == "caldav" {
				out = append(out, c.Name)
			}
		}
		return out
	}
	bookNames := func() []string {
		var out []string
		for _, b := range must[[]app.PimAddressBook](t)(f.a.ListAddressBooks(ctx)) {
			if b.AccountID == dacc.ID {
				out = append(out, b.Name)
			}
		}
		return out
	}
	if c := calNames(); len(c) != 1 || c[0] != "Work" {
		t.Fatalf("calendars %v", c)
	}
	if b := bookNames(); len(b) != 1 || b[0] != "Contacts" {
		t.Fatalf("books %v", b)
	}
	// The cloud account links to the DAV account.
	for _, ca := range must[[]app.CloudAccount](t)(f.a.ListCloudAccounts(ctx)) {
		if ca.DAV == nil || ca.DAV.AccountID != dacc.ID {
			t.Fatalf("cloud account %+v", ca)
		}
	}
	// A second setup updates instead of duplicating.
	again := must[app.Account](t)(f.a.SetupCloudDav(ctx, app.CloudDavSetupInput{CloudAccountID: nc.ID, Calendars: []string{work}, AddressBooks: []string{contacts}}))
	if again.ID != dacc.ID {
		t.Fatalf("duplicate DAV account %d", again.ID)
	}

	// Later: enable Private, drop the address books.
	cols := must[app.DavCollections](t)(f.a.ListAccountDavCollections(ctx, dacc.ID))
	if !cols.Calendars[0].Enabled || cols.Calendars[1].Enabled || cols.AddressBooks[1].Enabled {
		t.Fatalf("state %+v", cols)
	}
	cols = must[app.DavCollections](t)(f.a.SetAccountDavCollections(ctx, dacc.ID, app.DavSelectionInput{Calendars: []string{work, private}}))
	if !cols.Calendars[1].Enabled || cols.AddressBooks[0].Enabled {
		t.Fatalf("after set %+v", cols)
	}
	if c := calNames(); len(c) != 2 {
		t.Fatalf("calendars %v", c)
	}
	if b := bookNames(); len(b) != 0 {
		t.Fatalf("deselected books kept locally: %v", b)
	}
	var privID int64
	for _, c := range must[[]app.PimCalendar](t)(f.a.ListCalendars(ctx)) {
		if c.Name == "Private" {
			privID = c.ID
		}
	}
	evs := must[[]app.CalendarEvent](t)(f.a.ListEvents(ctx, app.EventQuery{From: "2026-11-01T00:00:00Z", To: "2026-11-30T00:00:00Z", CalendarIDs: []int64{privID}}))
	if len(evs) != 1 || evs[0].Title != "Private one" {
		t.Fatalf("private events %+v", evs)
	}
	// Deselect again: calendar and its events are removed locally, the
	// server keeps them; the family book can be added on its own.
	must[app.DavCollections](t)(f.a.SetAccountDavCollections(ctx, dacc.ID, app.DavSelectionInput{Calendars: []string{work}, AddressBooks: []string{family}}))
	if c := calNames(); len(c) != 1 {
		t.Fatalf("calendars %v", c)
	}
	if b := bookNames(); len(b) != 1 || b[0] != "Family" {
		t.Fatalf("books %v", b)
	}
	if got := cal.Store.Get(davtest.SecondCalendarPath + "p.ics"); got == "" {
		t.Fatal("server data was touched")
	}
	if _, err := f.a.SetAccountDavCollections(ctx, dacc.ID, app.DavSelectionInput{Calendars: []string{"https://evil.example/x/"}}); err == nil {
		t.Fatal("foreign collection accepted")
	}
}

func TestCloudDavUnknownAccount(t *testing.T) {
	f := newCloudFixture(t)
	if _, err := f.a.DiscoverCloudDav(context.Background(), 9999); err == nil {
		t.Fatal("unknown account accepted")
	}
}
