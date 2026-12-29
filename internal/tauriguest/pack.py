"""Pack verified Tauri plugin api-iife.js files from Cargo's extracted sources."""

import argparse
import gzip
import hashlib
import io
import json
from pathlib import Path
import re

HERE = Path(__file__).resolve().parent


def pack(sources: Path):
    plugins = {}
    for entry in (HERE / "testdata/releases.tsv").read_text().splitlines()[1:]:
        plugin, version, _, digest = entry.split("\t")
        if not re.fullmatch(r"[a-z-]+", plugin) or not re.fullmatch(r"2\.\d+\.\d+", version):
            raise ValueError(entry)
        path = sources / f"tauri-plugin-{plugin}-{version}" / "api-iife.js"
        data = path.read_bytes()
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError(f"wrong script digest for {path}")
        plugins.setdefault(plugin, {}).setdefault(data, []).append(version)

    output = HERE / "scripts"
    output.mkdir(exist_ok=True)
    for plugin, scripts in plugins.items():
        package = HERE.parent / "port" / ("tauriplugin" + plugin.replace("-", ""))
        current = (package / "api-iife.js").read_bytes()
        groups = [
            {"versions": versions, "script": data.decode("utf-8")}
            for data, versions in scripts.items() if data != current
        ]
        encoded = json.dumps(groups, ensure_ascii=False, separators=(",", ":")).encode()
        buf = io.BytesIO()
        with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0) as stream:
            stream.write(encoded)
        (output / (plugin + ".json.gz")).write_bytes(buf.getvalue())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sources", type=Path, help="Cargo registry/src/<index> directory")
    pack(parser.parse_args().sources)
