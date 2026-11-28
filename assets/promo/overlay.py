#!/usr/bin/env python3
"""Derive the interaction overlay from the recording itself.

Pointer coordinates are read off the rendered frames rather than guessed: after
each scheduled click, the selected row's background is located and the pointer is
pinned to it, so the pointer sits on the row that is actually highlighted.

Usage: overlay.py GIF STEPS.json OUT.json
"""
import argparse
import json
import os
import subprocess
import sys
import tempfile

from PIL import Image

SELECTION_RGB_ERROR = 26
POINTER_SECONDS = 1.35


def frame_at(gif, t, tmp):
    """One frame at time t. Leaves no file behind for the next sample to reuse.

    ffmpeg exits 0 and writes nothing when the seek lands past the last frame,
    so a leftover probe.png from an earlier sample would be read as this frame.
    """
    path = os.path.join(tmp, "probe.png")
    if os.path.exists(path):
        os.unlink(path)
    subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-ss", "%.3f" % t,
                    "-i", gif, "-frames:v", "1", "-update", "1", path], check=True)
    if not os.path.exists(path):
        return None
    return Image.open(path).convert("RGB")


def selection_band(img):
    """Return (top, bottom) of the selected row in window fractions, or None.

    The selection fill is a desaturated violet: red is closer to blue than to
    green, which nothing else in the frame satisfies across a whole row.
    """
    px = img.load()
    w, h = img.size
    hits = []
    for y in range(h):
        n = 0
        for x in range(0, w, 7):
            r, g, b = px[x, y]
            if abs(r - 59) < SELECTION_RGB_ERROR and abs(g - 50) < SELECTION_RGB_ERROR \
                    and abs(b - 87) < SELECTION_RGB_ERROR:
                n += 1
        if n > (w / 7) * 0.25:
            hits.append(y)
    if not hits:
        return None
    bands, cur = [], None
    for y in hits:
        if cur and y - cur[1] <= 4:
            cur[1] = y
        else:
            if cur:
                bands.append(tuple(cur))
            cur = [y, y]
    if cur:
        bands.append(tuple(cur))
    # A highlight that is one row tall is the table's selection; a taller band is
    # a viewport edge, which the row sweep above also trips.
    top, bottom = max(bands, key=lambda b: b[1] - b[0])
    if bottom - top > h / 4:
        return None
    return top / h, bottom / h


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("gif")
    ap.add_argument("steps")
    ap.add_argument("out")
    ap.add_argument("--tmp", default=tempfile.mkdtemp(prefix="overlay-"))
    args = ap.parse_args()

    with open(args.steps, encoding="utf-8") as fh:
        steps = json.load(fh)

    clicks = [s for s in steps["clicks"]]
    overlay = {"pointer": [], "ripples": [], "keys": steps.get("keys", [])}

    for i, click in enumerate(clicks):
        # The pointer shows for a moment after the click and fades out; a later
        # click ends the segment early so two arrows are never on screen.
        end = click["at"] + POINTER_SECONDS
        if i + 1 < len(clicks):
            end = min(end, clicks[i + 1]["at"] - 0.05)

        # The table re-lays itself as rows arrive, so the selected row can move
        # under the pointer. Sample the band across the segment and hand over a
        # path. The samples are coarser than the GIF on a busy beat, so a moving
        # row comes out as a ramp between measured points, not as a measurement
        # of every frame; on the current beats the band holds still anyway.
        track = []
        t = click["at"] + 0.12
        while t <= end + 1e-6:
            img = frame_at(args.gif, t, args.tmp)
            band = selection_band(img) if img is not None else None
            if band is not None:
                track.append([round(t, 2), round((band[0] + band[1]) / 2, 4)])
            t += 0.12
        if not track:
            print("no selection band after the click at %.2fs" % click["at"],
                  file=sys.stderr)
            sys.exit(1)
        y = track[0][1]

        # The pointer enters a few rows below the target and settles on the row
        # the click selects, then fades out: it marks the interaction instead of
        # hovering for the rest of the beat.
        overlay["pointer"].append({
            "from": click["at"] - 0.05,
            "to": end,
            "x": click["x"],
            "track": track,
            "move_from": [0.55, min(0.97, y + 0.055)],
            "move_ms": 260,
        })
        overlay["ripples"].append({"at": click["at"] + 0.02, "x": click["x"],
                                   "y": y, "ms": 460})

    with open(args.out, "w", encoding="utf-8") as fh:
        json.dump(overlay, fh, indent=2)
    print("wrote %s (%d pointer segments)" % (args.out, len(overlay["pointer"])))


if __name__ == "__main__":
    main()
