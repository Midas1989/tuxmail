#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (C) 2026 Midas Wollinger and TuxMail contributors
#
# Writes DIST/tuxmail_<version>_deploy.tar.gz: the Ansible playbook, nginx,
# systemd and Docker files of this version (deploy/). The server package holds
# only the programs; installing a new version with an old copy of the playbook
# left out everything the role learned since (e.g. the update helper of 1.3.0).
# The role records its version (roles/tuxmail/ROLE_VERSION) and warns when it
# installs a newer server than itself.
#
#   build/package-deploy.sh VERSION
set -eu
# shellcheck source=lib.sh
. "$(dirname "$0")/lib.sh"

version=${1:?usage: package-deploy.sh VERSION}
name="tuxmail_${version}_deploy"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/$name" "$DIST"
cp -R "$ROOT/deploy/." "$work/$name/"
# No local state of a developer's checkout.
find "$work/$name" \( -name '*.retry' -o -name '.vault*' -o -name 'host_vars' -o -name '*.local.*' \) -prune -exec rm -rf {} +
# Own settings must survive unpacking over an existing setup: the example
# settings come as all.yml.example (a new setup copies it to all.yml).
mv "$work/$name/ansible/inventory/group_vars/all.yml" "$work/$name/ansible/inventory/group_vars/all.yml.example"
printf '%s\n' "$version" > "$work/$name/ansible/roles/tuxmail/ROLE_VERSION"
mktar "$DIST/$name.tar.gz" "$work" "$name"
log "wrote $DIST/$name.tar.gz"
