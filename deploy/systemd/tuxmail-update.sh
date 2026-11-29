#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Beispiel (aus der Ansible-Rolle tuxmail erzeugt) – installieren nach /usr/local/sbin/tuxmail-update (0750).
#
# Aktualisiert TuxMail auf eine neuere Version aus den GitHub-Releases. Gestartet wird das Skript von
# tuxmail-update.service (root), sobald die Oberfläche (Einstellungen → Administration → Update) die Datei
#   /var/lib/tuxmail/update/request.json   {"version":"1.3.0"}
# angelegt hat. Die Datei enthält nur eine Versionsnummer, nie eine URL oder einen Befehl; sie gehört dem
# Dienstbenutzer und wird deshalb als nicht vertrauenswürdig behandelt.
#
# Ablauf (Schritt in status.json):
#   prepare   Versionsnummer streng prüfen (X.Y.Z), nur Aufstieg gegenüber /opt/tuxmail/current
#   download  Archiv und checksums.txt von github.com/Midas1989/tuxmail laden (nur dieses Repository, nur https)
#   verify    SHA-256 aus checksums.txt (und, falls konfiguriert, GPG-Signatur) prüfen, bevor etwas entpackt wird
#   extract   Archiv prüfen und entpacken, Binary einmal als Dienstbenutzer mit "version" starten
#   backup    Dienst anhalten, tuxmail-backup --full pre-upgrade (ohne Backup-Schlüssel nur Warnung, wie Ansible)
#   switch    versions/<v> bereitstellen, Symlink current umstellen
#   restart   Dienst starten, GET /healthz?deep=1 muss die neue Version melden
#   cleanup   alte Versionen entfernen
# Scheitert der Start, geht es zurück: current zeigt wieder auf die alte Version, der Dienst läuft damit weiter
# (Zustand rolled_back). Heruntergeladene Skripte werden nie ausgeführt.
#
# Ergebnis für die Oberfläche: /var/lib/tuxmail/update/status.json (state: running | ok | failed | rolled_back).
set -euo pipefail
umask 022

REPO=Midas1989/tuxmail
DOWNLOAD_BASE="https://github.com/${REPO}/releases/download"
INSTALL_DIR=/opt/tuxmail
DATA_DIR=/var/lib/tuxmail
SERVICE=tuxmail.service
SERVICE_USER=tuxmail
BACKUP_BIN=/usr/local/sbin/tuxmail-backup
BACKUP_BEFORE_UPGRADE=1
BACKUP_KEEP=5
KEEP_VERSIONS=3
# Adresse des Dienstes für die Gesundheitsprüfung; HEALTH_SOCKET gesetzt = über diesen Unix-Socket.
HEALTH_URL='http://127.0.0.1:8080/healthz?deep=1'
HEALTH_SOCKET=''
HEALTH_RETRIES=30
HEALTH_DELAY=2
# Fingerabdruck des Release-Schlüssels (40 Hex-Zeichen). Gesetzt: checksums.txt muss signiert sein.
GPG_FINGERPRINT=''

UPDATE_DIR="$DATA_DIR/update"
REQUEST_FILE="$UPDATE_DIR/request.json"
STATUS_FILE="$UPDATE_DIR/status.json"
VERSIONS_DIR="$INSTALL_DIR/versions"
CURRENT_LINK="$INSTALL_DIR/current"
VERSION_RE='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'

version=''
from=''
started=''
work=''
stage=''
prev_target=''
stopped=0
switched=0

as_service() {
    if [ "$(id -u)" = 0 ]; then
        runuser -u "$SERVICE_USER" -- "$@"
    else
        "$@"
    fi
}

