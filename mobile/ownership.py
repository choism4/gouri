"""Check mobile file ownership against unpacked pinned crates or their published archives."""
from collections import Counter
from pathlib import Path
import io
import re
import sys
import tarfile
import urllib.request

pins = "tao-0.37.3 wry-0.57.4 tauri-2.12.7 tauri-runtime-wry-2.12.5 tauri-cli-2.12.6 tauri-build-2.7.6 tauri-macros-2.7.6 cargo-mobile2-0.22.5 tao-macros-0.1.4 tauri-utils-2.10.4 tauri-plugin-2.8.0 tauri-runtime-2.12.4".split()
here = Path(__file__).parent


def files(pin):
    if len(sys.argv) > 1:
        base = Path(sys.argv[1]) / pin
        if not base.is_dir():
            raise SystemExit(f"missing {base}")
        for p in base.rglob("*"):
            if p.is_file():
                yield p.relative_to(base).as_posix(), p.read_bytes()
    else:
        url = f"https://static.crates.io/crates/{pin.rsplit('-', 1)[0]}/{pin}.crate"
        with urllib.request.urlopen(url, timeout=60) as r:
            with tarfile.open(fileobj=io.BytesIO(r.read())) as archive:
                for item in archive:
                    if item.isfile():
                        yield item.name.split("/", 1)[1], archive.extractfile(item).read()


def inventory():
    for pin in pins:
        for path, data in files(pin):
            if not (path.startswith(("src/", "templates/", "mobile/")) or path == "build.rs"):
                continue
            if (pin.startswith(("cargo-mobile2", "tao-macros")) or path.startswith(("mobile/", "src/wkwebview/"))
                    or re.search(r"(^|/)(android|ios|mobile)([/._-]|$)", path)
                    or path.endswith((".swift", ".kt", ".rs")) and
                    re.search(rb'\b(android|ios|mobile|cargo_mobile2)\b', data)
                    or path == "src/inject_initialization_scripts.rs"
                    or path.startswith(("src/ipc/", "src/event/"))):
                yield pin + "/" + path


if __name__ == "__main__":
    expected = set(inventory())
    valid = set(re.findall(r"\b(?:[AIPRCKM]\d+[a-z]?|D[34])\b", (here / "PLAN.md").read_text()))
    counts = Counter()
    for row in (here / "owners.tsv").read_text().splitlines():
        owner, path = row.split("\t")
        if owner not in valid:
            raise SystemExit(f"unknown slice {owner}")
        counts[path] += 1
    bad = {p: counts[p] for p in expected | counts.keys() if p not in expected or counts[p] != 1}
    if bad:
        raise SystemExit(f"stale, missing or duplicate ownership {bad}")
    print(f"{len(expected)} files with exactly one owner")
