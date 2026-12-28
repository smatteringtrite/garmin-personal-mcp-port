#!/bin/bash
# SPDX-License-Identifier: 0BSD
# Runs the original (Node.js) and this port side by side, and fails if an answer or a request to
# Garmin differs. Garmin is a small fake server on this computer. docs/development.md says how to get
# the packages that this needs in node_modules.

set -euo pipefail
cd "$(dirname "$0")"
here="$PWD"
work="$(mktemp -d)"
fake=''
trap 'kill $fake 2>/dev/null; rm -rf "$work"' EXIT

(cd ../.. && go build -o "$work/port" .)
cd "$work"
node "$here/mkcat.mjs" exercises.json          # an exercise catalogue
node "$here/genfit.mjs" gen 400 1              # 400 synthetic .FIT files and the requests for them
node "$here/mkreq.mjs"                         # the requests for everything else, in req-api.json

ask() { # node|go URL REQUESTS: the answers go to answers-node.json or answers-go.json
  local server=("$work/port")
  if [ "$1" = node ]; then server=(node "$here/node_modules/original/dist/index.js"); fi
  rm -rf "data-$1"
  mkdir -p "data-$1/fit"
  cp exercises.json "data-$1/"
  cp gen/1*.fit "data-$1/fit/"
  env -i PATH="$PATH" HOME="$work/home-$1" GARMIN_DATA_DIR="$work/data-$1" GARMIN_BASE_URL="$2" \
    GARMIN_PERSONAL_API_KEY=key-123 node "$here/drive.mjs" "answers-$1.json" "$3" -- "${server[@]}"
}

echo "== laps and sets of .FIT files"
for server in node go; do ask "$server" http://127.0.0.1:9 gen/requests.json; done   # nothing listens there
node "$here/compare.mjs" answers-node.json answers-go.json gen/requests.json

# the fake server answers the request for a token in one of these ways
for mode in json camel plain nofield badjson empty 500 space; do
  echo "== all tools and prompts, token answer: $mode"
  for server in node go; do
    rm -f ready
    node "$here/fake.mjs" 0 "log-$server" "$mode" > ready &
    fake=$!
    until grep -qs ready ready; do kill -0 "$fake"; sleep 0.1; done
    ask "$server" "http://127.0.0.1:$(cut -d' ' -f2 ready)" req-api.json
    kill "$fake"
  done
  node "$here/compare.mjs" answers-node.json answers-go.json req-api.json
  diff log-node log-go
done
echo "OK: no difference"
