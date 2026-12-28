#!/bin/bash -p
# SPDX-License-Identifier: 0BSD
# Tests, builds and installs the server, and prints its two checksums. See --help.

INSTALL_BIN="${INSTALL_BIN:-$HOME/.local/opt/garmin-personal-mcp-port/bin/garmin-personal-mcp-port}"
SIGN_IDENTITY="${SIGN_IDENTITY:-}"

help() {
  cat <<'HELP'
Usage: build.sh [--offline]

Tests the source, builds one static binary for this computer (macOS or Linux), installs it and prints
its SHA-256 and SHA3-256. If anything fails, the installed binary stays as it is.
With --offline it uses no network. It then trusts vendor/ as it is, and a signature gets no timestamp.

Environment, both optional:
  INSTALL_BIN     where the binary goes
                  (default ~/.local/opt/garmin-personal-mcp-port/bin/garmin-personal-mcp-port)
  SIGN_IDENTITY   macOS: your certificate, such as "Developer ID Application: Your Name (TEAMID)"

Exit status: 0 if it is installed, anything else if not.
HELP
}

retry() { # COMMAND...: one that needs the network
  local wait
  for wait in 3 6 12 24; do
    "$@" && return
    echo "That failed. Trying again in $wait seconds." >&2
    sleep "$wait"
  done
  "$@"
}

# Gets the modules anew, with hashes from Go's public checksum database, and compares.
check_vendor() {
  local name
  mkdir "$work/src"
  cp -R ./*.go go.mod tools "$work/src"
  (cd "$work/src" && retry go mod tidy && retry go mod vendor)
  for name in go.mod go.sum vendor; do
    diff -r "$name" "$work/src/$name" || { echo "$name is not what Go's checksum database says." >&2; return 1; }
  done
}

main() {
  local offline='' timestamp=--timestamp sha256 sha3_256
  case "$#,${1-}" in
    0,) ;;
    1,--offline) offline=1 timestamp=--timestamp=none ;;
    1,-h|1,--help) help; exit 0 ;;
    *) help >&2; exit 2 ;;
  esac

  set -euo pipefail   # the first failure ends it
  umask 077
  mkdir -p "$(dirname "$INSTALL_BIN")"
  work="$(mktemp -d "$(dirname "$INSTALL_BIN")/.build.XXXXXX")"   # beside the target, so that mv replaces it in one go
  trap '[ $? = 0 ] || echo "FAILED. Nothing was installed." >&2; rm -rf "$work"' EXIT
  cd "$(dirname "$0")"

  # settings from elsewhere must not change what is built or how it is checked
  unset GOOS GOARCH GOEXPERIMENT GODEBUG
  export GOENV=off GOWORK=off GOFLAGS='' GOTOOLCHAIN=local CGO_ENABLED=0
  export GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org GONOSUMDB='' GOPRIVATE='' GOINSECURE=''

  go version
  go run ./tools/sums -check || echo "NOTE: the source is not what the lists say. That is right only if you changed it."
  if [ -z "$offline" ]; then check_vendor; fi
  go vet ./...
  go test -short ./...
  go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$work/server" .
  if [ -n "$SIGN_IDENTITY" ]; then
    retry codesign --force "$timestamp" --options runtime --identifier garmin-personal-mcp-port --sign "$SIGN_IDENTITY" "$work/server"
    codesign --verify --strict "$work/server"
  fi
  if [ -z "$offline" ] && command -v govulncheck >/dev/null; then
    govulncheck -mode=binary "$work/server" || echo "NOTE: govulncheck found something or got no answer: see above."
  fi
  read -r sha256 sha3_256 _ < <(go run ./tools/sums "$work/server")
  mv -f "$work/server" "$INSTALL_BIN"

  echo "Installed $INSTALL_BIN ($("$INSTALL_BIN" --version))"
  echo "The launcher starts it once these two lines are at its top:"
  echo "PINNED_SHA256=\"$sha256\""
  echo "PINNED_SHA3_256=\"$sha3_256\""
}
main "$@"; exit
