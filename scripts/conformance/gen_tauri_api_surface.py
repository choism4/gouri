#!/usr/bin/env python3
"""Generate the runtime API surface of @tauri-apps/api and the plugin guest-js
packages from an upstream checkout.

Usage:
  python3 -I scripts/conformance/gen_tauri_api_surface.py <tauri> <plugins-workspace> \
      > js/@gouri-apps/tauri-compat/conformance/tauri-api-surface.json

For every module the output lists each runtime export (type-only exports are
skipped) with its kind: "function", "class" (with instance methods, getters,
setters and static methods), "enum" (with member names) or "const". The
conformance test (surface.test.mjs) imports the matching compat module and
fails on any missing or kind-mismatched export.
"""

import json
import os
import re
import subprocess
import sys

API_MODULES = [
    "app", "core", "dpi", "event", "image", "menu", "mocks", "path", "tray",
    "webview", "webviewWindow", "window",
]


def strip_comments(src):
    out = []
    i, n = 0, len(src)
    while i < n:
        c = src[i]
        if src.startswith("//", i):
            j = src.find("\n", i)
            i = n if j < 0 else j
            continue
        if src.startswith("/*", i):
            j = src.find("*/", i + 2)
            i = n if j < 0 else j + 2
            continue
        if c in "'\"`":
            j = i + 1
            while j < n and src[j] != c:
                if src[j] == "\\":
                    j += 1
                j += 1
            out.append(src[i:j + 1])
            i = j + 1
            continue
        out.append(c)
        i += 1
    return "".join(out)


def match_brace(src, open_idx):
    depth = 0
    i = open_idx
    n = len(src)
    while i < n:
        c = src[i]
        if c in "'\"`":
            j = i + 1
            while j < n and src[j] != c:
                if src[j] == "\\":
                    j += 1
                j += 1
            i = j + 1
            continue
        if c == "{":
            depth += 1
        elif c == "}":
            depth -= 1
            if depth == 0:
                return i
        i += 1
    raise ValueError("unbalanced braces")


MEMBER_RE = re.compile(
    r"^\s*(?:(?:public|protected|readonly|override|declare|abstract)\s+)*"
    r"(static\s+)?(?:async\s+)?(get\s+|set\s+)?(\*\s*)?"
    r"(#?[A-Za-z_$][\w$]*|\[[^\]]+\])\s*(?:<[^>{}]*(?:<[^>]*>[^>{}]*)*>)?\s*\(")


def class_members(body):
    """Return (methods, getters, setters, statics) declared at depth 1."""
    methods, getters, setters, statics = set(), set(), set(), set()
    depth = 0
    line_start = 0
    i = 0
    n = len(body)
    while i < n:
        c = body[i]
        if c in "'\"`":
            j = i + 1
            while j < n and body[j] != c:
                if body[j] == "\\":
                    j += 1
                j += 1
            i = j + 1
            continue
        if c in "{(":
            if depth == 0 and c == "(":
                line = body[line_start:i + 1]
                m = MEMBER_RE.match(line)
                if m:
                    static, accessor, _gen, name = m.groups()
                    private = name.startswith("#") or name.startswith("[") or \
                        re.match(r"^\s*(private)\s", line) is not None
                    if not private and name != "constructor":
                        if static:
                            statics.add(name)
                        elif accessor and accessor.strip() == "get":
                            getters.add(name)
                        elif accessor and accessor.strip() == "set":
                            setters.add(name)
                        else:
                            methods.add(name)
            depth += 1
        elif c in "})":
            depth -= 1
            if depth == 0:
                line_start = i + 1
        elif c in ";\n" and depth == 0:
            line_start = i + 1
        i += 1
    return methods, getters, setters, statics


