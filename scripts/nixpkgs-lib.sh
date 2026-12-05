#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

# The Go evaluator computes the same path from the embedded flake.lock.
hash="$(nix --extra-experimental-features nix-command eval --store dummy:// \
  --offline --impure --raw --expr '
    let lock = builtins.fromJSON (builtins.readFile ./flake.lock);
    in lock.nodes.${lock.nodes.${lock.root}.inputs.nixpkgs}.locked.narHash
  ')"
lib="$(nix-store --store dummy:// --print-fixed-path --recursive sha256 "$hash" source)/lib"

if [[ ! -r "$lib/default.nix" && ${1:-} == --ensure ]]; then
  nix --extra-experimental-features 'nix-command flakes' \
    flake archive --no-update-lock-file >/dev/null
fi

if [[ ! -r "$lib/default.nix" ]]; then
  printf 'Pinned nixpkgs.lib is not available at %s. Enter devenv shell from the Panix checkout.\n' "$lib" >&2
  exit 1
fi

printf '%s\n' "$lib"
