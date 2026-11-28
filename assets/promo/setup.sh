#!/usr/bin/env bash
# Prepares the fleet the clips record in.
#
# The clips run in /tmp/demo, not in the repo: a build prints its flake path, and
# a short path keeps that line readable. The files come from assets/promo/demo.
#
# Usage: assets/promo/setup.sh [--pull]   (--pull rebuilds the closure)
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
target=/tmp/demo

rm -rf "$target"
mkdir -p "$target"
cp "$root"/assets/promo/demo/{flake.nix,flake.lock,panix.yml} "$target/"
mkdir -p "$target/bin"
cp "$root"/assets/promo/demo/bin/sudo "$target/bin/sudo"
chmod +x "$target/bin/sudo"

cd "$target"
git init -q .
git add -A
git -c commit.gpgsign=false -c user.email=demo@example.com -c user.name=demo commit -qm fleet

rm -f "$target/.retried"

export HOME="$target" XDG_CACHE_HOME="$target/.cache"

# The first deploy pays for the build; warm it unless told to keep it cold. It
# deliberately fails one activation, so the marker it leaves is cleared again:
# cut.sh expects each recording to start from that failure.
if [[ "${1:-}" != "--cold" ]]; then
  panix deploy -c panix.yml --output-mode=console >/dev/null 2>&1 || true
  rm -f "$target/.retried"
fi
