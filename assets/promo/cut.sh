#!/usr/bin/env bash
# Cuts the promo from a recorded terminal session.
#
# VHS rasterizes glyphs with its own renderer: at 21 px a stem is one pixel wide
# with a blank either side, so words read as broken tracking, and shrinking a
# larger capture thins them again. This path records the pty instead (rec.py),
# draws it with agg, which shapes the real font, and composites the frame itself
# (beat.py), which also carries the pointer and the key chips.
#
# Usage: assets/promo/cut.sh [--reuse] [beat...]
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

out=assets/promo/out
cast=$out/cast
gif=$out/gif
work=assets/promo/.cache
mkdir -p "$out/beats" "$cast" "$gif" "$out/overlay" "$work"

# One nixpkgs for every tool, and it is the flake's own input: the font, agg and
# the Python are the versions this repository is pinned to, not whatever the
# caller's NIX_PATH resolves to.
nixpkgs="with import (builtins.getFlake \"$root\").inputs.nixpkgs { };"

font_dir="$(nix build --impure --expr "$nixpkgs nerd-fonts.jetbrains-mono" \
  --no-link --print-out-paths)/share/fonts/truetype/NerdFonts/JetBrainsMono"
font="$font_dir/JetBrainsMonoNerdFontMono-Regular.ttf"

ffmpeg_cmd=(ffmpeg)
command -v ffmpeg >/dev/null || ffmpeg_cmd=(nix shell --impure --expr "$nixpkgs [ ffmpeg ]" --command ffmpeg)
ffprobe_cmd=(ffprobe)
command -v ffprobe >/dev/null || ffprobe_cmd=(nix shell --impure --expr "$nixpkgs [ ffmpeg ]" --command ffprobe)
python=(python3)
command -v python3 >/dev/null || python=(nix shell nixpkgs#python3 --command python3)
py_pillow=(nix shell --impure --expr "$nixpkgs [ (python3.withPackages (p: [ p.pillow ])) ffmpeg ]" --command python3)
agg=(nix shell --impure --expr "$nixpkgs [ asciinema-agg ]" --command agg)

# The video shows this repository, so it records the binary built from it, not
# whatever panix happens to be installed. The build is cached after the first run.
panix_bin="$(nix build "$root" --no-link --print-out-paths)/bin/panix"
demon=/tmp/demo
[[ -f $demon/panix.yml ]] || {
  echo "no demo fleet in $demon: run 'task promo:setup' first" >&2
  exit 1
}

# grid NAME: "COLS ROWS" for the recording.
#
# A 120x86 window at agg's 30 px is 2196x3120, which is the plate's shape nearly
# exactly, so the TUI beats scale to 0.437 into 960 px. The config beats print
# 60-column YAML, so they record on a window shaped like the text: the plate then
# shows the block at close to 1:1 instead of a small island in a wide screen.
grid() {
  case $1 in
  01-config-types) echo "64 45" ;;
  02-config-fleet) echo "64 45" ;;
  *) echo "120 86" ;;
  esac
}

# steps NAME: the timeline, in the format assets/promo/rec.py reads.
steps() {
  case $1 in
  01-config-types)
    cat <<'EOF'
0.00 type bat -p -r 1:13 panix.yml
0.55 key enter
EOF
    ;;
  02-config-fleet)
    cat <<'EOF'
0.00 type bat -p -r 14:57 panix.yml
0.55 key enter
EOF
    ;;
  03-deploy)
    # Twenty machines spend most of the beat in build. The clicks pick a worker
    # row, then the machine that fails its activation; c and h swap the log
    # between commands and every phase's output.
    cat <<'EOF'
0.00 type panix deploy -c panix.yml
0.55 key enter
2.80 click 40 10
6.20 wheel-down 40 12
9.00 key c
12.20 key h
16.20 click 40 17
EOF
    ;;
  04-retry)
    # The data tag keeps this beat on the machines that matter: cache-01 fails,
    # r recovers it, and nothing else is on screen to distract from that.
    cat <<'EOF'
