//go:build windows

package edge

import (
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

// A refused focus request ended the process (os.Exit in errorCallback), so the
// call runs in a child process.
func TestFocusRefusedKeepsProcess(t *testing.T) {
	if os.Getenv("TUXMAIL_FOCUS_CHILD") == "1" {
		called := false
		refuse := NewComProc(func(_, _ uintptr) uintptr {
			called = true
			return uintptr(windows.E_INVALIDARG)
		})
		e := NewChromium()
		e.Focus() // no controller yet
		e.controller = &ICoreWebView2Controller{vtbl: &_ICoreWebView2ControllerVtbl{MoveFocus: refuse}}
		e.Focus()
		if !called {
			os.Exit(3)
		}
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestFocusRefusedKeepsProcess$")
	cmd.Env = append(os.Environ(), "TUXMAIL_FOCUS_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("a refused focus ended the program: %v\n%s", err, out)
	}
}
