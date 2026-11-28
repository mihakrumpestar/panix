#!/usr/bin/env python3
"""Compose one promo beat: a recorded terminal window plus interaction overlay.

The terminal picture comes from agg, which shapes the real font; this script only
scales it, paints the plate and chrome, and draws the overlay (pointer, click
ripple, key chips) on top. Nothing here re-renders terminal text, so what a
frame shows is what the terminal drew.

Usage:
  beat.py WINDOW.gif OVERLAY.json OUT.mp4 --number 03 --title T --subtitle S \
      --duration 9.6 --font /path/font.ttf

Overlay JSON, coordinates as fractions of the window:
  {"pointer": [{"from": 2.5, "to": 4.2, "x": 0.34,
                "track": [[2.55, 0.141], [2.67, 0.145]],
                "move_from": [0.55, 0.42], "move_ms": 300}],
   "ripples": [{"at": 2.6, "x": 0.34, "y": 0.14, "ms": 460}],
   "keys":    [{"at": 7.6, "label": "c"}]}
"""
import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile

from PIL import Image, ImageDraw, ImageFont

W, H = 1080, 2160
MARGIN = 60
PLATE_X = 60
PLATE_Y = 300
PLATE_W = 960
PLATE_H = 1362
BAR_Y, BAR_H, SEG, GAP = 72, 6, 101, 6

BG = (13, 13, 20)
PLATE = (29, 29, 39)
ACCENT = (110, 199, 216)
INK = (232, 232, 240)
DIM = (154, 161, 180)
MUTED = (58, 63, 82)
TRACK = (35, 40, 58)

# A pointer about one row tall: big enough to read at phone width, small enough
# that it never covers the row it points at.
POINTER = [(0, 0), (0, 20), (5, 15), (8, 23), (11, 21), (8, 14), (14, 14)]


def cap_text(draw, x, cap_top, size, colour, text, font):
    # The font's cap height is 0.73 em above the baseline.
    draw.text((x, cap_top + 0.73 * size), text, font=font, fill=colour, anchor="ls")


def chrome(draw, beat, fonts):
    for i in range(9):
        x0 = MARGIN + i * (SEG + GAP)
        draw.rectangle([x0, BAR_Y, x0 + SEG - 1, BAR_Y + BAR_H - 1],
                       fill=ACCENT if i < beat else TRACK)
    cap_text(draw, MARGIN, 118, 40, MUTED, "panix", fonts[40])


def caption(draw, number, title, subtitle, fonts):
    cap_text(draw, MARGIN, 1846, 26, ACCENT, number, fonts[26])
    cap_text(draw, MARGIN + 47, 1846, 26, DIM, "/ 08", fonts[26])
    cap_text(draw, MARGIN, 1888, 58, INK, title, fonts[58])
    cap_text(draw, MARGIN, 1980, 26, DIM, subtitle, fonts[26])


def track_y(track, t):
    """Row centre at time t, linearly between the samples nearest to it."""
    if not track:
        return 0.0
    if t <= track[0][0]:
        return track[0][1]
    for (t0, y0), (t1, y1) in zip(track, track[1:]):
        if t <= t1:
            k = (t - t0) / (t1 - t0) if t1 > t0 else 1.0
            return y0 + (y1 - y0) * k
    return track[-1][1]


def pointer(img, x, y, alpha=1.0):
    """The classic pointer, hotspot at the tip, fading out with alpha."""
    layer = Image.new("RGBA", img.size, (0, 0, 0, 0))
    draw = ImageDraw.Draw(layer)
    pts = [(x + px, y + py) for px, py in POINTER]
    a = int(255 * max(0.0, min(1.0, alpha)))
    if a <= 2:
        return
    draw.polygon(pts, fill=(248, 248, 252, a), outline=(18, 18, 26, a))
    draw.line(pts + [pts[0]], fill=(18, 18, 26, a), width=2)
    img.paste(layer, (0, 0), layer)


def ripple(img, cx, cy, k):
    draw = ImageDraw.Draw(img)
    radius = 6 + 34 * k
    alpha = int(210 * (1 - k))
    colour = tuple(int(c * alpha / 255 + b * (1 - alpha / 255))
                   for c, b in zip(ACCENT, PLATE))
    draw.ellipse([cx - radius, cy - radius, cx + radius, cy + radius],
                 outline=colour, width=2)


def key_chip(img, font, x, y, label, alpha):
    """A keycap: a chip with the key label centred, drawn from rectangles."""
    w = int(font.getlength(label)) + 36
    h = 42
    layer = Image.new("RGB", (w, h), BG)
    draw = ImageDraw.Draw(layer)
    draw.rectangle([0, 0, w - 1, h - 1], fill=(52, 58, 80), outline=(78, 86, 112))
    draw.rectangle([3, 3, w - 4, h - 5], fill=(40, 45, 62))
    draw.text((w / 2, h - 12), label, font=font, fill=(222, 228, 242), anchor="ms")
    if alpha < 1:
        layer = Image.blend(Image.new("RGB", (w, h), BG), layer, alpha)
    img.paste(layer, (int(x), int(y)))
    return w


def key_row(img, font, chips):
    """Key chips on the wordmark line, right aligned and clear of the plate.

    chips is the beat's whole roster as (label, alpha), in order, with alpha 0 for
    keys that have not happened yet or have expired. Laying out every slot all the
    time keeps each chip in place: a new one fades in without pushing the others,
    and an old one fades out without leaving a hole that closes.
    """
    widths = [int(font.getlength(label)) + 36 for label, _ in chips]
    total = sum(widths) + 10 * (len(chips) - 1)
    x = W - MARGIN - total
    for (label, alpha), w in zip(chips, widths):
        key_chip(img, font, x, 116, label, alpha)
        x += w + 10