0.00 type panix deploy -c panix.yml --tags data
0.55 key enter
7.20 click 40 4
9.40 key r
11.00 key c
EOF
    ;;
  05-themes)
    # The picker lists the 34 built-ins alphabetically and sits on panix. Sixteen
    # quick ups walk the list with the live preview running, which is the feature:
    # the whole TUI re-themes on every step.
    cat <<'EOF'
0.00 type panix deploy -c panix.yml --tags workers
0.55 key enter
2.20 key ctrl+t
3.20 key up
3.30 key up
3.40 key up
3.50 key up
3.60 key up
3.70 key up
3.80 key up
3.90 key up
4.00 key up
4.10 key up
4.20 key up
4.30 key up
4.40 key up
4.50 key up
4.60 key up
4.70 key up
5.50 key enter
EOF
    ;;
  06-tags)
    cat <<'EOF'
0.00 type panix deploy -c panix.yml --tags workers
0.55 key enter
2.40 click 40 6
3.60 key h
EOF
    ;;
  07-inspect)
    cat <<'EOF'
0.00 type panix deploy -c panix.yml
0.55 key enter
3.00 click 40 9
4.20 key h
5.80 wheel-down 60 24
EOF
    ;;
  esac
}

# Every beat of the cut, in order. The recording loop, the card loop and the
# concat all read this, so a beat cannot be rendered and then dropped.
beats=(00-title 01-config-types 02-config-fleet 03-deploy 04-retry 05-themes
       06-tags 07-inspect 08-outro)

# meta NAME: "NUMBER|TITLE|SUBTITLE|DURATION|RECORD_SECONDS|CLICK_JSON"
#
# A click is {"at": TIME, "x": PLATE_X}: the pointer shows for a fixed moment
# after it and fades out, so there is no hold to specify.
meta() {
  case $1 in
  01-config-types) echo "01|The fleet is one file|Output types on top, the fleet that uses them below.|2.8|4||" ;;
  02-config-fleet) echo "02|Twenty machines|Nine services and two home configurations, one file for all.|3.4|4||" ;;
  03-deploy) echo "03|One command|Real builds, real scripts, twenty machines at once.|17.0|20|[{\"at\":2.80,\"x\":0.34},{\"at\":16.20,\"x\":0.52}]" ;;
  04-retry) echo "04|Failure is a keypress away|r retries the failed phase mid-flight. Nothing restarts.|11.8|16||" ;;
  05-themes) echo "05|Make it yours|Thirty-four built-ins, previewed live as you walk the list.|6.6|9||" ;;
  06-tags) echo "06|Target a slice|Tags pick machines out of the same fleet.|4.2|8|[{\"at\":2.40,\"x\":0.34}]" ;;
  07-inspect) echo "07|Every machine, inspected|h swaps build logs for the checks each machine passed.|6.6|10|[{\"at\":3.00,\"x\":0.34}]" ;;
  esac
}

# keys NAME: key chips, "AT|LABEL". One per key the beat actually presses; the
# chips sit in the chrome band, so they need no window coordinates.
keys() {
  case $1 in
  03-deploy) echo "6.2|scroll
9.0|c
12.2|h" ;;
  04-retry) echo "9.4|r
11.0|c" ;;
  05-themes) echo "2.2|ctrl+t
3.2|up x16
5.5|enter" ;;
  06-tags) echo "3.6|h" ;;
  07-inspect) echo "4.2|h
5.8|scroll" ;;
  esac
}

reuse=0
if [[ ${1:-} == --reuse ]]; then
  reuse=1
  shift
