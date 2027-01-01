#!/usr/bin/env python3
"""Headless Technical SEO & GEO validator for Gouri's GitHub Pages docs/ hub.

Uses Python 3 standard library only. Verifies:
- Required crawlability & AI indexing assets (robots.txt, sitemap.xml, llms.txt, llms-full.txt, seo.css)
- Bidirectional sitemap.xml <-> HTML canonical URL alignment
- HTML structure (balanced tags, expected <html lang>, single <h1>)
- Unique <title> (<= 65 chars) and unique <meta name="description"> (120-160 chars)
- Canonical, Open Graph, and Twitter Card metadata
- Valid JSON-LD in every <script type="application/ld+json">
- All relative internal href/src targets resolve to existing files under docs/
- Zero local absolute paths or forbidden vendor/domain tokens across docs/
"""

from __future__ import annotations

import json
import re
import sys
import xml.etree.ElementTree as ET
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import urlsplit

BASE_URL = "https://choism4.github.io/gouri/"
REPO_ROOT = Path(__file__).resolve().parent.parent
DOCS_DIR = REPO_ROOT / "docs"

REQUIRED_FILES = [
    DOCS_DIR / "robots.txt",
    DOCS_DIR / "sitemap.xml",
    DOCS_DIR / "llms.txt",
    DOCS_DIR / "llms-full.txt",
    DOCS_DIR / "seo.css",
]

VOID_ELEMENTS = {
    "area",
    "base",
    "br",
    "col",
    "embed",
    "hr",
    "img",
    "input",
    "link",
    "meta",
    "param",
    "source",
    "track",
    "wbr",
}

SVG_TAGS = {
    "svg",
    "g",
    "path",
    "rect",
    "circle",
    "ellipse",
    "line",
    "polyline",
    "polygon",
    "text",
    "tspan",
    "defs",
    "lineargradient",
    "radialgradient",
    "stop",
    "title",
    "desc",
    "use",
}

FORBIDDEN_PATTERNS = [
    (re.compile(r"(/Users/|/home/|C:\\Users\\)"), "absolute local home path"),
    (
        re.compile(
            r"(?i)(?:^|[^a-z0-9_])(gemini(?:-[a-z0-9._-]+)?|hydrogen|antigravity|orca)(?:[^a-z0-9_]|$)"
        ),
        "forbidden vendor/harness identifier",
    ),
    (
        re.compile(
            r"(?i)(?:^|[^a-z0-9_])(wgsl|bgra|projectsession|nle|video-editor|project-hub|timeline|studio)(?:[^a-z0-9_]|$)"
        ),
        "forbidden domain-overfitting term",
    ),
]


