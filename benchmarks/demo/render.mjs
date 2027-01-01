#!/usr/bin/env node
/**
 * Zero-dependency headless renderer for Gouri launch film & chart.
 * Reads committed JSONL/summary files under docs/benchmarks/, writes data.js,
 * renders deterministic frames with headless Google Chrome via CDP (max 4 workers),
 * encodes MP4s + GIF with ffmpeg, generates 12-frame contact sheets, and cleans up frames.
 *
 * Usage:
 *   node benchmarks/demo/render.mjs --stills   # quick check frames + chart only
 *   node benchmarks/demo/render.mjs            # full render (wide + square + GIF + chart + contact sheets)
 */
import { spawn, execFileSync } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO = path.resolve(__dirname, "..", "..");
const WORK_ROOT = process.env.SWARM_WORK_DIR || path.join(os.tmpdir(), "gouri-swarm-render");
const OUT_ASSETS = path.join(REPO, "docs", "assets");
const MIN_FREE_GIB = 18;
const FPS = 30;
const GIF_FPS = 12;
const MAX_WORKERS = 4;

const args = new Set(process.argv.slice(2));
const STILLS_ONLY = args.has("--stills");

function findChrome() {
  const candidates = [
    process.env.CHROME_BIN,
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/usr/bin/google-chrome",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
  ].filter(Boolean);
  for (const c of candidates) {
    if (fs.existsSync(c)) return c;
  }
  throw new Error("Google Chrome / Chromium not found. Set CHROME_BIN.");
}

function checkFreeGiB(dir) {
  fs.mkdirSync(dir, { recursive: true });
  const out = execFileSync("df", ["-Pk", dir], { encoding: "utf8" });
  const lines = out.trim().split("\n");
  const availKiB = Number(lines[lines.length - 1].trim().split(/\s+/)[3]);
  const availGiB = availKiB / (1024 * 1024);
  if (availGiB < MIN_FREE_GIB) {
    throw new Error(`Free disk space ${availGiB.toFixed(1)} GiB is below floor of ${MIN_FREE_GIB} GiB on ${dir}`);
  }
  return availGiB;
}

function buildDataJs() {
  const neoJsonl = fs.readFileSync(path.join(REPO, "docs/benchmarks/showcase_neohtop.jsonl"), "utf8")
    .trim().split("\n").map((l) => JSON.parse(l));
  const neoSummary = JSON.parse(fs.readFileSync(path.join(REPO, "docs/benchmarks/showcase_neohtop_summary.json"), "utf8"));
  const timeJsonl = fs.readFileSync(path.join(REPO, "docs/benchmarks/swarm_time_n20.jsonl"), "utf8")
    .trim().split("\n").map((l) => JSON.parse(l));
  const timeSummary = JSON.parse(fs.readFileSync(path.join(REPO, "docs/benchmarks/swarm_time_n20_summary.json"), "utf8"));

  const bySide = { a: [], b: [], c: [] };
  for (const r of neoJsonl) {
    if (r.kind === "showcase_disk" && bySide[r.side]) {
      bySide[r.side].push(r);
    }
  }
  for (const s of ["a", "b", "c"]) {
    bySide[s].sort((x, y) => x.worktree - y.worktree);
    if (bySide[s].length !== 20) {
      throw new Error(`Expected 20 NeoHtop disk rows for side ${s}, got ${bySide[s].length}`);
    }
  }

  // Round 2 is the median last_s round for BOTH setup a (16.365 s) and setup c (741.449 s)
  const gRound2 = timeJsonl.find((r) => r.kind === "part2_round" && r.side === "a" && r.round === 2);
  const cRound2 = timeJsonl.find((r) => r.kind === "part2_round" && r.side === "c" && r.round === 2);
  if (!gRound2 || !cRound2) {
    throw new Error("Missing part2_round round 2 rows for side a or c");
  }

  const data = {
    source_files: {
      disk: "docs/benchmarks/showcase_neohtop.jsonl",
      disk_summary: "docs/benchmarks/showcase_neohtop_summary.json",
      time: "docs/benchmarks/swarm_time_n20.jsonl",
      time_summary: "docs/benchmarks/swarm_time_n20_summary.json",
    },
    disk: {
      app: "NeoHtop",
      run_id: neoSummary.meta.host.github_run_id,
      a_cache_bytes: bySide.a.map((r) => r.bytes),
      a_cache_plus_all_bins_bytes: bySide.a.map(
        (r) => r.bytes + r.debug_binaries_du_bytes + r.release_binaries_du_bytes
      ),
      b_per_wt_bytes: bySide.b.map((r) => r.bytes),
      c_shared_bytes: bySide.c.map((r) => r.bytes),
      ratio_b_over_a_cache_n20: neoSummary.disk_table.find((x) => x.n === 20).ratio_b_over_a_cache,
      ratio_b_over_a_all_bins_n20: neoSummary.disk_table.find((x) => x.n === 20).ratio_b_over_a_all_bins,
      ratio_c_over_a_cache_n20: neoSummary.disk_table.find((x) => x.n === 20).ratio_c_over_a_cache,
    },
    time: {
      app: "Starter app",
      run_id: "52966929181",
      round_used: 2,
      gouri_round2_sorted_s: gRound2.elapsed_s_all_sorted,
      tauri_round2_sorted_s: cRound2.elapsed_s_all_sorted,
      gouri_first_median_s: timeSummary.part2_time_summary.a.first_s_median,
      gouri_median_median_s: timeSummary.part2_time_summary.a.median_s_median,
      gouri_last_median_s: timeSummary.part2_time_summary.a.last_s_median,
      tauri_first_median_s: timeSummary.part2_time_summary.c.first_s_median,
      tauri_median_median_s: timeSummary.part2_time_summary.c.median_s_median,
      tauri_last_median_s: timeSummary.part2_time_summary.c.last_s_median,
    },
  };

  const outPath = path.join(__dirname, "data.js");
  fs.writeFileSync(outPath, `// Auto-generated from docs/benchmarks/*.jsonl by benchmarks/demo/render.mjs\nwindow.DEMO_DATA = ${JSON.stringify(data, null, 2)};\n`);
  console.log(`Generated ${path.relative(REPO, outPath)}`);
  return data;
}

