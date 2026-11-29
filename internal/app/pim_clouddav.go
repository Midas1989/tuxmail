// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Midas1989/Mailclient/internal/domain"
	"github.com/Midas1989/Mailclient/internal/providers/caldav"
	"github.com/Midas1989/Mailclient/internal/providers/carddav"
	"github.com/Midas1989/Mailclient/internal/providers/dav"
	"github.com/Midas1989/Mailclient/internal/providers/safehttp"
)

// Calendars and address books of a Nextcloud account (CalDAV/CardDAV of the
// same server and login) and the per-collection selection of DAV accounts.
//
// Selection model: Account.Extra lists the collections the user deselected
// (caldavExcluded / carddavExcluded, newline separated URLs). Collections
// that appear on the server later are therefore synced by default. The
// sync (syncCalDAVAccount / syncCardDAVAccount) skips excluded collections
// and, as for collections deleted on the server, removes their local copy
// (events, tasks, contacts) - nothing stays behind hidden. Unsynced local
// changes are pushed first (SetAccountDavCollections).

const (
	extraCalExcluded  = "caldavExcluded"
	extraCardExcluded = "carddavExcluded"
	// extraCloudAccount links a DAV account created from a cloud account.
	extraCloudAccount = "cloudAccountId"
)

// DavCollection is a calendar or address book found on a DAV server.
type DavCollection struct {
	URL         string `json:"url"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"`
	ReadOnly    bool   `json:"readOnly,omitempty"`
	// Enabled is set for the collections that are (or, in a discovery for a
	// new account, would be) synced.
	Enabled bool `json:"enabled"`
}

// DavCollections are the collections of a DAV server.
type DavCollections struct {
	Calendars    []DavCollection `json:"calendars"`
	AddressBooks []DavCollection `json:"addressBooks"`
}

// CloudDavSetupInput creates the CalDAV/CardDAV account of a Nextcloud
// account for the selected collections (URLs from DiscoverCloudDav).
type CloudDavSetupInput struct {
	CloudAccountID int64    `json:"cloudAccountId"`
	Calendars      []string `json:"calendars"`
	AddressBooks   []string `json:"addressBooks"`
}

// DavSelectionInput are the collections to sync (all others are not).
type DavSelectionInput struct {
	Calendars    []string `json:"calendars"`
	AddressBooks []string `json:"addressBooks"`
}