# Der Dienstbenutzer besitzt das Verzeichnis und schreibt die Datei selbst: Als root in ein fremdes
# Verzeichnis zu schreiben, ließe sich über Symlinks umlenken.
write_status() {
    local state=$1 step=$2 message=$3
    # shellcheck disable=SC2016 # die Ausdrücke gehören der Shell, die den Text ausführt
    local writer='t=$(mktemp "$1.XXXXXX") && cat >"$t" && chmod 0640 "$t" && mv -f "$t" "$1"'
    [ -d "$UPDATE_DIR" ] || return 0
    # JSON-Sonderzeichen und Steuerzeichen raus; die Texte stammen aus diesem Skript.
    message=$(printf '%s' "$message" | tr -d '"\\\000-\037')
    printf '{"state":"%s","version":"%s","from":"%s","step":"%s","message":"%s","startedAt":"%s","updatedAt":"%s"}\n' \
        "$state" "$version" "$from" "$step" "$message" "$started" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" |
        as_service sh -c "$writer" sh "$STATUS_FILE" || echo "WARNUNG: Status konnte nicht geschrieben werden" >&2
}

progress() {
    echo "tuxmail-update: $1 – $2"
    write_status running "$1" "$2"
}

cleanup() {
    [ -z "$work" ] || rm -rf -- "$work"
    [ -z "$stage" ] || rm -rf -- "$stage"
}
trap cleanup EXIT
trap 'exit 1' INT TERM HUP

switch_link() {
    ln -s -- "$1" "$INSTALL_DIR/.current.new"
    mv -T -- "$INSTALL_DIR/.current.new" "$CURRENT_LINK"
}

wait_healthy() {
    local want=$1 i body curl_args=(--silent --show-error --fail --max-time 5)
    if [ -n "$HEALTH_SOCKET" ]; then
        curl_args+=(--unix-socket "$HEALTH_SOCKET")
    fi
    case "$HEALTH_URL" in https:*) curl_args+=(--insecure) ;; esac
    for ((i = 0; i < HEALTH_RETRIES; i++)); do
        if body=$(curl "${curl_args[@]}" "$HEALTH_URL" 2>/dev/null) &&
            printf '%s' "$body" | grep -Eq "\"version\"[[:space:]]*:[[:space:]]*\"${want//./\\.}\""; then
            return 0
        fi
        sleep "$HEALTH_DELAY"
    done
    return 1
}

# Beendet das Skript mit Fehlerstatus. Ein angehaltener Dienst wird wieder gestartet; war schon umgestellt,
# geht es zurück auf die alte Version.
die() {
    local step=$1 message=$2 state=failed
    trap - EXIT
    echo "tuxmail-update: FEHLER ($step): $message" >&2
    if [ "$switched" -eq 1 ] && [ -n "$prev_target" ]; then
        systemctl stop "$SERVICE" || true
        switch_link "$prev_target"
        switched=0
        systemctl start "$SERVICE" || true
        if wait_healthy "$from"; then
            state=rolled_back
            message="$message Die Version $from läuft wieder."
        else
            message="$message Der Rückweg auf $from ist nicht gesund, bitte den Dienst von Hand prüfen."
        fi
    elif [ "$stopped" -eq 1 ]; then
        systemctl start "$SERVICE" || echo "WARNUNG: $SERVICE konnte nicht gestartet werden" >&2
    fi
    cleanup
    write_status "$state" "$step" "$message"
    exit 1
}

[ -f "$REQUEST_FILE" ] && [ ! -L "$REQUEST_FILE" ] || exit 0
started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
# Inhalt nur mit dem festen Muster auswerten und nie ausgeben; danach gleich löschen, damit der Lauf einmalig ist.
raw=$(head -c 256 -- "$REQUEST_FILE" 2>/dev/null | tr -d ' \t\r\n' || true)
rm -f -- "$REQUEST_FILE"

exec 9>"$INSTALL_DIR/.update.lock"
if ! flock -n 9; then
    echo "tuxmail-update: Es läuft bereits ein Update." >&2
    exit 0
fi

