// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build !windows

package main

import (
	"os"
	"syscall"
)

// dataOwner returns the owner of a directory; false if it cannot be told.
func dataOwner(dir string) (int, bool) {
	fi, err := os.Stat(dir) // #nosec G703 -- CLI; path given by the user on their own command line
	if err != nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}
