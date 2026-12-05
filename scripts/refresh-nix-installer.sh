#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

lock=tests/e2e/testflakes/nix-installer.lock.json
scratch="$(mktemp -d "${lock}.XXXXXX")"
trap 'rm -f -- "$scratch/release.json" "$scratch/lock.json"; rmdir -- "$scratch"' EXIT

# Resolve latest only during dependency updates. Builds use the tagged release.
curl --disable --fail --silent --show-error --proto '=https' --max-time 25 \
  --header 'Accept: application/vnd.github+json' \
  --output "$scratch/release.json" \
  https://api.github.com/repos/DeterminateSystems/nix-installer/releases/latest

nix --extra-experimental-features nix-command eval --offline --read-only --impure --json \
  -I "installer-release=$PWD/$scratch/release.json" --expr '
    let
      release = builtins.fromJSON (builtins.readFile <installer-release>);
      version = release.tag_name;
      hashFor = system:
        let
          name = "nix-installer-${system}";
          url = "https://github.com/DeterminateSystems/nix-installer/releases/download/${version}/${name}";
          assets = builtins.filter (asset:
            asset.name == name && asset.state == "uploaded" && asset.browser_download_url == url
          ) release.assets;
          digest = if builtins.length assets == 1 then (builtins.head assets).digest or null else null;
          match = if builtins.isString digest then builtins.match "sha256:([0-9a-f]{64})" digest else null;
        in
          if match == null then throw "Missing a published SHA-256 for ${name} in ${version}"
          else builtins.head match;
    in
      if release.draft != false || release.prerelease != false || builtins.match "v[0-9]+[.][0-9]+[.][0-9]+" version == null
      then throw "Expected a stable nix-installer release"
      else {
        inherit version;
        hashes = {
          aarch64-linux = hashFor "aarch64-linux";
          x86_64-linux = hashFor "x86_64-linux";
        };
      }
  ' > "$scratch/lock.json"

if ! cmp -s -- "$scratch/lock.json" "$lock"; then
  mv -fT -- "$scratch/lock.json" "$lock"
fi