function startStaticServer(rootDir) {
  const mime = {
    ".html": "text/html; charset=utf-8",
    ".js": "application/javascript; charset=utf-8",
    ".svg": "image/svg+xml",
    ".png": "image/png",
  };
  return new Promise((resolve) => {
    const server = http.createServer((req, res) => {
      const reqPath = (req.url || "/").split("?")[0];
      const filePath = path.join(rootDir, reqPath === "/" ? "swarm-replay.html" : reqPath);
      if (!filePath.startsWith(rootDir) || !fs.existsSync(filePath)) {
        res.writeHead(404);
        res.end("Not found");
        return;
      }
      res.writeHead(200, { "Content-Type": mime[path.extname(filePath)] || "application/octet-stream" });
      fs.createReadStream(filePath).pipe(res);
    });
    server.listen(0, "127.0.0.1", () => {
      const addr = server.address();
      resolve({ server, url: `http://127.0.0.1:${addr.port}` });
    });
  });
}

async function waitForJson(url, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const r = await fetch(url);
      if (r.ok) return await r.json();
    } catch {}
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`Timed out waiting for Chrome DevTools at ${url}`);
}

class CDPBrowser {
  constructor(proc, ws, userDir) {
    this.proc = proc;
    this.ws = ws;
    this.userDir = userDir;
    this.nextId = 1;
    this.pending = new Map();
    ws.addEventListener("message", (ev) => {
      const msg = JSON.parse(String(ev.data));
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        if (msg.error) reject(new Error(JSON.stringify(msg.error)));
        else resolve(msg.result);
      }
    });
  }

  send(method, params = {}) {
    const id = this.nextId++;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }

  async close() {
    try { this.ws.close(); } catch {}
    this.proc.kill("SIGKILL");
    await new Promise((r) => setTimeout(r, 120));
    fs.rmSync(this.userDir, { recursive: true, force: true });
  }
}

