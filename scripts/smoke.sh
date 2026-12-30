#!/usr/bin/env bash
# Starts the real program, downloads a file with it and compares the result.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
ext=""; [ "${RUNNER_OS:-}" = Windows ] && { ext=.exe; work=$(cygpath -m "$work"); }
export DND_HOME="$work/home"
go build -o "$work/dnd$ext" .
dnd="$work/dnd$ext"
mkdir "$work/site" "$work/out"
head -c 30000000 /dev/urandom > "$work/site/file.bin"
sum=$( (sha256sum "$work/site/file.bin" 2>/dev/null || shasum -a 256 "$work/site/file.bin") | cut -d' ' -f1 | tr -d '\\')
go run ./scripts/files "$work/site" & server=$!
trap '"$dnd" quit || true; kill $server 2>/dev/null || true' EXIT
for _ in $(seq 60); do curl -sf -o /dev/null http://127.0.0.1:8098/ && break; sleep 1; done
"$dnd" serve > "$work/log" 2>&1 &
for _ in $(seq 50); do "$dnd" list >/dev/null 2>&1 && break; sleep .2; done
if "$dnd" add http://127.0.0.1:8098/file.bin; then echo "it must be locked at first"; exit 1; fi
echo | "$dnd" unlock
"$dnd" add -wait -dir "$work/out" -checksum "$sum" http://127.0.0.1:8098/file.bin
cmp "$work/out/file.bin" "$work/site/file.bin"
"$dnd" list
[ -f "$("$dnd" extension)/manifest.json" ]
echo "Smoke test passed"
