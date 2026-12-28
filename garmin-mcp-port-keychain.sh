#!/bin/bash -p
# SPDX-License-Identifier: 0BSD
# Starts garmin-personal-mcp-port on macOS with the API key from the Keychain. See --help.

# Set these three. build.sh prints the two checksums; the README says why there are two. The Team ID
# is the one of your Developer ID, such as AB12CDE34F. Leave it empty if you do not sign.
PINNED_SHA256=""
PINNED_SHA3_256=""
PINNED_TEAM_ID=""

SERVER="$HOME/.local/opt/garmin-personal-mcp-port/bin/garmin-personal-mcp-port"
export PATH=/usr/bin:/bin

help() {
  cat <<'HELP'
Usage: garmin-mcp-port-keychain.sh [--check]

Starts the MCP server garmin-personal-mcp-port on stdin and stdout, with the API key from the macOS
Keychain. The key goes through a pipe, never into an argument, the environment or a file.
With --check it tests everything and starts nothing.

It starts only the binary whose SHA-256 and SHA3-256 are both pinned at the top of this script.

Environment, all optional:
  GARMIN_DATA_DIR           the data folder (default ~/.local/share/garmin-data)
  GARMIN_KEYCHAIN_SERVICE   the Keychain item (default garmin-personal-api-key)
  GARMIN_KEYCHAIN_ACCOUNT   its account (default: your login name)

Exit status: 1 if it refuses, 2 for a wrong argument, otherwise the server's own.
HELP
}

die() { echo "garmin-mcp-port-keychain.sh: $1" >&2; exit 1; }

# macOS has no SHA3 tool that is always there. Newer OpenSSL has it, and so has the Python of Apple's
# command line tools. Without those tools, python3 would only open a window that offers them.
sha3_256() { # FILE
  openssl dgst -sha3-256 -r "$1" 2>/dev/null && return
  xcode-select -p >/dev/null 2>&1 &&
    python3 -I -c 'import hashlib, sys; print(hashlib.sha3_256(open(sys.argv[1], "rb").read()).hexdigest())' "$1"
}

check_server() {
  local others sum
  if [ -z "$PINNED_SHA256" ] || [ -z "$PINNED_SHA3_256" ]; then
    die "Set PINNED_SHA256 and PINNED_SHA3_256 at the top of this script to what build.sh printed."
  fi

  # nobody else may be able to swap the binary between the check and the start
  others="$(find "$SERVER" "${SERVER%/*}" -maxdepth 0 \( ! -user "$(id -u)" -o -perm -020 -o -perm -002 \))" ||
    die "There is no server yet. Run build.sh first."
  [ -z "$others" ] || die "Other users can change this, so nothing was started: $others"

  sum="$(shasum -a 256 "$SERVER")" || die "Cannot compute the SHA-256 of the server."
  [ "${sum%% *}" = "$PINNED_SHA256" ] ||
    die "This is not the pinned server: its SHA-256 is ${sum%% *}. If you rebuilt it, set both pins again."
  sum="$(sha3_256 "$SERVER")" ||
    die "Cannot compute the SHA3-256 of the server. This needs Apple's command line tools: xcode-select --install"
  [ "${sum%% *}" = "$PINNED_SHA3_256" ] ||
    die "This is not the pinned server: its SHA3-256 is ${sum%% *}. If you rebuilt it, set both pins again."

  if [ -n "$PINNED_TEAM_ID" ]; then
    # Apple's own rule for a Developer ID signature, plus the team
    codesign --verify --strict "-R=anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = \"$PINNED_TEAM_ID\"" "$SERVER" ||
      die "The server is not signed with a Developer ID of team $PINNED_TEAM_ID."
  fi
}

main() {
  set -uo pipefail
  local check='' service account key
  case "$#,${1-}" in
    0,) ;;
    1,--check) check=1 ;;
    1,-h|1,--help) help; exit 0 ;;
    *) help >&2; exit 2 ;;
  esac
  [ "$(uname)" = Darwin ] || die "This needs the macOS Keychain. On Linux, start the server itself: see the README."
  check_server

  service="${GARMIN_KEYCHAIN_SERVICE:-garmin-personal-api-key}"
  account="${GARMIN_KEYCHAIN_ACCOUNT:-$(id -un)}"
  # with a limit of 30 seconds, because macOS may ask a question that nobody sees
  key="$(perl -e 'alarm shift; exec @ARGV or die' 30 security find-generic-password -s "$service" -a "$account" -w)" ||
    die "The Keychain did not give the key (item $service, account $account). Allow it if macOS asks, or store the key: see the README."
  [ -n "$key" ] || die "The key in the Keychain is empty."
  [ "${#key}" -ne 128 ] ||
    echo "WARNING: The key has exactly 128 characters, where 'security' cuts off what you paste. Check it in Keychain Access." >&2

  if [ -n "$check" ]; then
    echo "OK: the server is the pinned one, and the key is in the Keychain (${#key} characters)."
    exit 0
  fi
  exec env -i HOME="$HOME" PATH="$PATH" ${TZ:+TZ="$TZ"} GARMIN_API_KEY_FILE=/dev/fd/3 \
    GARMIN_DATA_DIR="${GARMIN_DATA_DIR:-$HOME/.local/share/garmin-data}" "$SERVER" 3< <(printf '%s' "$key")
}
main "$@"; exit
