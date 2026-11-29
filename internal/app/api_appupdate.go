// SPDX-License-Identifier: AGPL-3.0-or-later

package app

// Wails bindings of the update of the desktop app (appupdate.go).

func (x *Api) AppUpdateStatus(refresh bool) (AppUpdateInfo, error) {
	return r1(x.app.AppUpdateStatus(x.ctx, refresh))
}
func (x *Api) SetAppUpdateAuto(on bool) error { return werr(x.app.SetAppUpdateAuto(x.ctx, on)) }
func (x *Api) AppUpdateInstall() (AppUpdateResult, error) {
	return r1(x.app.AppUpdateInstall(x.ctx))
}
func (x *Api) AppUpdateRestart() error { return werr(x.app.AppUpdateRestart(x.ctx)) }
