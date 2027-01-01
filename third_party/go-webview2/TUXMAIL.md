# go-webview2 v1.0.23, patched for TuxMail

Copy of `github.com/wailsapp/go-webview2` v1.0.23 (MIT, see `LICENSE`), used through the `replace` line in the
repository's `go.mod`. Only the packages Wails needs are here (no `pkg/webview2`, no native loader and its DLLs).

**Why:** upstream ends the whole process (`os.Exit(1)`) when WebView2 refuses a keyboard focus request. That happens when
a file dialog closes: Windows sends `WM_SETFOCUS` while the window is still disabled. TuxMail closed itself when
attaching a file.

**Changes** (marked `TuxMail patch` in `pkg/edge/chromium.go`): a failed `MoveFocus` and a failed web message are logged
instead of ending the program; `Focus()` without a controller does nothing. Test: `pkg/edge/focus_test.go` (Windows).

**Remove** this directory and the `replace` line once a release contains the fix:
<https://github.com/wailsapp/go-webview2/pull/41>, <https://github.com/wailsapp/wails/pull/6748>. While the `replace` line
exists, a newer go-webview2 required by a Wails update is **not** used; copy it here and apply the changes again.
