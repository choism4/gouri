#!/usr/bin/env python3
"""Local HTTP/WS/Updater server, runner, disk checker, strict comparator, and
self-test for scripts/first_plugins.sh. Standard library only.
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import pathlib
import signal
import socket
import sqlite3
import struct
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any


def ws_frame_read(sock: socket.socket) -> tuple[int, bytes] | None:
    def recv_n(n: int) -> bytes | None:
        buf = bytearray()
        while len(buf) < n:
            c = sock.recv(n - len(buf))
            if not c:
                return None
            buf.extend(c)
        return bytes(buf)

    h = recv_n(2)
    if not h:
        return None
    op, masked, ln = h[0] & 0x0F, (h[1] & 0x80) != 0, h[1] & 0x7F
    if ln == 126:
        ext = recv_n(2)
        if not ext:
            return None
        ln = struct.unpack("!H", ext)[0]
    elif ln == 127:
        ext = recv_n(8)
        if not ext:
            return None
        ln = struct.unpack("!Q", ext)[0]
    mask = recv_n(4) if masked else b""
    if masked and mask is None:
        return None
    data = recv_n(ln)
    if data is None:
        return None
    if masked:
        data = bytes(b ^ mask[i % 4] for i, b in enumerate(data))
    return op, data


def ws_frame_send(sock: socket.socket, op: int, data: bytes) -> None:
    h = bytearray([0x80 | op])
    n = len(data)
    if n < 126:
        h.append(n)
    elif n < 65536:
        h.extend([126])
        h.extend(struct.pack("!H", n))
    else:
        h.extend([127])
        h.extend(struct.pack("!Q", n))
    sock.sendall(bytes(h) + data)


class State:
    def __init__(self) -> None:
        self.lock = threading.Lock()
        self.done = threading.Event()
        self.report: dict[str, Any] | None = None
        self.upload = b""
        self.ws_msgs: list[str] = []
        self.reqs: list[str] = []


def make_handler(st: State):
    class H(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, fmt: str, *a: Any) -> None:
            return

        def _cors(self) -> None:
            self.send_header("Access-Control-Allow-Origin", "*")
            self.send_header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, OPTIONS")
            self.send_header("Access-Control-Allow-Headers", "*")

        def _json(self, code: int, obj: Any) -> None:
            b = json.dumps(obj).encode("utf-8")
            self.send_response(code)
            self._cors()
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(b)))
            self.end_headers()
            self.wfile.write(b)

        def do_OPTIONS(self) -> None:
            self.send_response(204)
            self._cors()
            self.send_header("Content-Length", "0")
            self.end_headers()

        def do_GET(self) -> None:
            path = self.path.split("?", 1)[0]
            with st.lock:
                st.reqs.append(f"GET {path}")
            if path == "/ws":
                key = self.headers.get("Sec-WebSocket-Key")
                if not key:
                    return self._json(400, {"error": "missing key"})
                acc = base64.b64encode(hashlib.sha1((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()).decode()
                self.send_response(101, "Switching Protocols")
                self.send_header("Upgrade", "websocket")
                self.send_header("Connection", "Upgrade")
                self.send_header("Sec-WebSocket-Accept", acc)
                self.end_headers()
                self.connection.settimeout(10.0)
                try:
                    while (fr := ws_frame_read(self.connection)) is not None:
                        op, pl = fr
                        if op == 0x8:
                            ws_frame_send(self.connection, 0x8, pl)
                            break
                        if op == 0x9:
                            ws_frame_send(self.connection, 0xA, pl)
                        elif op == 0x1:
                            txt = pl.decode("utf-8", "replace")
                            with st.lock:
                                st.ws_msgs.append(txt)
                            ws_frame_send(self.connection, 0x1, ("echo:" + txt).encode())
                        elif op == 0x2:
                            ws_frame_send(self.connection, 0x2, pl)
                except Exception:
                    pass
                self.close_connection = True
                return
            if path == "/updater/check":
                self.send_response(204)
                self._cors()
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            if path == "/http/get":
                return self._json(200, {"ok": True, "method": "GET", "echoHeader": self.headers.get("X-Probe-Header", ""), "query": self.path.split("?", 1)[1] if "?" in self.path else ""})
            if path == "/upload/down":
                b = b"first-plugins-download-payload-2027"
                self.send_response(200)
                self._cors()
                self.send_header("Content-Type", "text/plain")
                self.send_header("Content-Length", str(len(b)))
                self.end_headers()
                self.wfile.write(b)
                return
            self._json(404, {"error": f"not found: {path}"})

        def _body(self, method: str) -> None:
            path = self.path.split("?", 1)[0]
            ln = int(self.headers.get("Content-Length", "0") or "0")
            body = self.rfile.read(ln) if ln > 0 else b""
            with st.lock:
                st.reqs.append(f"{method} {path}")
            if path == "/__report":
                try:
                    parsed = json.loads(body.decode("utf-8"))
                except Exception as e:
                    return self._json(400, {"error": str(e)})
                with st.lock:
                    st.report = parsed
                self._json(200, {"received": True})
                st.done.set()
                return
            if path == "/http/post":
                return self._json(200, {"ok": True, "method": method, "contentType": self.headers.get("Content-Type", ""), "body": body.decode("utf-8", "replace")})
            if path == "/upload/up":
                with st.lock:
                    st.upload = body
                return self._json(200, {"ok": True, "method": method, "bytes": len(body), "text": body.decode("utf-8", "replace")})
            self._json(404, {"error": f"not found: {path}"})

        def do_POST(self) -> None:
            self._body("POST")

        def do_PUT(self) -> None:
            self._body("PUT")

    return H


def kill_pg(p: subprocess.Popen[bytes]) -> None:
    if p.poll() is not None:
        return
    if os.name != "nt":
        for sig in (signal.SIGTERM, signal.SIGKILL):
            try:
                os.killpg(p.pid, sig)
            except ProcessLookupError:
                return
            try:
                p.wait(timeout=3)
                return
            except subprocess.TimeoutExpired:
                pass
    else:
        p.terminate()
        try:
            p.wait(timeout=3)
        except subprocess.TimeoutExpired:
            p.kill()


def verify_effects(report: dict[str, Any], st: State) -> dict[str, Any]:
    paths = report.get("paths") or {}
    out: dict[str, Any] = {}

    def chk(name: str, pstr: str | None, needle: str) -> None:
        if not pstr or not pathlib.Path(pstr).is_file():
            out[name] = {"ok": False, "error": f"missing: {pstr}"}
            return
        txt = pathlib.Path(pstr).read_bytes().decode("utf-8", "replace")
        out[name] = {"ok": needle in txt, "path": pstr} if needle in txt else {"ok": False, "error": f"{needle!r} not in {pstr}"}

    chk("fs_file", paths.get("fsFile"), "hello-from-first-plugins")
    chk("store_file", paths.get("storeFile"), "stored-value-42")
    chk("upload_download_file", paths.get("downloadFile"), "first-plugins-download-payload-2027")
    chk("log_file", paths.get("logFile"), "FIRST_PLUGINS_LOG_MARKER")

    dbs = [p for p in (paths.get("sqlDbFile"), paths.get("sqlDbDataFile")) if p]
    dbf = next((p for p in dbs if pathlib.Path(p).is_file()), None)
    if dbf:
        try:
            con = sqlite3.connect(dbf)
            rows = con.execute("SELECT name FROM probe_items ORDER BY id").fetchall()
            con.close()
            out["sql_db_file"] = {"ok": rows == [("alpha",)], "rows": rows}
        except Exception as e:
            out["sql_db_file"] = {"ok": False, "error": str(e)}
    else:
        out["sql_db_file"] = {"ok": False, "error": f"missing in {dbs}"}

    ws_cands = [p for p in (paths.get("windowStateFile"), paths.get("windowStateDataFile")) if p]
    wsf = next((p for p in ws_cands if pathlib.Path(p).is_file()), None)
    out["window_state_file"] = {"ok": wsf is not None, "path": wsf or str(ws_cands)}

    with st.lock:
        out["server_upload_received"] = {"ok": b"hello-from-first-plugins" in st.upload}
        out["server_ws_received"] = {"ok": "ws-ping-123" in st.ws_msgs}
        out["server_updater_hit"] = {"ok": any("/updater/check" in r for r in st.reqs)}
    return out


def compare_results(
    t: dict[str, Any],
    g: dict[str, Any],
    td: dict[str, Any],
    gd: dict[str, Any],
    expected_calls: list[str],
    known: dict[str, Any],
    os_label: str,
) -> tuple[str, list[str]]:
    errors: list[str] = []
    for name, res in (("tauri", t), ("gouri", g)):
        if res.get("error"):
            errors.append(f"{name} baseline error: {res['error']}")
        if not (res.get("calls") or []):
            errors.append(f"{name} baseline has no recorded calls")

    tm = {f"{c['plugin']}.{c['call']}": c for c in (t.get("calls") or [])}
    gm = {f"{c['plugin']}.{c['call']}": c for c in (g.get("calls") or [])}
    keys = list(dict.fromkeys(list(expected_calls) + list(tm) + list(gm)))

    for k in expected_calls:
        if k not in tm:
            errors.append(f"expected call missing from tauri: {k}")
        if k not in gm:
            errors.append(f"expected call missing from gouri: {k}")

    def fmt(c: dict[str, Any] | None) -> str:
        if c is None:
            return "MISSING"
        if c.get("ok"):
            v = json.dumps(c.get("value"), ensure_ascii=False)
            return f"OK `{v[:48] + ('...' if len(v) > 48 else '')}`"
        e = str(c.get("error", "")).replace("\n", " ").replace("|", "/")
        return f"ERR `{e[:56] + ('...' if len(e) > 56 else '')}`"

    lines = [
        f"## Official Plugins Comparison ({os_label})",
        "",
        "| Plugin | Call | Tauri | Gouri | Status |",
        "| --- | --- | --- | --- | --- |",
    ]
    cur_os = os_label.split("/", 1)[0]
    active_known = {
        k: v for k, v in known.items()
        if cur_os in (v.get("os") or []) and (k in expected_calls or k in tm or k in gm)
    }
    for k in keys:
        p, c = k.split(".", 1)
        tc, gc = tm.get(k), gm.get(k)
        status = ""
        if tc is None or gc is None:
            status = "MISSING"
            if k not in expected_calls:
                errors.append(f"call missing from one runtime: {k}")
        else:
            tok, gok = bool(tc.get("ok")), bool(gc.get("ok"))
            terr, gerr = str(tc.get("error", "")), str(gc.get("error", ""))
            entry = active_known.get(k)
            if entry is not None:
                if "tauri_error" in entry:
                    want_t, want_g = entry["tauri_error"], entry["gouri_error"]
                    if not tok and not gok and terr == want_t and gerr == want_g:
                        status = "known"
                    elif tok and gok:
                        status = "STALE"
                        errors.append(f"stale known exception (now passes): {k}")
                    else:
                        status = "FAIL"
                        errors.append(
                            f"known exception mismatch on {k}: want tauri_err={want_t!r} gouri_err={want_g!r}, got tauri={tc} gouri={gc}"
                        )
                else:
                    want_g = entry["gouri_error"]
                    if tok and not gok and gerr == want_g:
                        status = "known"
                    elif tok and gok:
                        status = "STALE"
                        errors.append(f"stale known exception (no longer differs): {k}")
                    else:
                        status = "FAIL"
                        errors.append(
                            f"known exception mismatch on {k}: want tauri_ok=True gouri_err={want_g!r}, got tauri={tc} gouri={gc}"
                        )
            elif not tok:
                status = "FAIL"
                errors.append(f"unexpected tauri error on {k}: tauri={tc} gouri={gc}")
            elif not gok:
                status = "FAIL"
                errors.append(f"call mismatch on {k}: tauri={tc} gouri={gc}")
            elif tc.get("value") != gc.get("value"):
                status = "FAIL"
                errors.append(f"value mismatch on {k}: tauri={tc} gouri={gc}")
        lines.append(f"| `{p}` | `{c}` | {fmt(tc)} | {fmt(gc)} | {status} |")

    lines.extend(["", f"### Disk & Server Effect Checks ({os_label})", "", "| Check | Tauri | Gouri | Status |", "| --- | --- | --- | --- |"])
    for k in list(dict.fromkeys(list(td) + list(gd))):
        tv, gv = td.get(k) or {}, gd.get(k) or {}
        tok, gok = bool(tv.get("ok")), bool(gv.get("ok"))
        st_txt = ""
        if not tok or not gok:
            st_txt = "FAIL"
            errors.append(f"effect check failed on {k}: tauri={tv} gouri={gv}")
        lines.append(f"| `{k}` | {'OK' if tok else 'FAIL'} | {'OK' if gok else 'FAIL'} | {st_txt} |")

    if errors:
        lines.extend(["", "### Failures", ""])
        lines.extend(f"- {e}" for e in errors)
    else:
        lines.extend(["", f"PASS: {len(keys)} calls, {len(active_known)} known exception(s), 0 unexpected diffs."])
    return "\n".join(lines) + "\n", errors


def cmd_run(args: list[str]) -> int:
    app_args: list[str] = []
    if "--" in args:
        i = args.index("--")
        app_args, args = args[i + 1 :], args[:i]
    ap = argparse.ArgumentParser()
    ap.add_argument("--app", required=True)
    ap.add_argument("--binary", required=True)
    ap.add_argument("--port", type=int, required=True)
    ap.add_argument("--out-dir", required=True)
    ap.add_argument("--timeout", type=float, default=90.0)
    opts = ap.parse_args(args)

    out_dir = pathlib.Path(opts.out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)
    st = State()
    srv = ThreadingHTTPServer(("127.0.0.1", opts.port), make_handler(st))
    threading.Thread(target=srv.serve_forever, daemon=True).start()

    cmd = [opts.binary] + app_args
    if sys.platform.startswith("linux"):
        cmd = ["dbus-run-session", "--", "xvfb-run", "-a", "-s", "-screen 0 1280x800x24"] + cmd

    log_path = out_dir / f"{opts.app}-stdout.log"
    t0 = time.monotonic()
    rc = None
    with open(log_path, "wb") as lf:
        kw: dict[str, Any] = {"stdout": lf, "stderr": subprocess.STDOUT}
        if os.name != "nt":
            kw["start_new_session"] = True
        p = subprocess.Popen(cmd, **kw)
        try:
            end = t0 + opts.timeout
            while time.monotonic() < end:
                if st.done.wait(timeout=0.25):
                    time.sleep(0.4)
                    break
                if p.poll() is not None:
                    rc = p.returncode
                    break
        finally:
            kill_pg(p)
            if rc is None:
                rc = p.returncode
    srv.shutdown()

    rep = st.report or {"app": opts.app, "error": f"no /__report within {time.monotonic()-t0:.2f}s (rc={rc})", "calls": [], "paths": {}}
    disk = verify_effects(rep, st)
    (out_dir / f"{opts.app}-results.json").write_text(json.dumps(rep, indent=2), encoding="utf-8")
    (out_dir / f"{opts.app}-disk.json").write_text(json.dumps(disk, indent=2), encoding="utf-8")
    n = len(rep.get("calls") or [])
    ok = sum(1 for c in (rep.get("calls") or []) if c.get("ok"))
    print(f"[{opts.app}] elapsed={time.monotonic()-t0:.2f}s rc={rc} calls={ok}/{n}")
    return 0 if st.report else 1


def cmd_compare(args: list[str]) -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out-dir", required=True)
    ap.add_argument("--os", required=True)
    ap.add_argument("--known", required=True)
    ap.add_argument("--expected", required=True)
    opts = ap.parse_args(args)
    d = pathlib.Path(opts.out_dir)
    read = lambda p: json.loads(pathlib.Path(p).read_text(encoding="utf-8"))
    md, errs = compare_results(
        read(d / "tauri-results.json"),
        read(d / "gouri-results.json"),
        read(d / "tauri-disk.json"),
        read(d / "gouri-disk.json"),
        read(opts.expected),
        read(opts.known),
        opts.os,
    )
    (d / "comparison.md").write_text(md, encoding="utf-8")
    print(md)
    return 1 if errs else 0


def cmd_self_test(_: list[str]) -> int:
    ok_call = lambda p, c, v: {"plugin": p, "call": c, "ok": True, "value": v}
    err_call = lambda p, c, e: {"plugin": p, "call": c, "ok": False, "error": e}
    good_disk = {"fs_file": {"ok": True}}
    known = {
        "stronghold.loadInsertGetSave": {
            "os": ["linux", "darwin"],
            "tauri_ok": True,
            "gouri_error": "plugin stronghold not found",
            "reason": "unsupported",
        },
        "deep-link.isRegistered": {
            "os": ["darwin"],
            "tauri_error": "unsupported platform",
            "gouri_error": "unsupported platform",
            "reason": "unsupported on macOS",
        },
    }
    exp_d = ["os.eol", "stronghold.loadInsertGetSave", "deep-link.isRegistered"]
    t_d = {"calls": [ok_call("os", "eol", "\n"), ok_call("stronghold", "loadInsertGetSave", "v"), err_call("deep-link", "isRegistered", "unsupported platform")]}
    g_d = {"calls": [ok_call("os", "eol", "\n"), err_call("stronghold", "loadInsertGetSave", "plugin stronghold not found"), err_call("deep-link", "isRegistered", "unsupported platform")]}

    exp_w = ["os.eol", "deep-link.isRegistered"]
    t_w = {"calls": [ok_call("os", "eol", "\r\n"), ok_call("deep-link", "isRegistered", False)]}
    g_w = {"calls": [ok_call("os", "eol", "\r\n"), ok_call("deep-link", "isRegistered", False)]}

    cases = [
        ("clean pass with valid known exceptions (darwin)", t_d, g_d, good_disk, good_disk, exp_d, known, "darwin/arm64", False),
        ("clean pass with omitted stronghold (windows)", t_w, g_w, good_disk, good_disk, exp_w, known, "windows/amd64", False),
        ("missing baseline fails", {"error": "crash", "calls": []}, g_d, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("missing expected call fails", {"calls": [ok_call("os", "eol", "\n")]}, g_d, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("ok/fail diff fails", t_d, {"calls": [err_call("os", "eol", "boom"), err_call("stronghold", "loadInsertGetSave", "plugin stronghold not found"), err_call("deep-link", "isRegistered", "unsupported platform")]}, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("value diff fails", t_d, {"calls": [ok_call("os", "eol", "\r\n"), err_call("stronghold", "loadInsertGetSave", "plugin stronghold not found"), err_call("deep-link", "isRegistered", "unsupported platform")]}, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("disk effect failure fails", t_d, g_d, good_disk, {"fs_file": {"ok": False}}, exp_d, known, "darwin/arm64", True),
        ("stale known exception fails (stronghold now works)", t_d, {"calls": [ok_call("os", "eol", "\n"), ok_call("stronghold", "loadInsertGetSave", "v"), err_call("deep-link", "isRegistered", "unsupported platform")]}, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("both fail and not listed fails", {"calls": [err_call("os", "eol", "boom"), ok_call("deep-link", "isRegistered", False)]}, {"calls": [err_call("os", "eol", "boom"), ok_call("deep-link", "isRegistered", False)]}, good_disk, good_disk, exp_w, known, "linux/amd64", True),
        ("listed both-fail with another tauri error text fails", {"calls": [ok_call("os", "eol", "\n"), ok_call("stronghold", "loadInsertGetSave", "v"), err_call("deep-link", "isRegistered", "other error")]}, {"calls": [ok_call("os", "eol", "\n"), err_call("stronghold", "loadInsertGetSave", "plugin stronghold not found"), err_call("deep-link", "isRegistered", "other error")]}, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("listed both-fail with another gouri error text fails", t_d, {"calls": [ok_call("os", "eol", "\n"), err_call("stronghold", "loadInsertGetSave", "plugin stronghold not found"), err_call("deep-link", "isRegistered", "different error")]}, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("listed stronghold with another gouri error text fails", t_d, {"calls": [ok_call("os", "eol", "\n"), err_call("stronghold", "loadInsertGetSave", "other stronghold error"), err_call("deep-link", "isRegistered", "unsupported platform")]}, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("listed both-fail that now works fails", {"calls": [ok_call("os", "eol", "\n"), ok_call("stronghold", "loadInsertGetSave", "v"), ok_call("deep-link", "isRegistered", False)]}, {"calls": [ok_call("os", "eol", "\n"), err_call("stronghold", "loadInsertGetSave", "plugin stronghold not found"), ok_call("deep-link", "isRegistered", False)]}, good_disk, good_disk, exp_d, known, "darwin/arm64", True),
        ("listed exception on unlisted OS fails", {"calls": [ok_call("os", "eol", "\n"), err_call("deep-link", "isRegistered", "unsupported platform")]}, {"calls": [ok_call("os", "eol", "\n"), err_call("deep-link", "isRegistered", "unsupported platform")]}, good_disk, good_disk, exp_w, known, "linux/amd64", True),
    ]
    failed = 0
    for name, t, g, td, gd, e, k, os_lbl, want_err in cases:
        _, errs = compare_results(t, g, td, gd, e, k, os_lbl)
        got_err = bool(errs)
        if got_err != want_err:
            print(f"FAIL self-test [{name}]: want_err={want_err} got={errs}", file=sys.stderr)
            failed += 1
        else:
            print(f"PASS self-test [{name}]")
    return 1 if failed else 0


def main() -> int:
    if len(sys.argv) < 2:
        print("usage: first_plugins_harness.py <run|compare|self-test> ...", file=sys.stderr)
        return 2
    sub, rest = sys.argv[1], sys.argv[2:]
    return {"run": cmd_run, "compare": cmd_compare, "self-test": cmd_self_test}[sub](rest)


if __name__ == "__main__":
    raise SystemExit(main())
