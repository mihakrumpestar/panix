#!/usr/bin/env bash
set -euo pipefail

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
package="$(cd -- "${1:-result}" && pwd -P)"

scratch="$(mktemp -d)"
trap 'rm -rf -- "$scratch"' EXIT

mkdir "$scratch"/{bin,home,project}
ln -s "$(command -v nix)" "$scratch/bin/nix"
cp -R "$root/cmd/panix/testdata/project/." "$scratch/project/"

nix-store --query --references "$package" | grep -- '-panix-nixpkgs-lib$'

cd -- "$scratch/project"
# With no nix-store in PATH the unpackaged evaluator cannot find its library.
env -i \
  PATH="$scratch/bin" HOME="$scratch/home" NIX_CONFIG='substitute = false' \
  "$package/bin/panix" config eval --config panix.nix --tags=web >"$scratch/resolved.json"
grep -Fq '"local/nixosConfigurations/web/z-builder"' "$scratch/resolved.json"
grep -Fq '"buildOn": "z-builder"' "$scratch/resolved.json"
grep -Fq '"nixosConfigurations": {' "$scratch/resolved.json"
grep -Fq '"z-builder": {' "$scratch/resolved.json"
test ! -e flake.lock
test ! -e unexpected-build
printf 'Packaged config evaluation passed with only nix on PATH.\n'
