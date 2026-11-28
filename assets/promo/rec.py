#!/usr/bin/env python3
"""Record panix to an asciicast by driving a real pty.

VHS renders its own screen with a hand-rolled rasterizer that draws stems one
pixel wide, so small text comes out skeletal. This records the pty instead and
leaves drawing to agg, which shapes the font properly. It also lets the tape send
real SGR mouse events, so a click in the video selects the row it points at.

Usage: rec.py OUT.cast --script STEPS [--cols N --rows N]

The recorder starts an interactive shell with no prompt, so the tape types the
command into it and the beat shows the command being entered.

STEPS lines, one event each:

    <seconds> type        <text>          typed one character at a time
    <seconds> key         <keysym>        enter, esc, tab, up, down, left,
                                          right, pageup, pagedown, ctrl+<char>
    <seconds> click       <col> <row>     SGR left press and release, 1-based cell
    <seconds> wheel-up    <col> <row>     SGR wheel event
    <seconds> wheel-down  <col> <row>     SGR wheel event
"""
import argparse
import json
import os
import pty
import select
import signal
import struct
import sys
import termios
import time
import fcntl

KEYS = {
    "enter": b"\r",
    "esc": b"\x1b",
    "tab": b"\t",
    "space": b" ",
    "up": b"\x1b[A",
    "down": b"\x1b[B",
    "right": b"\x1b[C",
    "left": b"\x1b[D",
    "pageup": b"\x1b[5~",
    "pagedown": b"\x1b[6~",
}


# Seconds per character. Fast enough to read the command, slow enough that the
# echo is not a single frame.
TYPE_DELAY = 0.030

# Queries a program sends to learn the terminal's colours. bat asks for them to
# pick a dark or light theme and waits a second for each answer, which on screen
# is a second of empty plate. The recorder answers them so the program starts
# drawing immediately; the background is dark because the frames are dark.
REPLIES = (
    ("\x1b]10;?", "\x1b]10;rgb:ffff/ffff/ffff\x1b\\"),
    ("\x1b]11;?", "\x1b]11;rgb:0d0d/0d0d/1414\x1b\\"),
    ("\x1b[c", "\x1b[?62;22c"),
)


def answer(fd, text):
    """Reply to the terminal queries in text, once per query."""
    for query, reply in REPLIES:
        if query in text:
            os.write(fd, reply.encode())


def keysym(name: str) -> bytes:
    low = name.lower()
    if low in KEYS:
        return KEYS[low]
    if low.startswith("ctrl+") and len(low) == 6:
        return bytes([ord(low[5]) & 0x1F])
    return name.encode()


def sgr(kind: str, col: int, row: int, press: bool) -> bytes:
    button = {"click": 0, "wheel-up": 64, "wheel-down": 65}[kind]
    final = "M" if press else "m"
    return ("\x1b[<%d;%d;%d%s" % (button, col, row, final)).encode()


def drain(fd, events, stamp):
    """Read whatever the terminal has produced, without blocking.

    Typing runs outside the main loop, so it has to pump the pty itself; else the
    echoed characters would sit unread until the next select and land with the
    wrong timestamps.
    """
    while True:
        ready, _, _ = select.select([fd], [], [], 0)
        if not ready:
            return
        try:
            chunk = os.read(fd, 1 << 16)
        except OSError:
            return
        if not chunk:
            return
        answer(fd, chunk.decode("utf-8", "replace"))
        events.append([stamp(), "o", chunk.decode("utf-8", "replace")])


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("out")
    ap.add_argument("--script", required=True)
    ap.add_argument("--cwd", default=".")
    ap.add_argument("--cols", type=int, default=120)
    ap.add_argument("--rows", type=int, default=86)
    ap.add_argument("--timeout", type=float, default=180.0)
    ap.add_argument("--idle-exit", type=float, default=1.2,
                    help="stop this long after the last scheduled event")
    args = ap.parse_args()

    steps = []
    with open(args.script, encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            when, action, rest = line.split(" ", 2)
            steps.append((float(when), action, rest))

    env = dict(os.environ)
    env.update({"TERM": "xterm-256color", "COLORTERM": "truecolor", "PS1": ""})

    # The window size is set on the slave before the child exists, so the shell
    # never starts at 0x0 and never has to be told twice. login_tty makes the
    # child a session leader on that tty, which is also what lets the recorder
    # kill the whole group at the end.
    master, slave = pty.openpty()
    fcntl.ioctl(slave, termios.TIOCSWINSZ,
                struct.pack("HHHH", args.rows, args.cols, 0, 0))

    pid = os.fork()
    if pid == 0:
        os.close(master)
        os.login_tty(slave)
        os.chdir(args.cwd)
        # An interactive shell with no prompt and no rc files: the tape types the
        # command, so the beat shows it being entered instead of opening on a
        # finished screen. Without -f, a home without dotfiles makes zsh run
        # zsh-newuser-install, which would fill the first frames with its menu.
        os.execvpe("zsh", ["zsh", "-f", "-i", "-o", "nopromptsp"], env)

    os.close(slave)
    fd = master

    events = []
    start = time.monotonic()
    next_step = 0
    last_event_at = start

    def stamp() -> float:
        return round(time.monotonic() - start, 4)

    while True:
        now = time.monotonic()
        if now - start > args.timeout:
            break

        while next_step < len(steps) and steps[next_step][0] <= now - start:
            _, action, rest = steps[next_step]
            next_step += 1
            last_event_at = now

            if action == "key":
                os.write(fd, keysym(rest))
            elif action == "type":
                # Typed at a human rate, one character at a time, so the beat
                # shows the command being entered instead of appearing whole.
                for ch in rest:
                    os.write(fd, ch.encode())
                    drain(fd, events, stamp)
                    time.sleep(TYPE_DELAY)
                continue
            elif action in ("click", "wheel-up", "wheel-down"):
                col, row = (int(v) for v in rest.split())
                os.write(fd, sgr(action, col, row, True))
                if action == "click":
                    time.sleep(0.05)
                    os.write(fd, sgr(action, col, row, False))

        ready, _, _ = select.select([fd], [], [], 0.02)
        if ready:
            try:
                chunk = os.read(fd, 1 << 16)
            except OSError:
                break
            if not chunk:
                break
            answer(fd, chunk.decode("utf-8", "replace"))
            events.append([stamp(), "o", chunk.decode("utf-8", "replace")])
        elif next_step >= len(steps) and time.monotonic() - last_event_at > args.idle_exit:
            break

    # An interactive shell ignores SIGTERM, and a stray child keeps the pty
    # open, so the recorder would hang waiting for it. Kill the group.
    try:
        os.close(fd)
    except OSError:
        pass
    # The child is a session leader through forkpty, so its process group id is
    # its pid and the group takes the shell and its children with it.
    try:
        os.killpg(pid, signal.SIGKILL)
    except (ProcessLookupError, PermissionError):
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
    try:
        os.waitpid(pid, 0)
    except ChildProcessError:
        pass

    header = {
        "version": 2,
        "width": args.cols,
        "height": args.rows,
        "timestamp": int(time.time()),
        "env": {"TERM": "xterm-256color", "SHELL": "/bin/zsh"},
    }
    with open(args.out, "w", encoding="utf-8") as fh:
        fh.write(json.dumps(header) + "\n")
        for ev in sorted(events, key=lambda e: e[0]):
            fh.write(json.dumps(ev) + "\n")

    return 0


if __name__ == "__main__":
    sys.exit(main())