class DocHTMLParser(HTMLParser):
    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.html_lang: str | None = None
        self.h1_count: int = 0
        self.title: str = ""
        self._in_title: bool = False
        self._in_jsonld: bool = False
        self._jsonld_buf: list[str] = []
        self.jsonld_blocks: list[str] = []
        self.meta_name: dict[str, str] = {}
        self.meta_prop: dict[str, str] = {}
        self.canonical: str | None = None
        self.alt_llms: bool = False
        self.refs: list[tuple[str, str]] = []
        self._stack: list[str] = []
        self._svg_depth: int = 0
        self.tag_errors: list[str] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        t = tag.lower()
        attr_map = {k.lower(): (v or "") for k, v in attrs}

        if t == "svg":
            self._svg_depth += 1
        if t not in VOID_ELEMENTS and self._svg_depth == 0:
            self._stack.append(t)

        if t == "html":
            self.html_lang = attr_map.get("lang")
        elif t == "h1":
            self.h1_count += 1
        elif t == "title" and self._svg_depth == 0:
            self._in_title = True
        elif t == "meta":
            content = attr_map.get("content", "")
            if "name" in attr_map:
                self.meta_name[attr_map["name"].lower()] = content
            if "property" in attr_map:
                self.meta_prop[attr_map["property"].lower()] = content
        elif t == "link":
            rel = attr_map.get("rel", "").lower().split()
            href = attr_map.get("href", "")
            if "canonical" in rel and href:
                self.canonical = href
            if "alternate" in rel and attr_map.get("type", "").lower() == "text/plain" and "llms.txt" in href:
                self.alt_llms = True
            if href and "canonical" not in rel and "preconnect" not in rel:
                self.refs.append(("href", href))
        elif t == "script":
            stype = attr_map.get("type", "").lower().strip()
            if stype == "application/ld+json":
                self._in_jsonld = True
                self._jsonld_buf = []
            src = attr_map.get("src", "")
            if src:
                self.refs.append(("src", src))
        else:
            if "href" in attr_map and attr_map["href"]:
                self.refs.append(("href", attr_map["href"]))
            if "src" in attr_map and attr_map["src"]:
                self.refs.append(("src", attr_map["src"]))

    def handle_startendtag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        t = tag.lower()
        attr_map = {k.lower(): (v or "") for k, v in attrs}
        if t == "meta":
            content = attr_map.get("content", "")
            if "name" in attr_map:
                self.meta_name[attr_map["name"].lower()] = content
            if "property" in attr_map:
                self.meta_prop[attr_map["property"].lower()] = content
        elif t == "link":
            rel = attr_map.get("rel", "").lower().split()
            href = attr_map.get("href", "")
            if "canonical" in rel and href:
                self.canonical = href
            if "alternate" in rel and attr_map.get("type", "").lower() == "text/plain" and "llms.txt" in href:
                self.alt_llms = True
            if href and "canonical" not in rel and "preconnect" not in rel:
                self.refs.append(("href", href))
        else:
            if "href" in attr_map and attr_map["href"]:
                self.refs.append(("href", attr_map["href"]))
            if "src" in attr_map and attr_map["src"]:
                self.refs.append(("src", attr_map["src"]))

    def handle_endtag(self, tag: str) -> None:
        t = tag.lower()
        if t == "title" and self._svg_depth == 0:
            self._in_title = False
        elif t == "script" and self._in_jsonld:
            self._in_jsonld = False
            self.jsonld_blocks.append("".join(self._jsonld_buf).strip())
            self._jsonld_buf = []

        if t == "svg":
            if self._svg_depth > 0:
                self._svg_depth -= 1
            return

        if t in VOID_ELEMENTS or self._svg_depth > 0:
            return

        if not self._stack:
            self.tag_errors.append(f"unexpected closing </{t}>")
            return
        if self._stack[-1] == t:
            self._stack.pop()
        elif t in self._stack:
            idx = len(self._stack) - 1 - self._stack[::-1].index(t)
            unclosed = self._stack[idx + 1 :]
            self.tag_errors.append(f"mismatched </{t}> with unclosed {unclosed}")
            del self._stack[idx:]
        else:
            self.tag_errors.append(f"stray closing </{t}>")

    def handle_data(self, data: str) -> None:
        if self._in_title:
            self.title += data
        if self._in_jsonld:
            self._jsonld_buf.append(data)

    def finalize(self) -> None:
        if self._stack:
            self.tag_errors.append(f"unclosed tags at EOF: {self._stack}")


def check_forbidden_text(path: Path, text: str, errors: list[str]) -> None:
    rel = path.relative_to(REPO_ROOT)
    for lineno, line in enumerate(text.splitlines(), start=1):
        for pat, desc in FORBIDDEN_PATTERNS:
            m = pat.search(line)
            if m:
                errors.append(f"{rel}:{lineno}: {desc} ({m.group(0).strip()!r})")


def resolve_internal_ref(html_file: Path, raw_ref: str) -> Path | None:
    ref = raw_ref.strip()
    if not ref or ref.startswith("#"):
        return None
    lower = ref.lower()
    if lower.startswith(("http://", "https://", "mailto:", "javascript:", "data:", "tel:")):
        return None

    parsed = urlsplit(ref)
    target_path = parsed.path
    if not target_path:
        return None

    if target_path.startswith("/"):
        candidate = (DOCS_DIR / target_path.lstrip("/")).resolve()
    else:
        candidate = (html_file.parent / target_path).resolve()

    if candidate.is_dir():
        candidate = candidate / "index.html"
    return candidate


def loc_to_html_path(loc: str) -> Path | None:
    if not loc.startswith(BASE_URL):
        return None
    rel = loc[len(BASE_URL) :].lstrip("/")
    if not rel:
        return DOCS_DIR / "index.html"
    if rel.endswith("/"):
        return DOCS_DIR / rel / "index.html"
    p = DOCS_DIR / rel
    if p.is_dir():
        return p / "index.html"
    return p