FFMPEG = ["ffmpeg"] if shutil.which("ffmpeg") else [
    "nix", "shell", "nixpkgs#ffmpeg", "--command", "ffmpeg"]
FFPROBE = ["ffprobe"] if shutil.which("ffprobe") else [
    "nix", "shell", "nixpkgs#ffmpeg", "--command", "ffprobe"]


def probe(path):
    out = subprocess.run(FFPROBE + ["-v", "error", "-select_streams", "v:0",
                                    "-show_entries", "stream=width,height",
                                    "-of", "csv=p=0", path],
                         capture_output=True, text=True, check=True).stdout.strip()
    w, h = (int(v) for v in out.split(","))
    return w, h


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("gif")
    ap.add_argument("overlay")
    ap.add_argument("out")
    ap.add_argument("--number", required=True)
    ap.add_argument("--title", required=True)
    ap.add_argument("--subtitle", required=True)
    ap.add_argument("--duration", type=float, required=True)
    ap.add_argument("--font", required=True)
    ap.add_argument("--fps", type=int, default=25)
    ap.add_argument("--tmp", default=tempfile.mkdtemp(prefix="beat-"))
    args = ap.parse_args()

    with open(args.overlay, encoding="utf-8") as fh:
        ov = json.load(fh)

    os.makedirs(args.tmp, exist_ok=True)

    # agg writes a GIF with its own frame delays; resample onto a fixed grid so
    # every frame is addressable by time.
    raw = os.path.join(args.tmp, "win.mp4")
    subprocess.run(FFMPEG + ["-y", "-loglevel", "error", "-i", args.gif,
                             "-vf", "fps=%d" % args.fps, "-c:v", "libx264",
                             "-crf", "12", "-pix_fmt", "yuv444p", raw], check=True)

    win_w, win_h = probe(raw)

    # The window is what the plate shows, so its width sets the cell size. The
    # height is clamped to the plate: the capture is a few pixels off the plate's
    # aspect, and a window taller than the plate would paint over the margin.
    disp_h = min(int(round(win_h * PLATE_W / win_w)), PLATE_H)

    frames = int(round(args.duration * args.fps))
    fonts = {size: ImageFont.truetype(args.font, size) for size in (26, 40, 58)}

    dec = subprocess.Popen(
        FFMPEG + ["-v", "error", "-i", raw,
                  "-vf", "scale=%d:%d:flags=lanczos" % (PLATE_W, disp_h),
                  "-f", "rawvideo", "-pix_fmt", "rgb24", "-"],
        stdout=subprocess.PIPE)
    enc = subprocess.Popen(
        FFMPEG + ["-y", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgb24",
                  "-s", "%dx%d" % (W, H), "-r", str(args.fps), "-i", "-",
         "-c:v", "libx264", "-preset", "slow", "-crf", "16",
         "-pix_fmt", "yuv420p", "-r", str(args.fps), args.out], stdin=subprocess.PIPE)

    frame_bytes = PLATE_W * disp_h * 3
    top = PLATE_Y + (PLATE_H - disp_h) // 2
    win = None
    for f in range(frames):
        t = f / args.fps
        buf = dec.stdout.read(frame_bytes)
        if len(buf) == frame_bytes:
            win = Image.frombytes("RGB", (PLATE_W, disp_h), buf)
        elif win is None:
            break

        # A recording shorter than its beat holds its last frame: the beat's
        # length is an editorial decision, not the recorder's.
        img = Image.new("RGB", (W, H), BG)
        img.paste(win, (PLATE_X, top))
        draw = ImageDraw.Draw(img)
        chrome(draw, int(args.number), fonts)
        caption(draw, args.number, args.title, args.subtitle, fonts)

        def at(nx, ny):
            return PLATE_X + nx * PLATE_W, top + ny * disp_h

        # The whole roster is laid out every frame, each chip with its own alpha:
        # a key that has not been pressed yet and one that expired are both drawn
        # at zero, so the row never shifts when a chip appears or leaves.
        roster = []
        for c in ov.get("keys", []):
            if t < c["at"]:
                alpha = 0.0
            else:
                alpha = min(1.0, (t - c["at"]) / 0.14,
                            max(0.0, (c["at"] + c.get("ms", 1100) / 1000 - t) / 0.30))
            roster.append([c["label"], alpha])
        if any(a > 0 for _, a in roster):
            key_row(img, fonts[26], roster)

        for r in ov.get("ripples", []):
            life = r.get("ms", 420) / 1000
            if r["at"] <= t <= r["at"] + life:
                ripple(img, *at(r["x"], r["y"]), (t - r["at"]) / life)

        for p in ov.get("pointer", []):
            if not (p["from"] <= t <= p["to"]):
                continue
            x, y = at(p["x"], track_y(p["track"], t))
            if p.get("move_from"):
                k = min(1.0, (t - p["from"]) / (p.get("move_ms", 300) / 1000))
                k = 1 - (1 - k) ** 3
                fx, fy = at(*p["move_from"])
                x, y = fx + (x - fx) * k, fy + (y - fy) * k
            # The pointer fades in on arrival and out before its segment ends,
            # so it marks the click rather than hovering for the whole beat.
            fade_in = min(1.0, (t - p["from"]) / 0.16)
            fade_out = min(1.0, (p["to"] - t) / 0.35)
            pointer(img, x, y, min(fade_in, fade_out))

        enc.stdin.write(img.tobytes())

    enc.stdin.close()
    enc.wait()
    dec.kill()
    return enc.returncode


if __name__ == "__main__":
    sys.exit(main())
