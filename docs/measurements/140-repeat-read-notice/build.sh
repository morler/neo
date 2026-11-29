#!/usr/bin/env bash
# Build both arms: "after" from this checkout, "before" from HEAD in a detached
# worktree, so the two binaries differ only by the change under test.
set -euo pipefail
ws="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$ws/../.." && pwd)"
tmp="${TMPDIR:-/tmp}/neo-before-140"

( cd "$root" && go build -o "$ws/bin-after" ./cmd/neo )
rm -rf "$tmp"
git -C "$root" worktree add --detach "$tmp" HEAD >/dev/null
( cd "$tmp" && go build -o "$ws/bin-before" ./cmd/neo )
echo "built: $ws/bin-before $ws/bin-after"