def main() -> int:
    errors: list[str] = []

    # 1. Check required files exist and are non-empty.
    for req in REQUIRED_FILES:
        if not req.is_file():
            errors.append(f"missing required file: {req.relative_to(REPO_ROOT)}")
        elif req.stat().st_size == 0:
            errors.append(f"required file is empty: {req.relative_to(REPO_ROOT)}")
        else:
            check_forbidden_text(req, req.read_text(encoding="utf-8"), errors)

    # 2. Parse sitemap.xml.
    sitemap_path = DOCS_DIR / "sitemap.xml"
    sitemap_locs: dict[Path, str] = {}
    if sitemap_path.is_file():
        try:
            tree = ET.parse(sitemap_path)
            root = tree.getroot()
            ns = {"sm": "http://www.sitemaps.org/schemas/sitemap/0.9"}
            loc_elems = root.findall("sm:url/sm:loc", ns)
            if not loc_elems:
                errors.append("docs/sitemap.xml: contains no <url><loc> entries")
            for elem in loc_elems:
                loc = (elem.text or "").strip()
                mapped = loc_to_html_path(loc)
                if mapped is None:
                    errors.append(f"docs/sitemap.xml: <loc> outside {BASE_URL}: {loc}")
                    continue
                if not mapped.is_file():
                    errors.append(
                        f"docs/sitemap.xml: <loc> {loc} does not map to an existing file ({mapped.relative_to(REPO_ROOT)})"
                    )
                    continue
                sitemap_locs[mapped.resolve()] = loc
        except ET.ParseError as exc:
            errors.append(f"docs/sitemap.xml: XML parse error: {exc}")

    # 3. Validate robots.txt references sitemap.xml and llms.txt.
    robots_path = DOCS_DIR / "robots.txt"
    if robots_path.is_file():
        robots_txt = robots_path.read_text(encoding="utf-8")
        if f"Sitemap: {BASE_URL}sitemap.xml" not in robots_txt:
            errors.append("docs/robots.txt: missing Sitemap declaration for sitemap.xml")
        if f"{BASE_URL}llms.txt" not in robots_txt:
            errors.append("docs/robots.txt: missing reference to llms.txt")

    # 4. Validate every HTML file under docs/.
    html_files = sorted(DOCS_DIR.rglob("*.html"))
    if not html_files:
        errors.append("no HTML files found under docs/")

    seen_titles: dict[str, Path] = {}
    seen_descs: dict[str, Path] = {}

    for html_file in html_files:
        rel = html_file.relative_to(REPO_ROOT)
        content = html_file.read_text(encoding="utf-8")
        check_forbidden_text(html_file, content, errors)

        parser = DocHTMLParser()
        try:
            parser.feed(content)
            parser.close()
            parser.finalize()
        except Exception as exc:  # pragma: no cover
            errors.append(f"{rel}: HTML parse exception: {exc}")
            continue

        for err in parser.tag_errors:
            errors.append(f"{rel}: {err}")

        expected_lang = "ko" if rel.as_posix() == "docs/ko/index.html" else "en"
        if parser.html_lang != expected_lang:
            errors.append(
                f'{rel}: expected <html lang="{expected_lang}">, got {parser.html_lang!r}'
            )

        if parser.h1_count != 1:
            errors.append(f"{rel}: expected exactly 1 <h1>, found {parser.h1_count}")

        title = re.sub(r"\s+", " ", parser.title).strip()
        if not title:
            errors.append(f"{rel}: missing <title>")
        else:
            if len(title) > 65:
                errors.append(f"{rel}: <title> length {len(title)} exceeds 65 chars ({title!r})")
            if title in seen_titles:
                errors.append(
                    f"{rel}: duplicate <title> also used in {seen_titles[title].relative_to(REPO_ROOT)}"
                )
            else:
                seen_titles[title] = html_file

        desc = re.sub(r"\s+", " ", parser.meta_name.get("description", "")).strip()
        if not desc:
            errors.append(f'{rel}: missing <meta name="description">')
        else:
            if not (120 <= len(desc) <= 160):
                errors.append(
                    f"{rel}: meta description length {len(desc)} outside 120-160 chars ({desc!r})"
                )
            if desc in seen_descs:
                errors.append(
                    f"{rel}: duplicate meta description also used in {seen_descs[desc].relative_to(REPO_ROOT)}"
                )
            else:
                seen_descs[desc] = html_file

        if not parser.canonical:
            errors.append(f"{rel}: missing <link rel=\"canonical\">")
        else:
            resolved_html = html_file.resolve()
            if resolved_html in sitemap_locs:
                if sitemap_locs[resolved_html] != parser.canonical:
                    errors.append(
                        f"{rel}: canonical {parser.canonical!r} != sitemap <loc> {sitemap_locs[resolved_html]!r}"
                    )
            else:
                errors.append(f"{rel}: missing from docs/sitemap.xml")

        for og_key in ("og:title", "og:description", "og:image"):
            if not parser.meta_prop.get(og_key):
                errors.append(f'{rel}: missing <meta property="{og_key}">')

        if not parser.meta_name.get("twitter:card"):
            errors.append(f'{rel}: missing <meta name="twitter:card">')

        if not parser.alt_llms:
            errors.append(f'{rel}: missing <link rel="alternate" type="text/plain" ... llms.txt>')

        if not parser.jsonld_blocks:
            errors.append(f'{rel}: missing <script type="application/ld+json">')
        for idx, block in enumerate(parser.jsonld_blocks, start=1):
            try:
                parsed_ld = json.loads(block)
                if not isinstance(parsed_ld, (dict, list)):
                    errors.append(f"{rel}: JSON-LD block #{idx} is not a JSON object or array")
            except json.JSONDecodeError as exc:
                errors.append(f"{rel}: invalid JSON-LD block #{idx}: {exc}")

        for attr_name, raw_ref in parser.refs:
            resolved = resolve_internal_ref(html_file, raw_ref)
            if resolved is None:
                continue
            try:
                resolved.relative_to(DOCS_DIR.resolve())
            except ValueError:
                errors.append(
                    f"{rel}: internal {attr_name}={raw_ref!r} escapes docs/ ({resolved})"
                )
                continue
            if not resolved.is_file():
                errors.append(
                    f"{rel}: broken internal {attr_name}={raw_ref!r} -> {resolved.relative_to(REPO_ROOT)}"
                )

    # Every .gouri/tauri-compat/<file> named in docs/ or README*.md must exist
    # in the embedded compat assets written by `gouri migrate`.
    compat_dir = REPO_ROOT / "pkg" / "migrate" / "compat_assets"
    doc_sources = sorted(DOCS_DIR.rglob("*")) + sorted(REPO_ROOT.glob("README*.md"))
    compat_checked = check_compat_refs(doc_sources, compat_dir, errors)
    verify_compat_ref_rule(compat_dir, errors)

    if errors:
        print(f"FAIL: verify_seo_geo.py found {len(errors)} error(s):", file=sys.stderr)
        for err in errors:
            print(f"  - {err}", file=sys.stderr)
        return 1

    print(
        f"PASS: verify_seo_geo.py verified {len(html_files)} HTML pages, "
        f"{len(sitemap_locs)} sitemap URLs, {compat_checked} compat asset ref(s), "
        f"and {len(REQUIRED_FILES)} crawl/AI assets with 0 errors."
    )
    return 0


