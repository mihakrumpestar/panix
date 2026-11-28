#!/usr/bin/env bash
# Composes one card of the promo into assets/promo/out/beats.
#
#   compose.sh card NAME title|outro DURATION
#
# The frame is portrait 1080x2160. There are two cards, both drawn type on the
# background colour: the title wordmark and the outro phase list. Chrome is the
# same on both, a nine segment story bar at the top, and the segment under the
# playhead fills for the length of its card, so a frame carries both position and
# progress without a full-screen chapter slide. The caption and chrome helpers
# below are shared with nothing else.
#
# Motion is a constant velocity pan, never a zoom. zoompan moves its crop window
# in whole source pixels, so at this scale the picture advances 0 or 1 px per
# frame instead of 0.5, and that judder is what reads as shake. The pan below
# crops in rgb24 so its offset is exact, and walks one pixel per frame.
set -euo pipefail

w=1080
h=2160
fps=25
margin=60
rate=25 # px/s of pan: one pixel per frame at 25 fps, the smallest exact step

seg=101 # story bar segment width
gap=6
bar_y=72
bar_h=6

accent=0x6ec7d8
ink=0xe8e8f0
dim=0x9aa1b4
muted=0x3a3f52
track=0x23283a
bg=0x0d0d14

# cut.sh passes the font it already resolved; the fallback is only for running
# this file by hand.
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
nixpkgs="with import (builtins.getFlake \"$root\").inputs.nixpkgs { };"
font=${FONT_FILE:-$(nix build --impure --expr "$nixpkgs nerd-fonts.jetbrains-mono" \
  --no-link --print-out-paths)/share/fonts/truetype/NerdFonts/JetBrainsMono/JetBrainsMonoNerdFontMono-Regular.ttf}

ffmpeg_cmd=(ffmpeg)
command -v ffmpeg >/dev/null ||
  ffmpeg_cmd=(nix shell --impure --expr "$nixpkgs [ ffmpeg ]" --command ffmpeg)

work=assets/promo/.cache
mkdir -p "$work"

# baseline CAP SIZE: drawtext y for a cap-height top. y_align=baseline lands on
# the baseline, and the cap sits 0.73 em above it in this font.
baseline() {
  awk -v c="$1" -v s="$2" 'BEGIN { printf "%d", c + 0.73 * s }'
}

# fade DELAY: alpha ramping to 1 over 0.30 s after DELAY.
fade() {
  echo "min(max((t-$1)/0.30,0),1)"
}

# rise DELAY PIXELS: a y offset settling to zero over 0.30 s after DELAY.
rise() {
  echo "$2-$2*min(max((t-$1)/0.30,0),1)"
}

# text X CAP SIZE COLOR TEXT: one line positioned by its cap top.
text() {
  echo "drawtext=fontfile=${font}:text='$5':fontsize=$3:fontcolor=$4:x=$1:y=$(baseline "$2" "$3"):y_align=baseline"
}