async function launchBrowser(chromeBin, width, height, url, tag) {
  const userDir = path.join(WORK_ROOT, `chrome-${tag}-${process.pid}-${Math.random().toString(36).slice(2, 7)}`);
  fs.mkdirSync(userDir, { recursive: true });
  const proc = spawn(chromeBin, [
    "--headless=new",
    "--no-sandbox",
    "--disable-gpu",
    "--disable-dev-shm-usage",
    "--disable-extensions",
    "--disable-background-networking",
    "--no-first-run",
    "--hide-scrollbars",
    `--user-data-dir=${userDir}`,
    "--remote-debugging-port=0",
    `--window-size=${width},${height}`,
    "about:blank",
  ], { stdio: ["ignore", "ignore", "pipe"] });

  const port = await new Promise((resolve, reject) => {
    let buf = "";
    const timer = setTimeout(() => reject(new Error("Chrome failed to print DevTools port")), 15000);
    proc.stderr.on("data", (chunk) => {
      buf += String(chunk);
      const m = buf.match(/DevTools listening on ws:\/\/127\.0\.0\.1:(\d+)\//);
      if (m) {
        clearTimeout(timer);
        resolve(Number(m[1]));
      }
    });
    proc.on("exit", (code) => {
      clearTimeout(timer);
      reject(new Error(`Chrome exited early with code ${code}: ${buf}`));
    });
  });

  const targets = await waitForJson(`http://127.0.0.1:${port}/json/list`);
  const page = targets.find((t) => t.type === "page") || targets[0];
  const ws = new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    ws.addEventListener("open", resolve);
    ws.addEventListener("error", reject);
  });

  const b = new CDPBrowser(proc, ws, userDir);
  await b.send("Page.enable");
  await b.send("Emulation.setDeviceMetricsOverride", {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await b.send("Page.navigate", { url });
  // Wait for document load + fonts
  for (let i = 0; i < 60; i++) {
    const res = await b.send("Runtime.evaluate", {
      expression: "document.readyState === 'complete' && (typeof window.renderAt === 'function' || document.getElementById('chart')?.innerHTML.length > 0)",
      returnByValue: true,
    });
    if (res.result?.value) break;
    await new Promise((r) => setTimeout(r, 80));
  }
  await new Promise((r) => setTimeout(r, 120));
  return b;
}

async function capturePng(browser, outPath) {
  const { data } = await browser.send("Page.captureScreenshot", {
    format: "png",
    fromSurface: true,
  });
  fs.writeFileSync(outPath, Buffer.from(data, "base64"));
}

async function renderSequence({ chromeBin, baseUrl, layout, width, height, duration, fps, frameDir, workers = MAX_WORKERS }) {
  fs.rmSync(frameDir, { recursive: true, force: true });
  fs.mkdirSync(frameDir, { recursive: true });
  const totalFrames = Math.round(duration * fps);
  const url = `${baseUrl}/swarm-replay.html?layout=${layout}`;
  const actualWorkers = Math.min(MAX_WORKERS, Math.max(1, workers));

  const t0 = Date.now();
  const browsers = await Promise.all(
    Array.from({ length: actualWorkers }, (_, i) => launchBrowser(chromeBin, width, height, url, `${layout}-${i}`))
  );

  let nextIdx = 0;
  async function workerLoop(b) {
    while (true) {
      const idx = nextIdx++;
      if (idx >= totalFrames) break;
      const t = idx / fps;
      await b.send("Runtime.evaluate", { expression: `window.renderAt(${t.toFixed(6)})` });
      // wait one paint cycle
      await b.send("Runtime.evaluate", { expression: "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))", awaitPromise: true });
      const out = path.join(frameDir, `frame_${String(idx).padStart(5, "0")}.png`);
      await capturePng(b, out);
    }
  }

  try {
    await Promise.all(browsers.map((b) => workerLoop(b)));
  } finally {
    await Promise.all(browsers.map((b) => b.close()));
  }
  const elapsed = ((Date.now() - t0) / 1000).toFixed(1);
  console.log(`Rendered ${totalFrames} frames (${layout}, ${width}x${height} @ ${fps}fps) in ${elapsed}s`);
  return totalFrames;
}

function makeContactSheet(framePaths, outPath, tileW) {
  const tmpDir = path.join(WORK_ROOT, `cs-${path.basename(outPath, ".png")}`);
  fs.rmSync(tmpDir, { recursive: true, force: true });
  fs.mkdirSync(tmpDir, { recursive: true });
  const scaled = framePaths.map((fp, i) => {
    const out = path.join(tmpDir, `s_${String(i).padStart(2, "0")}.png`);
    execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-i", fp, "-vf", `scale=${tileW}:-1`, out]);
    return out;
  });
  const inputs = scaled.flatMap((fp) => ["-i", fp]);
  execFileSync("ffmpeg", [
    "-y",
    "-loglevel", "error",
    ...inputs,
    "-filter_complex", "[0:v][1:v][2:v][3:v]hstack=inputs=4[r0];[4:v][5:v][6:v][7:v]hstack=inputs=4[r1];[8:v][9:v][10:v][11:v]hstack=inputs=4[r2];[r0][r1][r2]vstack=inputs=3[out]",
    "-map", "[out]",
    outPath,
  ]);
  fs.rmSync(tmpDir, { recursive: true, force: true });
  console.log(`Wrote contact sheet: ${outPath}`);
}

async function renderStills(chromeBin, baseUrl) {
  const stillsDir = path.join(WORK_ROOT, "stills");
  fs.rmSync(stillsDir, { recursive: true, force: true });
  fs.mkdirSync(stillsDir, { recursive: true });

  // 12 evenly meaningful timestamps covering every scene (19.2 s film)
  const times = [0.0, 1.0, 2.0, 3.6, 5.4, 7.2, 8.4, 9.4, 10.6, 12.6, 15.6, 17.6];

  for (const [layout, w, h] of [["wide", 1920, 1080], ["square", 1080, 1080]]) {
    const b = await launchBrowser(chromeBin, w, h, `${baseUrl}/swarm-replay.html?layout=${layout}`, `still-${layout}`);
    const paths = [];
    for (let i = 0; i < times.length; i++) {
      await b.send("Runtime.evaluate", { expression: `window.renderAt(${times[i]})` });
      await b.send("Runtime.evaluate", { expression: "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))", awaitPromise: true });
      const fp = path.join(stillsDir, `${layout}_${String(i).padStart(2, "0")}_t${times[i]}.png`);
      await capturePng(b, fp);
      paths.push(fp);
    }
    await b.close();
    makeContactSheet(paths, path.join(WORK_ROOT, `contact-sheet-${layout}.png`), layout === "wide" ? 640 : 420);
  }

  // Static 1600x900 chart
  const cb = await launchBrowser(chromeBin, 1600, 900, `${baseUrl}/swarm-cache.html`, "chart");
  await cb.send("Runtime.evaluate", { expression: "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))", awaitPromise: true });
  const chartOut = path.join(OUT_ASSETS, "swarm-cache.png");
  await capturePng(cb, chartOut);
  await cb.close();
  console.log(`Wrote chart: ${chartOut}`);
}

async function main() {
  const freeGiB = checkFreeGiB(WORK_ROOT);
  console.log(`Free space on ${WORK_ROOT}: ${freeGiB.toFixed(1)} GiB (floor: ${MIN_FREE_GIB} GiB)`);

  buildDataJs();
  const chromeBin = findChrome();
  const { server, url } = await startStaticServer(__dirname);

  try {
    // Render static chart first
    const cb = await launchBrowser(chromeBin, 1600, 900, `${url}/swarm-cache.html`, "chart");
    await cb.send("Runtime.evaluate", { expression: "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))", awaitPromise: true });
    const chartOut = path.join(OUT_ASSETS, "swarm-cache.png");
    await capturePng(cb, chartOut);
    await cb.close();
    console.log(`Wrote ${path.relative(REPO, chartOut)}`);

    if (STILLS_ONLY) {
      await renderStills(chromeBin, url);
      return;
    }

    // 1. Wide 1920x1080 MP4 (19.2 s)
    const wideDir = path.join(WORK_ROOT, "frames-wide");
    checkFreeGiB(WORK_ROOT);
    await renderSequence({ chromeBin, baseUrl: url, layout: "wide", width: 1920, height: 1080, duration: 19.2, fps: FPS, frameDir: wideDir });

    const wideMp4 = path.join(OUT_ASSETS, "swarm-replay.mp4");
    execFileSync("ffmpeg", [
      "-y", "-loglevel", "error",
      "-framerate", String(FPS),
      "-i", path.join(wideDir, "frame_%05d.png"),
      "-c:v", "libx264",
      "-preset", "slow",
      "-crf", "20",
      "-pix_fmt", "yuv420p",
      "-movflags", "+faststart",
      "-an",
      wideMp4,
    ]);
    console.log(`Wrote ${wideMp4} (${(fs.statSync(wideMp4).size / 1e6).toFixed(2)} MB)`);

    // Build wide 12-frame contact sheet from exact rendered frames
    const sampleTimes = [0.0, 1.0, 2.0, 3.6, 5.4, 7.2, 8.4, 9.4, 10.6, 12.6, 15.6, 17.6];
    const wideSamples = sampleTimes.map((t) => path.join(wideDir, `frame_${String(Math.round(t * FPS)).padStart(5, "0")}.png`));
    makeContactSheet(wideSamples, path.join(WORK_ROOT, "contact-sheet-wide.png"), 640);

    // Save full-size inspection frames (t=2.0 s, 400px check, t=9.4 s 157x stamp, t=15.6 s 45x stamp)
    const fullDir = path.join(WORK_ROOT, "full-check");
    fs.rmSync(fullDir, { recursive: true, force: true });
    fs.mkdirSync(fullDir, { recursive: true });
    for (const [label, t] of [["wide_t2", 2.0], ["wide_t9_4", 9.4], ["wide_t15_6", 15.6]]) {
      fs.copyFileSync(path.join(wideDir, `frame_${String(Math.round(t * FPS)).padStart(5, "0")}.png`), path.join(fullDir, `${label}.png`));
    }
    execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-i", path.join(fullDir, "wide_t2.png"), "-vf", "scale=400:-1", path.join(fullDir, "wide_t2_400px.png")]);

    // Build README GIF (main scene only: 1.2 s -> 10.2 s) from wide frames, under 6 MB
    const gifDir = path.join(WORK_ROOT, "frames-gif");
    fs.rmSync(gifDir, { recursive: true, force: true });
    fs.mkdirSync(gifDir, { recursive: true });
    const startF = Math.round(1.2 * FPS);
    const endF = Math.round(10.2 * FPS);
    const step = FPS / GIF_FPS;
    let gi = 0;
    for (let f = startF; f < endF; f += step) {
      const src = path.join(wideDir, `frame_${String(Math.min(endF - 1, Math.round(f))).padStart(5, "0")}.png`);
      fs.copyFileSync(src, path.join(gifDir, `g_${String(gi++).padStart(4, "0")}.png`));
    }
    const gifOut = path.join(OUT_ASSETS, "swarm-replay.gif");
    execFileSync("ffmpeg", [
      "-y", "-loglevel", "error",
      "-framerate", String(GIF_FPS),
      "-i", path.join(gifDir, "g_%04d.png"),
      "-vf", "scale=1080:-1:flags=lanczos,split[s0][s1];[s0]palettegen=max_colors=96:stats_mode=full[p];[s1][p]paletteuse=dither=bayer:bayer_scale=3",
      "-loop", "0",
      gifOut,
    ]);
    console.log(`Wrote ${gifOut} (${(fs.statSync(gifOut).size / 1e6).toFixed(2)} MB)`);
    fs.rmSync(gifDir, { recursive: true, force: true });
    fs.rmSync(wideDir, { recursive: true, force: true });

    // 2. Square 1080x1080 MP4 (19.2 s)
    const sqDir = path.join(WORK_ROOT, "frames-square");
    checkFreeGiB(WORK_ROOT);
    await renderSequence({ chromeBin, baseUrl: url, layout: "square", width: 1080, height: 1080, duration: 19.2, fps: FPS, frameDir: sqDir });

    const sqMp4 = path.join(OUT_ASSETS, "swarm-replay-square.mp4");
    execFileSync("ffmpeg", [
      "-y", "-loglevel", "error",
      "-framerate", String(FPS),
      "-i", path.join(sqDir, "frame_%05d.png"),
      "-c:v", "libx264",
      "-preset", "slow",
      "-crf", "20",
      "-pix_fmt", "yuv420p",
      "-movflags", "+faststart",
      "-an",
      sqMp4,
    ]);
    console.log(`Wrote ${sqMp4} (${(fs.statSync(sqMp4).size / 1e6).toFixed(2)} MB)`);

    const sqSamples = sampleTimes.map((t) => path.join(sqDir, `frame_${String(Math.round(t * FPS)).padStart(5, "0")}.png`));
    makeContactSheet(sqSamples, path.join(WORK_ROOT, "contact-sheet-square.png"), 420);
    for (const [label, t] of [["square_t2", 2.0], ["square_t9_4", 9.4], ["square_t15_6", 15.6]]) {
      fs.copyFileSync(path.join(sqDir, `frame_${String(Math.round(t * FPS)).padStart(5, "0")}.png`), path.join(fullDir, `${label}.png`));
    }
    execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-i", path.join(fullDir, "square_t2.png"), "-vf", "scale=400:-1", path.join(fullDir, "square_t2_400px.png")]);
    fs.rmSync(sqDir, { recursive: true, force: true });

    console.log("Done. Temporary frame directories removed.");
  } finally {
    server.close();
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