fi
requested=("$@")
want() {
  [[ ${#requested[@]} -eq 0 ]] && return 0
  [[ " ${requested[*]} " == *" $1 "* ]]
}

for name in "${beats[@]}"; do
  [[ $name == 00-title || $name == 08-outro ]] && continue
  want "$name" || continue
  IFS='|' read -r number title subtitle duration record_for clicks <<<"$(meta "$name")"
  read -r cols rows <<<"$(grid "$name")"

  if [[ $reuse -eq 1 && -f "$cast/$name.cast" ]]; then
    echo "==> reuse $name"
  else
    echo "==> record $name"
    steps "$name" > "$cast/$name.txt"
    # The demo fails one activation until .retried exists, and the deploy beat
    # would have set it. Reset it per beat so each one starts from the failure.
    case $name in
    01-config-types | 02-config-fleet) ;;
    *) rm -f "$demon/.retried" ;;
    esac
    HOME=$demon XDG_CACHE_HOME=$demon/.cache \
      PATH="$(dirname "$panix_bin"):$PATH" \
      "${python[@]}" assets/promo/rec.py "$cast/$name.cast" \
        --script "$cast/$name.txt" --cwd "$demon" \
        --cols "$cols" --rows "$rows" --timeout "$record_for"
    # The recorder exits 0 even when the shell never started the command, so a
    # cast with no TUI in it has to fail here and not render into the cut.
    [[ -s $cast/$name.cast ]] || {
      echo "$name: empty recording" >&2
      exit 1
    }
  fi

  echo "==> draw $name"
  "${agg[@]}" -q \
    --font-family "JetBrainsMono Nerd Font Mono" --font-dir "$font_dir" \
    --font-size 30 --line-height 1.2 --theme dracula --no-loop --fps-cap 25 \
    "$cast/$name.cast" "$gif/$name.gif"

  echo "==> overlay $name"
  {
    printf '{"rows": %d, "clicks": %s, "keys": [' "$rows" "${clicks:-[]}"
    first=1
    while IFS='|' read -r at label; do
      [[ -z ${at:-} ]] && continue
      ((first)) || printf ','
      first=0
      printf '{"at": %s, "label": "%s"}' "$at" "$label"
    done <<<"$(keys "$name")"
    printf ']}'
  } > "$out/overlay/$name.json"
  "${py_pillow[@]}" assets/promo/overlay.py "$gif/$name.gif" \
    "$out/overlay/$name.json" "$out/overlay/$name.resolved.json"

  echo "==> compose $name"
  "${py_pillow[@]}" assets/promo/beat.py "$gif/$name.gif" \
    "$out/overlay/$name.resolved.json" "$out/beats/$name.mp4" \
    --number "$number" --title "$title" --subtitle "$subtitle" \
    --duration "$duration" --font "$font"
done

# Cards stay on compose.sh: they are drawn type, not a terminal.
for name in 00-title 08-outro; do
  want "$name" || continue
  case $name in
    00-title) FONT_FILE=$font bash assets/promo/compose.sh card "$name" title 4.2 ;;
    08-outro) FONT_FILE=$font bash assets/promo/compose.sh card "$name" outro 5.0 ;;
  esac
done

# Always every beat: a partial run re-renders some beats but the deliverable is
# still the whole cut, and concatenating only the requested names would overwrite
# it with a fragment. A missing beat is an error, not something to skip.
: > "$work/beats.txt"
for name in "${beats[@]}"; do
  [[ -f "$out/beats/$name.mp4" ]] || {
    echo "$name: no clip in $out/beats" >&2
    exit 1
  }
  printf "file '%s'\n" "$root/$out/beats/$name.mp4" >> "$work/beats.txt"
done
"${ffmpeg_cmd[@]}" -y -loglevel error -f concat -safe 0 \
  -i "$work/beats.txt" -c copy "$out/panix-promo.mp4"
# The duration and frame count of the cut are its acceptance criterion, so they
# are checked and not just printed. A single ffprobe call cannot be parsed
# reliably: it emits the stream entry and the format entry in its own order.
got_frames=$("${ffprobe_cmd[@]}" -v error -select_streams v:0 -count_frames \
  -show_entries stream=nb_read_frames -of csv=p=0 "$out/panix-promo.mp4")
got_duration=$("${ffprobe_cmd[@]}" -v error -show_entries format=duration \
  -of csv=p=0 "$out/panix-promo.mp4")
expected=$(awk -v f="$got_frames" 'BEGIN { printf "%.2f", f / 25 }')
echo "total ${got_duration}s, ${got_frames} frames"
awk -v a="$got_duration" -v b="$expected" \
  'BEGIN { exit (a - b > 0.05 || b - a > 0.05) }' || {
  echo "the cut is ${got_duration}s but ${got_frames} frames at 25 fps is ${expected}s" >&2
  exit 1
}
