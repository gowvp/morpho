#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
temp="$(mktemp -d "${TMPDIR:-/tmp}/morpho-web-e2e.XXXXXX")"
pid=''
cleanup() { if [[ -n "$pid" ]]; then kill -INT "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi; rm -rf -- "$temp"; }
trap cleanup EXIT
cd "$root"
GOEXPERIMENT= GOTOOLCHAIN="${GOTOOLCHAIN:-go1.27.3}" go build -tags e2e -o "$temp/e2e" ./cmd/studio-e2e
"$temp/e2e" -data-dir "$temp/data" -web "$root/web/dist" -addr 127.0.0.1:0 >"$temp/server.log" 2>&1 &
pid=$!
addr=''
for ((i=0; i<100; i++)); do
 addr="$(sed -n 's/^LISTEN=//p' "$temp/server.log" | tail -1)"
 [[ -n "$addr" ]] && break
 kill -0 "$pid" 2>/dev/null || { cat "$temp/server.log"; exit 1; }
 sleep .1
done
[[ "$addr" == 127.0.0.1:* ]] || { cat "$temp/server.log"; exit 1; }
cd "$root/web"
MORPHO_TEST_URL="http://$addr" node tests/browser.mjs
