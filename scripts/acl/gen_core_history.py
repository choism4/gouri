"""Record Tauri's core command names and defaults for pkg/ipc tests.

Pass a Tauri checkout with the release tags and redirect stdout to
pkg/ipc/testdata/core-permissions.json. Read only crates/tauri/build.rs.
"""

import json
import re
import subprocess
import sys


def manifests(versions):
    def entries(source):
        table = source.split("const PLUGINS", 1)[1].split("];", 1)[0]
        table = re.sub(r"//[^\n]*", "", table)
        groups = re.findall(r'\(\s*"core:([\w-]+)",\s*&\[(.*?)\],?\s*\)', table, re.S)
        command = r'\(\s*"(\w+)",\s*(true|false)\s*\)'
        result = {
            f"plugin:{group}|{cmd}": value == "true"
            for group, body in groups
            for cmd, value in re.findall(command, body)
        }
        if len(groups) != 9 or not result or len(result) != len(re.findall(command, table)):
            raise ValueError("unexpected PLUGINS structure")
        return result

    # Through 2.13.1, minors only added commands. Make any future change
    # to an existing default, including one in a patch release, explicit.
    prev, additions = {}, {}
    for version, source in sorted(versions):
        current = entries(source)
        if not prev.items() <= current.items():
            raise ValueError(f"removed or changed a command in {version}")
        diff = {k: current[k] for k in sorted(current.keys() - prev.keys())}
        if diff:
            if version[2] != 0:
                raise ValueError(f"command added in patch release {version}")
            additions[str(version[1])] = diff
        prev = current
    if len(prev) != 172:
        raise ValueError("incomplete core command history")
    return additions


def release_sources(repo):
    def git(*args):
        return subprocess.check_output(["git", "-C", repo, *args], text=True)

    tags = git("tag", "--list", "tauri-v2.*").splitlines()
    count = 0
    for tag in tags:
        if not re.fullmatch(r"tauri-v2\.\d+\.\d+", tag):
            continue
        version = tuple(map(int, tag.removeprefix("tauri-v").split(".")))
        if version <= (2, 13, 1):
            yield version, git("show", tag + ":crates/tauri/build.rs")
            count += 1
    if count != 58:
        raise ValueError(f"expected all 58 stable releases through 2.13.1, found {count}")


if __name__ == "__main__":
    print(json.dumps(manifests(release_sources(sys.argv[1])), indent=2))
