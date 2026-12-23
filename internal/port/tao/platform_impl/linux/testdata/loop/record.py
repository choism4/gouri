# Copyright Gouri contributors
# SPDX-License-Identifier: Apache-2.0 OR MIT
"""Compile verbatim blocks of the pinned crate against a headless GTK stand-in."""
import hashlib
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile

root = Path(__file__).resolve().parent
archive = Path(sys.argv[1])
if hashlib.sha256(archive.read_bytes()).hexdigest() != "02ca9c0ce2a2fd70dc4ef4449ca5e8d30e6fa0db111cd8008594602a06a68371":
    raise SystemExit("wrong tao archive")
with tarfile.open(archive) as crate:
    def read(name):
        return crate.extractfile("tao-0.37.3/src/" + name).read().decode()
    window = read("window.rs")
    loop = read("platform_impl/linux/event_loop.rs")


def block(src, start, end="\n}"):
    i = src.index(start)
    return src[i:src.index(end, i)+len(end)]


cursor = block(window, "pub enum CursorIcon")
pieces = [
    "#[derive(Default)]", cursor,
    block(window, "pub enum ResizeDirection"),
    block(window, "pub(crate) fn hit_test("),
    block(loop, "impl CursorIcon {"),
    block(loop, "impl ResizeDirection {"),
    "fn cursors() {",
    *[f'println!("cursor {{}}", CursorIcon::{v}.to_str());'
      for v in re.findall(r"^  (\w+),", cursor, re.M)],
    "}",
    "impl<T> EventLoop<T> {",
    block(loop, "  pub(crate) fn run_return<F>", "\n  }"),
    "}",
]
with tempfile.TemporaryDirectory(dir=root) as temp:
    d = Path(temp)
    src = d / "probe.rs"
    src.write_text((root / "headless.rs").read_text() + "\n" + "\n".join(pieces))
    binary = d / "probe"
    subprocess.run(["rustc", "--edition=2021", src, "-o", binary],
                   env=dict(os.environ, TMPDIR=temp), check=True)
    sys.stdout.buffer.write(subprocess.check_output([binary]))
