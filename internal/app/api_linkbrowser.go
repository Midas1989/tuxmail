// SPDX-License-Identifier: AGPL-3.0-or-later

package app

// Wails bindings of the browser for links (linkbrowser.go).

func (x *Api) LinkBrowser() (LinkBrowserInfo, error) { return r1(x.app.LinkBrowser(x.ctx)) }
func (x *Api) ChooseLinkBrowser() (LinkBrowserInfo, error) {
	return r1(x.app.ChooseLinkBrowser(x.ctx))
}
func (x *Api) ResetLinkBrowser() error { return werr(x.app.ResetLinkBrowser(x.ctx)) }
func (x *Api) OpenLink(url string) (string, error) {
	return r1(x.app.OpenLink(x.ctx, url))
}