def parse_module(path, resolve):
    src = strip_comments(open(path, encoding="utf-8").read())
    decls = {}
    # class declarations (exported or not)
    for m in re.finditer(r"(?m)^(export\s+(?:default\s+)?)?(?:declare\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)[^{]*\{", src):
        name = m.group(2)
        end = match_brace(src, m.end() - 1)
        methods, getters, setters, statics = class_members(src[m.end():end])
        decls[name] = {
            "kind": "class",
            "methods": sorted(methods),
            "getters": sorted(getters),
            "setters": sorted(setters),
            "static": sorted(statics),
        }
    # enums
    for m in re.finditer(r"(?m)^(export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][\w$]*)\s*\{", src):
        end = match_brace(src, m.end() - 1)
        members = [x.split("=")[0].strip().strip("'\"") for x in src[m.end():end].split(",")]
        decls[m.group(2)] = {"kind": "enum", "members": sorted(x for x in members if x)}
    # functions
    for m in re.finditer(r"(?m)^(export\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][\w$]*)", src):
        decls.setdefault(m.group(2), {"kind": "function"})
    # consts
    for m in re.finditer(r"(?m)^(export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)", src):
        decls.setdefault(m.group(2), {"kind": "const"})

    exports = {}
    for m in re.finditer(r"(?m)^export\s+(?:async\s+)?(?:declare\s+)?(?:abstract\s+)?(class|function|enum|const|let|var)\s*\*?\s*([A-Za-z_$][\w$]*)", src):
        name = m.group(2)
        if name in decls:
            exports[name] = decls[name]
    for m in re.finditer(r"(?m)^export\s+default\s+(?:(?:abstract\s+)?class|(?:async\s+)?function)\s*\*?\s*([A-Za-z_$][\w$]*)", src):
        exports["default"] = decls[m.group(1)]
    m = re.search(r"(?m)^export\s+default\s+([A-Za-z_$][\w$]*)\s*;?\s*$", src)
    if m and m.group(1) in decls:
        exports["default"] = decls[m.group(1)]
    for m in re.finditer(r"(?ms)^export\s+(type\s+)?\{([^}]*)\}(\s*from\s*['\"]([^'\"]+)['\"])?", src):
        if m.group(1):
            continue
        source = m.group(4)
        other = resolve(path, source) if source else None
        for item in m.group(2).split(","):
            item = item.strip()
            if not item or item.startswith("type "):
                continue
            parts = [p.strip() for p in item.split(" as ")]
            local, exported = parts[0], parts[-1]
            if other is not None:
                if local in other:
                    exports[exported] = other[local]
            elif local in decls:
                exports[exported] = decls[local]
            elif re.search(r"(?m)^import\s+\*\s+as\s+" + re.escape(local) + r"\s+from", src):
                exports[exported] = {"kind": "namespace"}
    for m in re.finditer(r"(?m)^export\s+\*\s+from\s*['\"]([^'\"]+)['\"]", src):
        other = resolve(path, m.group(1))
        if other:
            exports.update(other)
    return exports


def make_resolver():
    cache = {}

    def resolve(from_path, spec):
        if not spec.startswith("."):
            return None
        base = os.path.normpath(os.path.join(os.path.dirname(from_path), spec))
        for cand in (base + ".ts", os.path.join(base, "index.ts")):
            if os.path.isfile(cand):
                if cand not in cache:
                    cache[cand] = {}
                    cache[cand] = parse_module(cand, resolve)
                return cache[cand]
        return None

    return resolve


def main():
    if len(sys.argv) != 3:
        sys.stderr.write(__doc__)
        return 2
    tauri, pw = sys.argv[1], sys.argv[2]
    resolve = make_resolver()
    out = {"modules": {}, "upstream": {}}
    for key, repo in (("tauri", tauri), ("plugins-workspace", pw)):
        out["upstream"][key] = subprocess.run(
            ["git", "-C", repo, "rev-parse", "HEAD"], check=True,
            capture_output=True, text=True).stdout.strip()
    api_src = os.path.join(tauri, "packages", "api", "src")
    for mod in API_MODULES:
        out["modules"]["@tauri-apps/api/" + mod] = parse_module(os.path.join(api_src, mod + ".ts"), resolve)
    out["modules"]["@tauri-apps/api"] = parse_module(os.path.join(api_src, "index.ts"), resolve)
    plugins_dir = os.path.join(pw, "plugins")
    for plugin in sorted(os.listdir(plugins_dir)):
        idx = os.path.join(plugins_dir, plugin, "guest-js", "index.ts")
        if os.path.isfile(idx):
            out["modules"]["@tauri-apps/plugin-" + plugin] = parse_module(idx, resolve)
    for mod in out["modules"].values():
        for name in list(mod):
            mod[name] = dict(mod[name])
    json.dump(out, sys.stdout, indent=1, sort_keys=True)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
