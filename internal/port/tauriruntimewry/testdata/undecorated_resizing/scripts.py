"""Writes the scripts for record-windows to standard output. A blank line begins a script, in which the
first window of the application has the number 1. The README explains the steps."""

import random
import sys

STYLE = 0x00CF0000  # WS_OVERLAPPEDWINDOW
FIXED = 0x00C80000  # without WS_SIZEBOX and WS_MAXIMIZEBOX
FULLSCREEN = 0x10000000  # WS_VISIBLE: what tao leaves of the style
MAX = 3
HIT, DOWN, SHADOWS, SIZE = 0x84, 0xA1, 0x464, 0x5
out = []


def script(title, *steps):
    out.append(f"\n# {title}\n" + "\n".join(steps))


def new(x=100, y=100, w=320, h=240, style=STYLE, dpi=96, fx=4, fy=5):
    return f"new {x} {y} {w} {h} {style} {dpi} {fx} {fy}"


def points(x, y, w, h, bx, by):
    """The corners, the edges and the pixels next to where the borders end."""
    for px in (-1, 0, bx - 1, bx, w // 2, w - bx - 1, w - bx, w - 1, w):
        for py in (-1, 0, by - 1, by, h // 2, h - by - 1, h - by, h - 1, h):
            yield x + px, y + py


for shadows in (0, 1):
    for x, y, w, h, dpi in ((100, 100, 320, 240, 96), (-400, -300, 200, 100, 144), (0, 0, 5, 7, 96), (0, 0, 0, 0, 96)):
        for message in (HIT, DOWN):
            steps = [new(x, y, w, h, dpi=dpi), f"attach 1 {shadows}"]
            steps += [f"child 1 {message} {1 if message == DOWN else 0} {px} {py}"
                      for px, py in points(x, y, w, h, 4 * dpi // 96, 5 * dpi // 96)]
            script(f"shadows {shadows}, {w}x{h} at {x},{y} with {dpi} dpi, message {message:#x}", *steps, "close 1")

    script(f"shadows {shadows}: not resizable, then resizable, then full screen",
           new(style=FIXED), f"attach 1 {shadows}", f"child 1 {HIT} 0 100 100", f"child 1 {DOWN} 1 100 100",
           f"size 1 320 240 1 {STYLE} 96", f"child 1 {HIT} 0 100 100", f"child 1 {DOWN} 1 100 100",
           f"size 1 1920 1080 1 {FULLSCREEN} 96", f"child 1 {HIT} 0 100 100", f"child 1 {DOWN} 1 100 100",
           f"size 1 1920 1080 1 {FULLSCREEN | 0x40000} 96", f"child 1 {HIT} 0 100 100", "close 1")
    script(f"shadows {shadows}: maximised and back, minimised, another DPI, no area",
           new(), f"attach 1 {shadows}", f"size 1 1920 1080 {MAX} {STYLE} 96", f"child 1 {HIT} 0 100 100",
           f"size 1 640 480 1 {STYLE} 96", f"size 1 0 0 2 {STYLE} 96", f"size 1 640 480 9 {STYLE} 96",
           f"size 1 960 720 1 {STYLE} 144", f"child 1 {HIT} 0 105 107", f"child 1 {HIT} 0 106 107",
           f"size 1 960 720 1 {STYLE} 480", "close 1")
    for update in (0, 1):
        script(f"shadows {shadows}, updated to {update}",
               new(), f"attach 1 {shadows}", f"update 1 {update}", f"child 1 {HIT} 0 100 200", f"child 1 {DOWN} 1 100 200",
               f"size 1 640 480 1 {STYLE} 96", f"child 1 {SHADOWS} 1 0 0", f"child 1 {HIT} 0 100 200",
               f"parent 1 {SHADOWS} 1 0", f"size 1 320 240 1 {STYLE} 96", f"child 1 {SHADOWS} 0 1 1",
               f"child 1 {HIT} 0 100 200", f"parent 1 {SHADOWS} 0 1", f"size 1 320 240 1 {STYLE} 96",
               f"update 1 {update}", "close 1")
    script(f"shadows {shadows}: attached twice, detached twice, attached again",
           new(), "detach 1", f"update 1 1", f"attach 1 {shadows}", f"attach 1 {1 - shadows}", "detach 1", "detach 1",
           f"size 1 640 480 1 {STYLE} 96", f"parent 1 {SHADOWS} 1 0", "update 1 1", f"attach 1 {1 - shadows}",
           f"size 1 320 240 1 {STYLE} 96", "detach 1", "close 1")
    script(f"shadows {shadows}: two windows",
           new(), new(500, 500, 100, 100), f"attach 1 {shadows}", f"attach 2 {1 - shadows}", f"size 1 640 480 1 {STYLE} 96",
           f"size 2 200 200 1 {STYLE} 96", "detach 1", f"size 2 300 200 1 {STYLE} 96", "close 2",
           f"attach 1 {shadows}", "close 1")
script("other messages are only passed on",
       new(), "attach 1 0", "child 1 15 1 2 3", "parent 1 15 1 2", f"child 1 {SIZE} 0 1 1", f"parent 1 {HIT} 0 5", "close 1")

# Every call of each operation fails once, and code of the application runs before every call.
OPS = {
    "attach": ([new()], ["attach 1 {s}"], 24),
    "size": ([new(), "attach 1 {s}"], [f"size 1 640 480 1 {STYLE} 96"], 16),
    "maximise": ([new(), "attach 1 {s}"], [f"size 1 1920 1080 {MAX} {STYLE} 96"], 5),
    "update": ([new(), "attach 1 {s}"], ["update 1 1"], 18),
    "detach": ([new(), "attach 1 {s}"], ["detach 1"], 7),
    "close": ([new(), "attach 1 {s}"], ["close 1"], 7),
    "hit": ([new(), "attach 1 {s}"], [f"child 1 {HIT} 0 100 100"], 7),
    "down": ([new(), "attach 1 {s}"], [f"child 1 {DOWN} 1 100 100"], 8),
}
INSIDE = ["close 1", "detach 1", "attach 1 1", "update 1 1", f"size 1 200 150 1 {STYLE} 144", f"size 1 9 9 {MAX} {STYLE} 96"]
AFTER = [f"child 1 {HIT} 0 100 200", f"size 1 500 400 1 {STYLE} 96", "attach 1 0", f"size 1 400 500 1 {STYLE} 96", "close 1"]


def fill(steps, shadows):
    return [s.replace("{s}", str(shadows)) for s in steps]


for name, (before, op, calls) in OPS.items():
    for shadows in (0, 1):
        for n in range(1, calls + 1):
            script(f"{name}, shadows {shadows}: call {n} fails",
                   *fill(before, shadows), fill(op, shadows)[0] + f" | !{n}", *AFTER)
            if name in ("hit", "down"):
                continue  # none of these calls gives the application a turn
            for inside in INSIDE:
                script(f"{name}, shadows {shadows}: {inside.split()[0]} before call {n}",
                       *fill(before, shadows), fill(op, shadows)[0] + f" | @{n} {inside}", *AFTER)

if len(sys.argv) == 3:  # seed and number: random scripts instead
    r = random.Random(int(sys.argv[1]))
    out.clear()
    for i in range(int(sys.argv[2])):
        def op():
            s, w = r.randrange(2), r.choice([1, 1, 1, 2])
            return r.choice([
                f"attach {w} {s}", f"attach {w} {s}", f"detach {w}", f"update {w} {s}", f"close {w}",
                f"size {w} {r.randrange(700)} {r.randrange(500)} {r.choice([1, 1, 2, 3])} {r.choice([STYLE, STYLE, FIXED])} {r.choice([96, 120, 144, 192])}",
                f"child {w} {r.choice([HIT, DOWN])} 1 {100 + r.randrange(-2, 330)} {100 + r.randrange(-2, 250)}",
                f"child {w} {SHADOWS} {s} 0 0", f"parent {w} {SHADOWS} {s} {1 - s}"])
        steps = [new(dpi=r.choice([96, 144])), new(120, 120, 300, 200)]
        for _ in range(14):
            step, at = op(), r.randrange(1, 4)
            for _ in range(r.choice([0, 1, 1, 2, 3])):
                step += f" | @{at} {op()}"
                at += r.randrange(1, 6)
            if r.random() < 0.2:
                step += f" | !{r.randrange(1, 14)}"
            steps.append(step)
        script(f"random {i}", *steps, "close 1", "close 2")
print("\n".join(out))