# story BEAT: nine segments as track boxes, with the chapters behind the
# playhead solid. The current segment is filled by the scaled strip, because
# drawbox evaluates its width once at init and cannot grow per frame.
story() {
  local beat=$((10#$1)) i x0 colour
  local boxes=()

  for i in $(seq 0 8); do
    x0=$((margin + i * (seg + gap)))
    colour=$track
    ((i < beat)) && colour=$accent
    boxes+=("drawbox=x=${x0}:y=${bar_y}:w=${seg}:h=${bar_h}:color=${colour}:t=fill")
  done

  local IFS=,
  printf '%s' "${boxes[*]}"
}

# fill BEAT STRIP BASE DURATION: the accent strip that grows across the current
# segment. `scale` with eval=frame re-evaluates its width every frame and overlay
# takes the position, so this is the one animated element that cannot be a
# drawbox: drawbox evaluates its width once at init.
fill() {
  local beat=$((10#$1)) x0

  x0=$((margin + beat * (seg + gap)))
  # max(1,...): a zero width makes scale fall back to the input width, which
  # would flash the whole segment for one frame.
  echo "[$2]scale=w='max(1,${seg}*min(t/$4,1))':h=${bar_h}:eval=frame[grow];[$3][grow]overlay=x=${x0}:y=${bar_y}[bar]"
}

# chrome BEAT DURATION: story bar and wordmark, the same on every beat.
chrome() {
  printf '%s,%s' "$(story "$1")" "$(text "$margin" 118 40 "$muted" "panix")"
}

# caption NUMBER TITLE SUBTITLE: the block under the frame's middle band,
# staggered so its three lines read as one element arriving, not three pops.
caption() {
  local number=$1 title=$2 subtitle=$3

  printf '%s,%s,%s,%s' \
    "$(text "$margin" 1846 26 "$accent" "$number"):alpha='$(fade 0)'" \
    "$(text $((margin + 47)) 1846 26 "$dim" "/ 08"):alpha='$(fade 0)'" \
    "$(text "$margin" 1888 58 "$ink" "$title"):alpha='$(fade 0.06)':y='$(baseline 1888 58)+$(rise 0.06 12)'" \
    "$(text "$margin" 1980 26 "$dim" "$subtitle"):alpha='$(fade 0.14)':y='$(baseline 1980 26)+$(rise 0.14 12)'"
}

# travel DURATION RATE: pan distance in whole output pixels, one per frame.
travel() {
  awk -v d="$1" -v r="${2:-$rate}" 'BEGIN { printf "%d", int(d * r / 2) * 2 }'
}

# pan WIDTH HEIGHT: crop HEIGHT out of a canvas taller by the slack, moving the
# window down exactly one pixel per frame.
#
# The format conversion is not cosmetic. On yuv420p, crop rounds its offset to
# chroma alignment, so a one pixel step becomes two pixels every second frame,
# which is the judder this replaces. In rgb24 the offset is exact.
pan() {
  echo "format=rgb24,crop=$1:$2:0:'n'"
}

mode=$1
name=$2
shift 2

out="assets/promo/out/beats/${name}.mp4"
strip=()

# add_strip DURATION: append the solid accent source the story bar fill is cut
# from. It has to span the beat, because scale reads its own input time: a
# shorter strip would freeze the fill when it ran out.
add_strip() {
  strip+=(-f lavfi -i "color=c=${accent}:s=${w}x${bar_h}:d=$1:r=${fps}")
}

case $mode in
card)
  kind=$1
  duration=$2
  move=$(travel "$duration")
  beat=$([[ $kind == title ]] && echo 0 || echo 8)
  rule_w=$([[ $kind == title ]] && echo 690 || echo 760)
  rule_y=$([[ $kind == title ]] && echo 979 || echo 694)

  add_strip "$duration"

  filter=""
  # max(1,...): a zero width makes scale fall back to the input width, which
  # would paint the whole rule on frame 0.
  filter+="[1:v]scale=w='max(1,${rule_w}*min(t/0.9,1))':h=6:eval=frame[rule];"
  filter+="[0:v][rule]overlay=x=${margin}:y=${rule_y}"

  # Cards carry no plate, so their type is centred in the middle band: 1362 px
  # tall from y 300, and each block is measured to sit in the middle of it.
  case $kind in
  title)
    filter+=",$(text "$margin" 739 200 "$ink" "panix"):alpha='$(fade 0)'"
    filter+=",$(text "$margin" 1039 40 "$ink" "Universal Nix Deployment Orchestrator"):alpha='$(fade 0.26)'"
    filter+=",$(text "$margin" 1153 26 "$dim" "One config file. One ordered pipeline."):alpha='$(fade 0.40)'"
    filter+=",$(text "$margin" 1205 26 "$dim" "Every machine, every phase, in real time."):alpha='$(fade 0.52)'"
    ;;
  outro)
    filter+=",$(text "$margin" 542 96 "$ink" "panix deploy"):alpha='$(fade 0)'"

    phases=(Inspect Bootstrap Build Transfer Secrets Activate)
    for i in $(seq 0 5); do
      y=$((782 + i * 74))
      delay=$(awk -v i="$i" 'BEGIN { printf "%.2f", 0.30 + i * 0.06 }')
      filter+=",$(text $((margin + 140)) "$y" 36 0xc8ccd8 "${phases[$i]}"):alpha='$(fade "$delay")'"
      filter+=",$(text "$margin" $((y + 10)) 26 "$accent" "0$((i + 1))"):alpha='$(fade "$delay")'"
    done

    filter+=",$(text "$margin" 1342 26 "$dim" "panix.xyz"):alpha='$(fade 0.78)'"
    filter+=",$(text "$margin" 1394 26 "$dim" "github.com/mihakrumpestar/panix"):alpha='$(fade 0.88)'"
    ;;
  esac

  # The card pans as one object, then the chrome is painted on the finished
  # frame so the story bar stays put while its segment fills.
  "${ffmpeg_cmd[@]}" -y -loglevel error \
    -f lavfi -i "color=c=${bg}:s=${w}x$((h + move)):d=${duration}:r=${fps}" \
    "${strip[@]}" \
    -filter_complex "${filter},$(pan "$w" "$h")" -t "$duration" \
    -c:v libx264 -preset slow -crf 16 -pix_fmt yuv420p -r "$fps" "$work/body.mp4"

  "${ffmpeg_cmd[@]}" -y -loglevel error \
    -i "$work/body.mp4" "${strip[@]}" \
    -filter_complex "[0:v]$(chrome "$beat")[framed];$(fill "$beat" 1:v framed "$duration");[bar]format=yuv420p" \
    -c:v libx264 -preset slow -crf 16 -pix_fmt yuv420p -r "$fps" "$out"
  ;;
esac