if [[ "$raw" =~ ^\{\"version\":\"([0-9.]+)\"\}$ ]]; then
    version=${BASH_REMATCH[1]}
fi
if [[ ! "$version" =~ $VERSION_RE ]]; then
    version=''
    die prepare "Die Anforderung enthält keine gültige Versionsnummer."
fi
if [ ! -L "$CURRENT_LINK" ]; then
    die prepare "$CURRENT_LINK ist kein Symlink; diese Installation wird nicht automatisch aktualisiert."
fi
prev_target=$(readlink "$CURRENT_LINK")
from=$(basename -- "$(readlink -f "$CURRENT_LINK")")
if [[ ! "$from" =~ $VERSION_RE ]]; then
    die prepare "Die laufende Version ($from) ist keine Release-Version; kein automatisches Update."
fi
if [ "$from" = "$version" ] || [ "$(printf '%s\n%s\n' "$from" "$version" | sort -V | tail -n 1)" != "$version" ]; then
    die prepare "Version $version ist nicht neuer als $from; ein Zurück oder Gleichstand wird nicht ausgeführt."
fi
progress prepare "Update von $from auf $version beginnt."

case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) die prepare "Nicht unterstützte Architektur: $(uname -m)." ;;
esac
asset="tuxmail_${version}_linux_${arch}.tar.gz"
release_url="$DOWNLOAD_BASE/v${version}"

mkdir -p -- "$VERSIONS_DIR"
work=$(mktemp -d "$INSTALL_DIR/.update.XXXXXX")
chmod 0700 "$work"

fetch() { # URL ZIEL
    curl --silent --show-error --fail --location --proto '=https' --proto-redir '=https' --tlsv1.2 \
        --connect-timeout 20 --max-time 900 --retry 2 --max-filesize 536870912 --output "$2" -- "$1"
}

progress download "Lade $asset von GitHub."
fetch "$release_url/$asset" "$work/$asset" || die download "Das Archiv $asset konnte nicht geladen werden."
fetch "$release_url/checksums.txt" "$work/checksums.txt" || die download "checksums.txt konnte nicht geladen werden."

progress verify "Prüfe Prüfsumme von $asset."
if [ -n "$GPG_FINGERPRINT" ]; then
    command -v gpg >/dev/null 2>&1 || die verify "gpg ist nicht installiert, die Signatur kann nicht geprüft werden."
    fetch "$release_url/checksums.txt.asc" "$work/checksums.txt.asc" || die verify "Das Release ist nicht signiert (checksums.txt.asc fehlt)."
    fetch "$release_url/tuxmail-release-key.asc" "$work/release-key.asc" || die verify "Der Release-Schlüssel konnte nicht geladen werden."
    mkdir -m 0700 "$work/gnupg"
    gpg --batch --no-default-keyring --homedir "$work/gnupg" --import "$work/release-key.asc" >/dev/null 2>&1 ||
        die verify "Der Release-Schlüssel kann nicht gelesen werden."
    sig_status=$(gpg --batch --no-default-keyring --homedir "$work/gnupg" --status-fd 1 \
        --verify "$work/checksums.txt.asc" "$work/checksums.txt" 2>/dev/null) ||
        die verify "Die Signatur von checksums.txt ist ungültig."
    good=$(printf '%s\n' "$sig_status" | grep -c '^\[GNUPG:\] GOODSIG ' || true)
    bad=$(printf '%s\n' "$sig_status" | grep -Ec '^\[GNUPG:\] (BADSIG|ERRSIG|EXPSIG|EXPKEYSIG|REVKEYSIG) ' || true)
    signer=$(printf '%s\n' "$sig_status" | awk '$1 == "[GNUPG:]" && $2 == "VALIDSIG" { print toupper($12) }')
    wanted=$(printf '%s' "$GPG_FINGERPRINT" | tr -d ' ' | tr '[:lower:]' '[:upper:]')
    if [ "$good" -ne 1 ] || [ "$bad" -ne 0 ] || [ "$signer" != "$wanted" ]; then
        die verify "Die Signatur von checksums.txt stammt nicht vom konfigurierten Schlüssel."
    fi
fi
expected=$(awk -v name="$asset" '
    length($1) == 64 && $1 ~ /^[0-9a-fA-F]+$/ && ($2 == name || $2 == "*" name) { print tolower($1) }
' "$work/checksums.txt")
if [ -z "$expected" ] || [ "$(printf '%s\n' "$expected" | wc -l)" -ne 1 ]; then
    die verify "$asset steht nicht (eindeutig) in checksums.txt."
fi
actual=$(sha256sum -- "$work/$asset" | cut -d' ' -f1)
if [ "$actual" != "$expected" ]; then
    die verify "Die Prüfsumme von $asset stimmt nicht mit checksums.txt überein; es wurde nichts installiert."
fi

progress extract "Entpacke $asset."
# Nur normale Dateien, Verzeichnisse und Symlinks innerhalb des Archivs; keine absoluten Pfade und kein "..".
# -P: Namen so auflisten, wie sie im Archiv stehen (manche tar-Versionen kürzen sonst den führenden "/").
if tar -tzPf "$work/$asset" | grep -Eq '^/|(^|/)\.\.(/|$)' ||
    LC_ALL=C tar -tzf "$work/$asset" 2>&1 >/dev/null | grep -q 'Removing leading'; then
    die extract "Das Archiv enthält unzulässige Pfade."
fi
if tar -tvzPf "$work/$asset" | awk '
    { t = substr($1, 1, 1) }
    t != "-" && t != "d" && t != "l" { bad = 1 }
    t == "l" && ($NF ~ /^\// || $NF ~ /(^|\/)\.\.(\/|$)/) { bad = 1 }
    END { exit bad ? 0 : 1 }'; then
    die extract "Das Archiv enthält unzulässige Dateitypen oder Verweise."
fi
stage=$(mktemp -d "$VERSIONS_DIR/.stage.XXXXXX")
tar -xzf "$work/$asset" -C "$stage" --no-same-owner --no-same-permissions || die extract "Das Archiv kann nicht entpackt werden."
chmod 0755 "$stage"
[ -f "$stage/tuxmail" ] && [ ! -L "$stage/tuxmail" ] || die extract "Das Archiv enthält kein Programm tuxmail."
chmod 0755 "$stage/tuxmail"
if [ "$(as_service "$stage/tuxmail" version 2>/dev/null | tr -d '\r')" != "TuxMail $version" ]; then
    die extract "Das Programm meldet nicht die Version $version oder läuft auf diesem System nicht."
fi

# Ab hier steht der Dienst; scheitert etwas, startet die() ihn wieder.
progress backup "Halte den Dienst an und sichere die Daten."
if systemctl is-active --quiet "$SERVICE"; then
    systemctl stop "$SERVICE"
    stopped=1
fi
if [ "$BACKUP_BEFORE_UPGRADE" = 1 ]; then
    rc=0
    "$BACKUP_BIN" --full pre-upgrade "$BACKUP_KEEP" "${from}-to-${version}" >/dev/null || rc=$?
    case "$rc" in
        0) ;;
        # Ohne Backup-Schlüssel läuft das Update wie bei Ansible weiter, die Oberfläche zeigt es an.
        3) echo "WARNUNG: Vor dem Update wurde nicht gesichert (kein Backup-Schlüssel)." >&2 ;;
        *) die backup "Die Sicherung vor dem Update ist fehlgeschlagen (Exit $rc); es wurde nichts verändert." ;;
    esac
fi

progress switch "Stelle $version bereit."
if [ -e "$VERSIONS_DIR/$version" ]; then
    # Rest eines früheren Versuchs; die aktive Version ist es nie (die ist älter).
    rm -rf -- "${VERSIONS_DIR:?}/$version"
fi
mv -T -- "$stage" "$VERSIONS_DIR/$version"
stage=''
switch_link "$VERSIONS_DIR/$version"
switched=1

progress restart "Starte den Dienst mit Version $version."
systemctl start "$SERVICE" || die restart "Der Dienst startet mit Version $version nicht."
stopped=0
wait_healthy "$version" || die restart "Der Dienst meldet nach dem Start nicht die Version $version."

progress cleanup "Entferne alte Versionen."
keep_old=$((KEEP_VERSIONS - 1))
[ "$keep_old" -ge 1 ] || keep_old=1
n=0
while IFS= read -r dir; do
    [ "$dir" != "$VERSIONS_DIR/$version" ] || continue
    n=$((n + 1))
    if [ "$n" -gt "$keep_old" ]; then
        rm -rf -- "$dir"
    fi
done < <(find "$VERSIONS_DIR" -mindepth 1 -maxdepth 1 -type d ! -name '.*' -printf '%T@ %p\n' | sort -rn | cut -d' ' -f2-)

echo "tuxmail-update: $from -> $version"
write_status ok "done" "TuxMail wurde von $from auf $version aktualisiert."