COMPAT_REF_RE = re.compile(r"\.gouri/tauri-compat/([A-Za-z0-9._/\-*]+)")


def check_compat_text(label: str, text: str, compat_dir: Path, errors: list[str]) -> int:
    checked = 0
    for match in COMPAT_REF_RE.finditer(text):
        target = match.group(1)
        if not target or target.endswith("/") or "*" in target:
            continue
        checked += 1
        if not (compat_dir / target).is_file():
            errors.append(
                f"{label}: .gouri/tauri-compat/{target} does not exist in pkg/migrate/compat_assets/"
            )
    return checked


def check_compat_refs(doc_sources: list[Path], compat_dir: Path, errors: list[str]) -> int:
    checked = 0
    for src_path in doc_sources:
        if not src_path.is_file() or src_path.suffix.lower() not in {".html", ".md", ".txt"}:
            continue
        text = src_path.read_text(encoding="utf-8", errors="replace")
        rel = src_path.relative_to(REPO_ROOT)
        checked += check_compat_text(str(rel), text, compat_dir, errors)
    return checked


def verify_compat_ref_rule(compat_dir: Path, errors: list[str]) -> None:
    good_errors: list[str] = []
    if check_compat_text("self-test-ok", ".gouri/tauri-compat/core.js", compat_dir, good_errors) != 1 or good_errors:
        errors.append(f"verify_compat_ref_rule: expected core.js to pass, got {good_errors}")
    bad_errors: list[str] = []
    if check_compat_text("self-test-bad", ".gouri/tauri-compat/does-not-exist.js", compat_dir, bad_errors) != 1 or len(bad_errors) != 1:
        errors.append(f"verify_compat_ref_rule: expected missing file to fail once, got {bad_errors}")


if __name__ == "__main__":
    raise SystemExit(main())
