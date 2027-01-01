# Gouri Swarm Replay Demo

Reproducible generator for the launch video, square phone cut, README GIF, and cache chart under `docs/assets/`.

Every number is read directly from committed benchmark logs:

- `docs/benchmarks/showcase_neohtop.jsonl` and `showcase_neohtop_summary.json` (GitHub Actions `macos-15`, run `53011479245`)
- `docs/benchmarks/swarm_time_n20.jsonl` and `swarm_time_n20_summary.json` (GitHub Actions `macos-15`, run `52966929181`, round 2 median run)

## Requirements

- Node.js 22+ (uses built-in `fetch` and `WebSocket`, zero npm dependencies)
- Google Chrome or Chromium (`CHROME_BIN` to override)
- `ffmpeg`

## Regenerate

```sh
# Optional: check 12 single stills and chart first
node benchmarks/demo/render.mjs --stills

# Render wide MP4, square MP4, README GIF, chart PNG, and contact sheets
SWARM_WORK_DIR=/tmp/gouri-swarm-render node benchmarks/demo/render.mjs

# Verify every number against the raw JSONL and summary files
python3 benchmarks/demo/verify.py
```

Outputs:

- `docs/assets/swarm-replay.mp4` (`1920x1080`, H.264, `yuv420p`, `faststart`, silent)
- `docs/assets/swarm-replay-square.mp4` (`1080x1080`, re-laid out for phones)
- `docs/assets/swarm-replay.gif` (main disk-race scene only)
- `docs/assets/swarm-cache.png` (`1600x900`, all 4 real NeoHtop cache lines labeled at their ends)