func davExcluded(acc domain.Account, key string) []string {
	var out []string
	for _, l := range strings.Split(acc.Extra[key], "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// davIsExcluded reports whether u is in list (same path, see dav.SamePath).
func davIsExcluded(list []string, u string) bool {
	return slices.ContainsFunc(list, func(e string) bool { return dav.SamePath(e, u) })
}

// nextcloudDAVBase is the DAV root of a Nextcloud server.
func nextcloudDAVBase(server string) string {
	return strings.TrimSuffix(server, "/") + "/remote.php/dav/"
}

// ncDavClient builds a DAV client for a Nextcloud account with the stored
// app password; the password never leaves the server side.
func (a *App) ncDavClient(ctx context.Context, id int64) (domain.Account, *dav.Client, error) {
	acc, err := a.cloudAccount(ctx, id)
	if err != nil {
		return acc, nil, err
	}
	if acc.Kind != domain.KindNextcloud {
		return acc, nil, Errorf(http.StatusNotImplemented, CodeNotSupported, "calendars and contacts are only offered for Nextcloud accounts")
	}
	raw, err := a.opts.Secrets.Get(acc.SecretRef)
	if err != nil {
		return acc, nil, &Error{Code: "cloud_auth", Status: http.StatusUnauthorized, Message: "no credentials stored for this cloud account", Err: err}
	}
	var s ncSecret
	if err := json.Unmarshal(raw, &s); err != nil {
		return acc, nil, err
	}
	c := &dav.Client{HTTP: a.pimHTTP(), Username: acc.Extra["user"], Password: s.AppPassword, UserAgent: "TuxMail/" + a.opts.Version}
	return acc, c, nil
}

func toDavCollections(cols []dav.Collection, excluded []string) []DavCollection {
	out := []DavCollection{}
	for _, c := range cols {
		out = append(out, DavCollection{URL: c.URL, Name: c.Name, Description: c.Description, Color: c.Color, ReadOnly: c.ReadOnly,
			Enabled: !davIsExcluded(excluded, c.URL)})
	}
	return out
}

// DiscoverCloudDav lists the calendars and address books on the server of a
// Nextcloud account (PROPFIND discovery with its own credentials; only the
// account's server is contacted). All collections are marked enabled.
func (a *App) DiscoverCloudDav(ctx context.Context, cloudID int64) (DavCollections, error) {
	acc, c, err := a.ncDavClient(ctx, cloudID)
	if err != nil {
		return DavCollections{}, cloudErr(err)
	}
	base := nextcloudDAVBase(acc.Extra["server"])
	res, _, _, err := a.discoverDav(ctx, c, base, base, nil, nil)
	return res, err
}

// discoverDav runs CalDAV and CardDAV discovery; an empty start skips that
// service. It fails only when no requested service answers. The bools
// report which services succeeded.
func (a *App) discoverDav(ctx context.Context, c *dav.Client, calStart, cardStart string, calExcl, cardExcl []string) (DavCollections, bool, bool, error) {
	res := DavCollections{Calendars: []DavCollection{}, AddressBooks: []DavCollection{}}
	var calOK, cardOK bool
	var errs []error
	if calStart != "" {
		if da, err := caldav.Discover(ctx, c, calStart); err != nil {
			errs = append(errs, err)
		} else {
			calOK, res.Calendars = true, toDavCollections(da.Calendars, calExcl)
		}
	}
	if cardStart != "" {
		if da, err := carddav.Discover(ctx, c, cardStart); err != nil {
			errs = append(errs, err)
		} else {
			cardOK, res.AddressBooks = true, toDavCollections(da.AddressBooks, cardExcl)
		}
	}
	if !calOK && !cardOK {
		if len(errs) == 0 {
			return res, false, false, invalid("no CalDAV or CardDAV address")
		}
		return res, false, false, &Error{Code: "dav_unreachable", Status: http.StatusBadGateway,
			Message: "calendars and contacts could not be read: " + connectionMessage(errs[0]), Err: errors.Join(errs...)}
	}
	return res, calOK, cardOK, nil
}

// excludedFrom returns the URLs of cols that are not in selected.
func excludedFrom(cols []DavCollection, selected []string) []string {
	var out []string
	for _, c := range cols {
		if !davIsExcluded(selected, c.URL) {
			out = append(out, c.URL)
		}
	}
	return out
}

func validSelection(cols []DavCollection, selected []string) error {
	for _, s := range selected {
		if !slices.ContainsFunc(cols, func(c DavCollection) bool { return dav.SamePath(c.URL, s) }) {
			return invalid("%q is not a collection of this server", SanitizeErrorText(s))
		}
	}
	return nil
}

// SetupCloudDav creates (or updates) the CalDAV/CardDAV account of a
// Nextcloud account with the same login and restricted to the selected
// collections, and runs the first sync. The app password is copied
// server-side into the new account's own secret.
func (a *App) SetupCloudDav(ctx context.Context, in CloudDavSetupInput) (Account, error) {
	nc, c, err := a.ncDavClient(ctx, in.CloudAccountID)
	if err != nil {
		return Account{}, cloudErr(err)
	}
	if len(in.Calendars)+len(in.AddressBooks) == 0 {
		return Account{}, invalid("select at least one calendar or address book")
	}
	base := nextcloudDAVBase(nc.Extra["server"])
	found, calOK, cardOK, err := a.discoverDav(ctx, c, base, base, nil, nil)
	if err != nil {
		return Account{}, err
	}
	if err := validSelection(found.Calendars, in.Calendars); err != nil {
		return Account{}, err
	}
	if err := validSelection(found.AddressBooks, in.AddressBooks); err != nil {
		return Account{}, err
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return Account{}, invalid("invalid server address")
	}
	port, tls := 443, domain.TLSImplicit
	if u.Scheme == "http" {
		port, tls = 80, domain.TLSNone
	}
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	extra := map[string]string{extraDavUsername: nc.Extra["user"], extraCloudAccount: strconv.FormatInt(nc.ID, 10),
		extraCalExcluded:  strings.Join(excludedFrom(found.Calendars, in.Calendars), "\n"),
		extraCardExcluded: strings.Join(excludedFrom(found.AddressBooks, in.AddressBooks), "\n")}
	if calOK {
		extra[extraCalDAV] = base
	}
	if cardOK {
		extra[extraCardDAV] = base
	}
	if safehttp.IsInsecure(base) {
		extra[safehttp.ExtraAllowInsecure] = "true" // the user connected this server already
	}
	accs, err := a.st.ListAccounts(ctx)
	if err != nil {
		return Account{}, err
	}
	var acc domain.Account
	for _, x := range accs {
		if (x.Kind == domain.KindCalDAV || x.Kind == domain.KindCardDAV) && x.Extra[extraCloudAccount] == extra[extraCloudAccount] {
			acc = x
		}
	}
	incoming := &domain.ServerConfig{Host: u.Hostname(), Port: port, TLS: tls, Auth: domain.AuthPassword, Username: nc.Extra["user"]}
	if acc.ID == 0 {
		acc = domain.Account{Kind: domain.KindCalDAV, DisplayName: "Nextcloud (" + u.Host + ")", Enabled: true, Incoming: incoming, Extra: extra, SortOrder: len(accs)}
		id, err := a.st.CreateAccount(ctx, acc)
		if err != nil {
			return Account{}, err
		}
		acc.ID = id
	} else {
		if acc.Extra == nil {
			acc.Extra = map[string]string{}
		}
		for k, v := range extra {
			acc.Extra[k] = v
		}
		acc.Incoming, acc.Enabled = incoming, true
	}
	if err := a.copyCloudSecret(&acc, c.Password); err != nil {
		return Account{}, err
	}
	if err := a.st.UpdateAccount(ctx, acc); err != nil {
		return Account{}, err
	}
	if err := a.SyncPIM(ctx); err != nil {
		a.log.Warn("app: first DAV sync failed", "account", acc.ID, "err", err)
	}
	a.hub.Publish(Event{Type: EventAccountUpdated, AccountID: acc.ID})
	return a.st.GetAccount(ctx, acc.ID)
}

func (a *App) copyCloudSecret(acc *domain.Account, password string) error {
	ref := accountSecretRef(acc.ID)
	if err := a.opts.Secrets.Set(ref, []byte(password)); err != nil {
		return err
	}
	acc.SecretRef = ref
	return nil
}

// refreshLinkedDavSecret keeps the password of DAV accounts created from a
// cloud account in step when the cloud login is renewed.
func (a *App) refreshLinkedDavSecret(ctx context.Context, cloudID int64, password string) {
	accs, err := a.st.ListAccounts(ctx)
	if err != nil {
		return
	}
	for _, x := range accs {
		if (x.Kind == domain.KindCalDAV || x.Kind == domain.KindCardDAV) && x.Extra[extraCloudAccount] == strconv.FormatInt(cloudID, 10) {
			if err := a.copyCloudSecret(&x, password); err == nil {
				_ = a.st.UpdateAccount(ctx, x)
			}
		}
	}
}

// cloudDavAccountID returns the DAV account created from a cloud account (0
// if none).
func (a *App) cloudDavAccountID(ctx context.Context, cloudID int64) int64 {
	accs, err := a.st.ListAccounts(ctx)
	if err != nil {
		return 0
	}
	for _, x := range accs {
		if (x.Kind == domain.KindCalDAV || x.Kind == domain.KindCardDAV) && x.Extra[extraCloudAccount] == strconv.FormatInt(cloudID, 10) {
			return x.ID
		}
	}
	return 0
}

func (a *App) davAccount(ctx context.Context, id int64) (domain.Account, error) {
	acc, err := a.st.GetAccount(ctx, id)
	if err != nil {
		return acc, err
	}
	if acc.Extra[extraCalDAV] == "" && acc.Extra[extraCardDAV] == "" {
		return acc, Errorf(http.StatusConflict, CodeNotSupported, "this account has no calendars or address books")
	}
	return acc, nil
}

// ListAccountDavCollections discovers all calendars and address books of a
// CalDAV/CardDAV account and marks the synced ones.
func (a *App) ListAccountDavCollections(ctx context.Context, id int64) (DavCollections, error) {
	acc, err := a.davAccount(ctx, id)
	if err != nil {
		return DavCollections{}, err
	}
	c, err := a.davClient(ctx, acc)
	if err != nil {
		return DavCollections{}, err
	}
	res, _, _, err := a.discoverDav(ctx, c, acc.Extra[extraCalDAV], acc.Extra[extraCardDAV],
		davExcluded(acc, extraCalExcluded), davExcluded(acc, extraCardExcluded))
	return res, err
}

// SetAccountDavCollections stores which collections of a CalDAV/CardDAV
// account are synced. Deselected collections are removed locally (their
// server data is untouched; selecting them again downloads them anew);
// pending local changes are pushed before.
func (a *App) SetAccountDavCollections(ctx context.Context, id int64, in DavSelectionInput) (DavCollections, error) {
	acc, err := a.davAccount(ctx, id)
	if err != nil {
		return DavCollections{}, err
	}
	c, err := a.davClient(ctx, acc)
	if err != nil {
		return DavCollections{}, err
	}
	found, _, _, err := a.discoverDav(ctx, c, acc.Extra[extraCalDAV], acc.Extra[extraCardDAV], nil, nil)
	if err != nil {
		return DavCollections{}, err
	}
	if err := validSelection(found.Calendars, in.Calendars); err != nil {
		return DavCollections{}, err
	}
	if err := validSelection(found.AddressBooks, in.AddressBooks); err != nil {
		return DavCollections{}, err
	}
	calEx, cardEx := excludedFrom(found.Calendars, in.Calendars), excludedFrom(found.AddressBooks, in.AddressBooks)
	if len(calEx) > len(davExcluded(acc, extraCalExcluded)) || len(cardEx) > len(davExcluded(acc, extraCardExcluded)) {
		_ = a.SyncPIM(ctx) // push unsynced changes of collections about to be removed
	}
	if acc, err = a.st.GetAccount(ctx, id); err != nil {
		return DavCollections{}, err
	}
	if acc.Extra == nil {
		acc.Extra = map[string]string{}
	}
	acc.Extra[extraCalExcluded], acc.Extra[extraCardExcluded] = strings.Join(calEx, "\n"), strings.Join(cardEx, "\n")
	if err := a.st.UpdateAccount(ctx, acc); err != nil {
		return DavCollections{}, err
	}
	if err := a.SyncPIM(ctx); err != nil {
		a.log.Info("app: DAV sync after selection failed", "account", id, "err", err)
	}
	a.hub.Publish(Event{Type: EventAccountUpdated, AccountID: id})
	return a.ListAccountDavCollections(ctx, id)
}

// ==== Wails bindings ===========================================================

func (x *Api) DiscoverCloudDav(cloudID int64) (DavCollections, error) {
	return r1(x.app.DiscoverCloudDav(x.ctx, cloudID))
}
func (x *Api) SetupCloudDav(in CloudDavSetupInput) (Account, error) {
	return r1(x.app.SetupCloudDav(x.ctx, in))
}
func (x *Api) ListAccountDavCollections(id int64) (DavCollections, error) {
	return r1(x.app.ListAccountDavCollections(x.ctx, id))
}
func (x *Api) SetAccountDavCollections(id int64, in DavSelectionInput) (DavCollections, error) {
	return r1(x.app.SetAccountDavCollections(x.ctx, id, in))
}
