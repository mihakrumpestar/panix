#!/bin/sh
set -eu

root=$1
shift

# Bootstrap generates the hardware configuration before building disko.
for arg in "$@"; do
    case "$arg" in
        *.config.system.build.diskoScript)
            printf '%s\n' 'Prebuilding local kexec toplevel and disko script' >&2
            nix build \
                --extra-experimental-features 'nix-command flakes' \
                --option eval-cache false \
                --option substitute true \
                --out-link "$root" \
                "${arg%.diskoScript}.toplevel" \
                "$arg" >&2
            break
            ;;
    esac
done

exec nix build "$@"
