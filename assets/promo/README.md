# Promo video

A recording of the real TUI, driven through a pty and drawn by `agg`. Portrait
1080x2160, so it drops into a README or a phone without letterboxing.

```
task promo:setup    # stage the demo fleet in /tmp/demo and warm its build
task promo:render   # record, draw and compose every beat, then concatenate
```

The result is `out/panix-promo.mp4` (1080x2160, 25 fps, silent, 61.6 s).

## Layout

- `setup.sh`: copies the demo fleet to `/tmp/demo` and runs one deploy so the
  recording does not spend its runtime on a cold Nix build.
- `cut.sh`: the beat table (title, duration, timeline, key chips) and the
  pipeline. Records each beat, draws it, resolves its overlay, composes it, then
  concatenates in beat order.
- `rec.py`: drives a real pty. Types the command one character at a time, sends
  SGR mouse press and release events, and answers the terminal colour queries a
  program sends before it decides how to draw (bat asks, and waits a second per
  query, which on screen is a second of empty plate). It writes an asciicast.
- `overlay.py`: reads the drawn frames and derives where the pointer and click
  ripple belong, by finding the selection band the click actually produced.
- `beat.py`: composites one beat. Scales the `agg` output into the plate, paints
  the chrome and caption, draws the pointer, ripple and key chips.
- `compose.sh`: draws the two cards (title, outro). They are type, not terminal.
- `demo/flake.nix`: a synthetic fleet of nine services plus two home profiles.
  Every activation script is a real script with multi-step output, so the build
  logs read like a deploy rather than like one echo per phase.
- `demo/panix.yml`: twenty machine entries across nine services and two home
  configurations, grouped by tag (`edge`, `payments`, `workers`, `data`,
  `observability`, `batch`) so a beat can deploy a slice of the fleet.

## Why not VHS

VHS rasterizes glyphs with its own renderer. At `FontSize 21` a stem comes out one
pixel wide in a 25 px cell, 8% ink and 24 px of blank, so words read as if they had
tracking, and downscaling a larger VHS capture only thins the hairline further.
`rec.py` records the pty and `agg` shapes the real font instead, so a stem covers
41 to 52% of its cell. Nothing here re-renders terminal text: what a frame shows is
what the terminal drew.

## Frame

Everything sits in a 960 px column with 60 px margins.

- y 72: story bar, one segment per beat. Segments behind the playhead are solid,
  the current one fills left to right, the rest are track colour.
- y 116: wordmark, and the key chip row.
- y 300 to 1662: plate; the window is scaled to its width and clamped to its
  height, so it never paints over the margin.
- y 1846 to 2030: chapter number, title, subtitle.

Chapters never take a full screen. Each beat carries its chapter in the caption
block, and the story bar carries position and progress for the whole video.

## Window

Recorded at 120 columns by 86 rows, drawn by `agg` at 30 px, which is 2196x3132
and almost exactly the plate's shape. Scaled to 960 wide it lands at 0.437 and
shows the whole window: the table keeps every column, including the ones panix
would truncate if the recording were narrower.

The two config beats record at 64 columns by 45 rows instead: their content is
60-column YAML printed at the top left, so a window shaped like the text fills the
plate at close to 1:1 instead of leaving the block as an island in a wide screen.

## Interaction

The mouse is real. `rec.py` writes SGR sequences into the pty, so a click is what
selects the row and a wheel event is what scrolls the log.

The pointer is not placed by hand. `overlay.py` samples the drawn frames for as
long as the pointer shows, finds the selection band in each sample, and hands
`beat.py` a path, so the pointer sits on the row the click actually selected. It
arrives from a few rows below, settles on the band, and fades out 1.35 s after the
click (0.16 s in, 0.35 s out), so it marks an interaction rather than hovering for
the rest of the beat. The samples are coarser than the GIF on a busy beat, so a row
that moved between samples is followed by interpolation; on the current beats the
band holds still. The ripple fires at the first sample's coordinates.

Key chips are drawn in the chrome band on the wordmark line, right aligned, never
over terminal content. Every chip of the beat is laid out on every frame, with
alpha 0 before its key and after it expires, so the row never shifts when one
appears or fades. A chip lives 1.1 s. The list is editorial: one chip per key the
beat presses and one `scroll` chip per wheel event, so the theming beat shows
`ctrl+t`, `up x16` and `enter`, and a beat that wheels its log shows why the text
moved. The theming beat walks the built-in themes; there is no custom theme file
in the demo, because a second theme only for the video would be a fixture with no
other purpose.

## Type

Everything except the terminal is drawn by Pillow against the real Nerd Font,
positioned by cap top (cap height is 0.73 em above the baseline).

Sizes on the 1080 wide frame: wordmark 40, chapter number 26, title 58, subtitle
26, key chip 26.

## Beat table

`beats` in `cut.sh` is the order of the cut, and the recording loop, the card loop
and the concat all read it. `meta()` holds the editorial data per beat: number,
title, subtitle, duration in the cut, record seconds, and the click times with the
plate x where each one lands. `steps()` holds the timeline in the recorder's
format, `keys()` the chips, `grid()` the window size. A beat with no clip is an
error at concat time, and the final duration is checked against the frame count.

A beat holds its last frame when the recording is shorter than the beat, so beat
length is set by the cut, not by how fast the recording ran.

## Re-rendering

```
assets/promo/cut.sh 03-deploy      # one beat, re-recorded
assets/promo/cut.sh --reuse        # every beat from the existing casts
```

`--reuse` skips the pty and redraws from `out/cast`, which is what to use when
only the compositor or the numbers changed. Either form rewrites
`out/panix-promo.mp4` from all nine beats, so a partial run cannot leave a
fragment behind.

## Notes

- `demo/services.sessionStore` fails its first activation on purpose and touches
  `/tmp/demo/.retried` when it does, so the next run recovers. `cut.sh` deletes
  that file before every TUI beat, so each recording starts from the failure: the
  deploy beat shows `activation fai..` on cache-01, and the retry beat shows `r`
  clearing it.
- Every TUI beat records the binary built from this repository (`nix build .`),
  not whatever `panix` is on PATH, so the video cannot show an older release.
- Every tool the pipeline needs is resolved from the flake's own nixpkgs input
  (`builtins.getFlake .inputs.nixpkgs`), so agg, the font, ffmpeg and the Python
  with Pillow are the same versions on any machine, and a caller's `NIX_PATH`
  cannot change what the frames look like.
- Nothing runs against a real machine: the fleet sets `ssh.hostname: workstation`
  once at the fleet level, and panix treats the local hostname as local, so no
  connection is ever opened.
- The recorder makes the shell a session leader on a pty whose size is set
  before the fork, then kills the whole process group at the end. An interactive
  zsh ignores SIGTERM, and a surviving child holds the pty open, which would hang
  the recording.
