// SPDX-License-Identifier: AGPL-3.0-or-later

package config

// Update configures the version check and the one-click update of the
// administration (internal/update, internal/server/api_admin_update.go).
type Update struct {
	// Check lets administrators see whether a newer release exists (one
	// request to the GitHub releases API every few hours). Default: true.
	Check bool `yaml:"check"`
	// SelfUpdate tells the server that the root update helper
	// (tuxmail-update.path, installed by the Ansible role) is present. Without
	// it the administration only shows the command to update by hand. It is
	// never true in the Docker image.
	SelfUpdate bool `yaml:"self_update"`
}
