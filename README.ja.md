# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

[English](README.md) · [한국어](README.ko.md) · **日本語** · [简体中文](README.zh-CN.md) · [公式サイト](https://choism4.github.io/gouri/)

[![Release](https://img.shields.io/github/v/release/choism4/gouri?style=flat-square&color=10b981)](https://github.com/choism4/gouri/releases) [![v0.13.2](https://img.shields.io/badge/version-v0.13.2-0284C7?style=flat-square)](https://github.com/choism4/gouri/releases) [![Go Reference](https://pkg.go.dev/badge/github.com/choism4/gouri.svg)](https://pkg.go.dev/github.com/choism4/gouri) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE) [![CGO_ENABLED=0](https://img.shields.io/badge/CGO__ENABLED-0-10b981?style=flat-square)](CONTRIBUTING.md) [![Platforms](https://img.shields.io/badge/OS-macOS%20%7C%20Windows%20%7C%20Linux-zinc?style=flat-square)](#アーキテクチャ) [![GitHub Stars](https://img.shields.io/github/stars/choism4/gouri?style=flat-square)](https://github.com/choism4/gouri/stargazers) [![Live Site](https://img.shields.io/badge/Site-choism4.github.io%2Fgouri-10b981?style=flat-square)](https://choism4.github.io/gouri/)

> デスクトップでは cgo を使用しません。[モバイル実験](mobile/README.md)のみ cgo ブリッジを使用します。

**スタンドアロンの Pure Go デスクトップアプリ実行環境（CGOなし / ゼロCGO）— Rust Tauri 代替・Wails CGOなし選択肢として 100× 以上軽量なキャッシュを実現。** 肥大化する `target/` ではなくネイティブデスクトップアプリそのものを Pure Go で高速にビルド：サブ秒のインクリメンタルビルド、並列 worktree 間で共有する単一 `GOCACHE`、完全ゼロ CGO、`gouri://` 生バイナリストリーミング、そしてエージェントネイティブな `--smoke-test` 実 WebView 検証を備えています。インタラクティブな [Worktree キャッシュ＆ビルド計算機](https://choism4.github.io/gouri/) もお試しください。

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri は `CGO_ENABLED=0` のまま Go から各 OS のネイティブ WebView を直接呼び出します：macOS は [`ebitengine/purego`](https://github.com/ebitengine/purego) 経由の `AppKit`/`WKWebView`、Windows は Pure Go `syscall` COM vtable 経由の `Win32`/`WebView2`、Linux は `purego` 経由の `GTK3`/`WebKitGTK`（`4.1`）。外部コア Go モジュール依存は 2 つのみで、ビルド時に Rust・Xcode・MSVC・MinGW・gcc のいずれも不要です。GitHub Actions `macos-15`（Apple M1 VM、3 コア、7 GiB RAM、run `52966929181`、スターターペア `examples/smoke-app` vs `tauri-starter`、クリーン `CARGO_HOME`、`2026-12-31`）でウォーム 1 行編集ビルドは Gouri `1.31 s`、Tauri `37.52 s` です。

> **ステータス（`v0.13.2` — `v0.4.0` 以降 3 OS ケイパビリティ分離・WebView フック・Tauri v2 デスクトップ互換性）：** `v0.6.0` でウィンドウのコードが新しくなりました。GitHub の **macOS**（`arm64`・`amd64`、`WKWebView`）、**Windows**（`amd64`、`WebView2`）、**Linux**（`amd64`、`WebKitGTK 4.1`）のマシンと Ubuntu `arm64` マシンで、実際のウィンドウを開いて検証しています。手元の Mac と Windows PC での以前の検証は、変更前のコードによるものです。すべて `CGO_ENABLED=0` の Pure Go（`Go stdlib + ebitengine/purego + golang.org/x/net`、外部依存 2 つ）で動作し、ウィンドウ／オリジン単位の IPC ケイパビリティ（`DisableIPC` + `IPCPolicy`）、3 OS 統一のナビゲーション／ダウンロード／ライフサイクル WebView フック、自動 CSP 配信、ゼロ CGO の Tauri v2 互換プラグインを内蔵しています。

---

## なぜ Gouri なのか？

![Gouri Hero Demo](docs/assets/demo.gif)

1. **共有 `GOCACHE` 1 つ、Rust も C ツールチェーンも不要。** macOS `AppKit`/`WKWebView`（`purego`）、Windows `Win32`/`WebView2`（Pure Go `syscall` COM vtable）、Linux `GTK3`/`WebKitGTK`（`purego`）を `CGO_ENABLED=0` で直接バインド。誰でも確認できる公開サンプル 2 本（`v0.13.0`、GitHub Actions `macos-15` CI 実測、クリーン `CARGO_HOME`、wrapper/jobs 制限なし）では、OpenPencil の 14 worktree が `89.66 GiB` に対して共有 `GOCACHE` `402.2 MiB`（全バイナリ込 `1,019.4 MiB`、`228.2×` / `90.1×`、run `53041032571`）、NeoHtop の 20 worktree が `63.77 GiB` に対して共有 `GOCACHE` `415.0 MiB`（全バイナリ込 `1,280.7 MiB`、`157.4×` / `51.0×`、run `53011479245`）を共有します。再現可能なスターターペアでは `16.26 GiB` の代わりに `290.95 MiB`（`57×`、`0.813 GiB × 20` 計算値）を共有し、より大きい旧非公開 756 コマンドアプリでは `74 GB` の代わりに `185 MB`（`400×`、`~3.7 GB × 20` 計算値）を共有していました。
2. **実 WebView の検証を 1 秒未満で完結。** `gouri dev --smoke-test` はアプリをビルドし、本物のネイティブ WebView（`WKWebView` / `WebView2` / `WebKitGTK`）を起動して JSON IPC、`gouri://` バイナリ + HTTP 206 Range、プラグイン動作を確認したうえで構造化 JSON（`"smoke.pass"`）を出力し、終了コード `0` で終了します（旧 `v0.1.0-bootstrap`、`2026-12-06`：macOS **0.631 s**、CI 再計測予定；Windows **0.80 s**）。
3. **`gouri://` による生バイナリストリーミング。** `pkg/ipc.BinaryRegistry` は各 OS のカスタムスキームハンドラ（`WKURLSchemeHandler`、`WebView2` `WebResourceRequested`、`WebKitGTK` URI スキーム）を通じて `[]byte` を JSON や base64 のオーバーヘッドなしでそのまま `ArrayBuffer` へ届け、RFC 7233 HTTP 206 Range にも対応します。macOS では 1 MiB の WebView fetch が `performance.now()` タイマー下限の **1.00 ms** に到達し、インプロセス `pkg/protocol` ルーティングは 4 MiB を中央値 **6.917 µs** で処理します。
4. **Tauri アプリの移行**。`gouri migrate` は既存の設定、権限、Rust コマンドのシグネチャを読み取り、`gouri.conf.json`、Go バインディング、`package main` バックエンドを生成します。フロントエンドはそのまま使い、コマンドの実装を Go に移植します。

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## 公開・検証可能な移行ショーケース（クローンして再現可能）

> **公開 MIT ショーケースのバージョン：** [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（`10.4k★`）と [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（`9.6k★`）は現在 Gouri **`v0.13.0`** を使用しており、GitHub Actions **`macos-15`**（Apple M1 VM、3 コア、7 GiB RAM、クリーン `CARGO_HOME`、wrapper/jobs 制限なし；OpenPencil：`14` worktree 実測、run `53041032571`；NeoHtop：`20` worktree 実測、run `53011479245`）で再計測しました。[`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)（`160k★`）と [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)（`1.3k★`）は Apple M4 Pro（12 コア）での **`v0.4.0`** の数値を維持しています（リポジトリは `v0.5.0` を使用し、この 2 アプリの 20 worktree の Rust 数値は計測した `target/` 1 個 × 20 の計算値）。各表の数値はアプリ固有のもので、756 コマンドアプリや他アプリ同士と一致するものではありません。

### CC Switch（`farion1231/cc-switch`、160k★ MIT — Claude Code / Codex / OpenCode デスクトップアプリ）

> **アーキテクチャに関する重要な注記（冒頭明記）：** CC Switch は 4 つのショーケースの中で唯一、エンドツーエンドで 100% Pure Go ではないハイブリッド構成です。デスクトップシェル（WebView、ウィンドウ、トレイ、メニュー、自動起動、deep-link、アップデータ、ログ）は `CGO_ENABLED=0` の Pure Go で実装し、ドメインロジックは Tauri 非依存の C-ABI `cdylib` として `purego.Dlopen` で読み込みます（`cdylib` の初回ビルドは 1 回のみ `81.0 s`）。残る 3 つのショーケース（`OpenPencil`、`NeoHtop`、`ApiArk`）は 100% Pure Go です。深いネイティブドメイン資産を持つ実アプリが現実的に採る Rung 2 ハイブリッド移行パスを透明に示すためそのまま公開しており、下表の日次開発ループ数値は毎日反復する Go シェル側の計測結果です。

[`farion1231/cc-switch`](https://github.com/farion1231/cc-switch)（Rust `433k` LOC、`373` Tauri コマンド）を Gouri の **Rung 2 ハイブリッドアーキテクチャ**（`WKWebView`/`window`/`webview.setZoom`/`tray`/`menu`/`autostart`/`deep-link`/`updater`/`log` を担う 100% Pure Go `CGO_ENABLED=0` シェル + `purego.Dlopen` でロードする Zero-Tauri/Zero-WRY/Zero-TAO/Zero-WebKit C-ABI `cdylib`）で [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)（`v0.4.0` 対応済み）へ移行し、**`src/` と `src-tauri/` 0 行変更**・**373/373 コマンド移植**を達成しました（`v0.4.0` にて 3 OS `CGO_ENABLED=0` ビルドとウィンドウ別ケイパビリティ境界を検証済み）：

![CC Switch running live on macOS WKWebView with Gouri](docs/assets/cc-switch-gouri-live.png)

| 計測項目（Apple M4 Pro、スロットリングなし 12 コア） | Rust Tauri v2 (`src-tauri/`) | Gouri Go シェル (`CGO_ENABLED=0`) | 比較 |
| --- | ---: | ---: | --- |
| クリーン Release ビルド（Go シェル；初回 Zero-Tauri `cdylib`：`81.0 s`） | `175.97 s` | **`3.55 s`** | **`49.6×` 高速** |
| クリーン Debug ビルド | `96.53 s` | **`3.74 s`** | **`25.8×` 高速** |
| 1 行編集のインクリメンタルビルド（3 回中央値） | `20.59 s` | **`0.445 s`** | **`46.3×` 高速** |
| 20 worktree キャッシュ（`20 × target/` vs 共有 `GOCACHE`） | `95.1 GiB` | **`137.5 MiB`** | **ディスク `708×` 削減** |
| 合計 Release 成果物（`49 MB` vs `17 MB` Go + `27 MB` `cdylib`） | `49 MB` | **`44 MB`** | 合計 `-5 MB` |
| コマンド＆UI 互換性 | `373` コマンド | **`373/373` 移植 · `src/` 変更 `0`** | UI 書き直しゼロ |

*注記：上記の Rust の時間は、Cargo の 2 ジョブ制限が適用された可能性があるコンピューターで計測されたものであり、未確認です。*

### OpenPencil（`open-pencil/open-pencil`、10.4k★ MIT オープンソース Figma 代替）

[`open-pencil/open-pencil`](https://github.com/open-pencil/open-pencil)（57 macOS Tauri コマンド、Vue + CanvasKit WebGL/WASM デザインエディタ）を 100% Pure Go（`CGO_ENABLED=0`）で [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（現在 `v0.13.0` を使用）へ移行。**`src/` 0 行変更**で **57/57 コマンド移植**（`pkg/plugin/menu` ネイティブメニュー、`pkg/plugin/updater` Minisign アップデータ、macOS システムフォント 522 種、`.fig` zstd 圧縮、バイナリ IPC チャネルを含む）：

![OpenPencil running live on macOS WKWebView with Pure Go Gouri](docs/assets/open-pencil-gouri-live.png)

| 計測項目（`macos-15` CI、Gouri `v0.13.0`、run `53041032571`） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 比較 |
| --- | ---: | ---: | --- |
| クリーン Release ビルド（strip 済み） | `525.77 s` | **`34.12 s`** | **`15.4×` 高速** |
| クリーン Debug ビルド | `232.23 s` | **`34.98 s`** | **`6.6×` 高速** |
| 1 行編集のインクリメンタルビルド（3 回中央値） | `7.71 s` | **`2.62 s`** | **`2.9×` 高速** |
| 14 worktree キャッシュ、debug + release（実測） | `89.66 GiB` | **`402.2 MiB`**（全バイナリ込 `1,019.4 MiB`） | **`228.2×` / `90.1×` 削減** |
| strip 済み Release バイナリ | `12.66 MiB` | `18.12 MiB` | **`1.43×` 大きい** |
| コマンド＆UI 互換性 | `57` コマンド | **`57/57` 移植 · `src/` 変更 `0`** | UI 書き直しゼロ |

*GitHub Actions `macos-15`（[run `53041032571`](https://github.com/choism4/gouri/actions/runs/53041032571)、Apple M1 VM、3 コア、7 GiB RAM、クリーン `CARGO_HOME`、`rustc 1.98.1`、`go1.26.12`、wrapper/jobs 制限なし）で実測。`b` は 350 分タイムアウトまでに `14` worktree を完了（空き `113.57 GiB`）。`a`（`446.1 MiB` / 全バイナリ込 `1,327.8 MiB`）と共有 `CARGO_TARGET_DIR`（`9.68 GiB`）は `20` を完了。*

### NeoHtop（`Abdenasser/neohtop`、9.6k★ MIT Tauri v2 アプリ）

[`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop)（18 Tauri コマンド、SvelteKit + リアルタイム CPU/メモリ/GPU/プロセス監視）を 100% Pure Go（`CGO_ENABLED=0`）で [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（現在 `v0.13.0` を使用）へ移行。**`src/` 0 行変更**で **18/18 コマンド移植**（Mach/libproc テレメトリ、IOKit Apple Silicon GPU 統計、`NSWorkspace` ネイティブアプリアイコン、`NSStatusBar` トレイ常駐を含む）：

![NeoHtop running live on macOS WKWebView with Pure Go Gouri](docs/assets/neohtop-gouri-live.png)

| 計測項目（`macos-15` CI、Gouri `v0.13.0`、run `53011479245`） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 比較 |
| --- | ---: | ---: | --- |
| クリーン Release ビルド（strip 済み） | `255.71 s` | **`24.79 s`** | **`10.3×` 高速** |
| クリーン Debug ビルド | `152.88 s` | **`24.35 s`** | **`6.3×` 高速** |
| 1 行編集のインクリメンタルビルド（3 回中央値） | `13.59 s` | **`1.79 s`** | **`7.6×` 高速** |
| 20 worktree キャッシュ、debug + release（実測） | `63.77 GiB` | **`415.0 MiB`**（全バイナリ込 `1,280.7 MiB`） | **`157.4×` / `51.0×` 削減** |
| strip 済み Release バイナリ（フロントエンド同梱） | `5.69 MiB` | `18.03 MiB` | **`3.17×` 大きい** |
| コマンド＆UI 互換性 | `18` コマンド | **`18/18` 移植 · `src/` 変更 `0`** | UI 書き直しゼロ |

*GitHub Actions `macos-15`（[run `53011479245`](https://github.com/choism4/gouri/actions/runs/53011479245)、Apple M1 VM、3 コア、7 GiB RAM、クリーン `CARGO_HOME`、`rustc 1.101.0`、`go1.26.12`、wrapper/jobs 制限なし）で実測。`a`・`b`・共有 `CARGO_TARGET_DIR`（`3.20 GiB`、`7.9×` `a1` / `2.6×` `a2`）すべて `20` worktree を完了。*

### ApiArk（`berbicanes/apiark`、1.3k★ MIT Tauri v2 アプリ）

[`berbicanes/apiark`](https://github.com/berbicanes/apiark)（117 Tauri コマンド、Rust 16,745 LOC、React 19 + Monaco Editor）も 100% Pure Go（`CGO_ENABLED=0`）で [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)（`v0.4.0` 対応・3 OS `CGO_ENABLED=0` ビルド＆ウィンドウ別ケイパビリティ境界検証済み）へ移行。**`apps/desktop/src/` 0 行変更**で **117/117 コマンド移植**：

![ApiArk running on Pure Go Gouri WKWebView](docs/assets/apiark-gouri-live.png)

| 計測項目（Apple M4 Pro、スロットリングなし 12 コア） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 比較 |
| --- | ---: | ---: | --- |
| クリーン Release ビルド（strip 済み） | `173.88 s` | **`10.07 s`** | **`17.3×` 高速** |
| クリーン Debug ビルド | `48.02 s` | **`9.79 s`** | **`4.9×` 高速** |
| 1 行編集のインクリメンタルビルド | `4.57 s` | **`1.30 s`** | **`3.5×` 高速** |
| 20 worktree キャッシュ（`20 × target/` vs 共有 `GOCACHE`） | `96–148 GiB` | **`218 MiB`** | **ディスク `451–695×` 削減** |
| コマンド＆UI 互換性 | `117` コマンド | **`117/117` 移植 · `apps/desktop/src/` 変更 `0`** | UI 書き直しゼロ |

*注記：上記の Rust の時間は、Cargo の 2 ジョブ制限が適用された可能性があるコンピューターで計測されたものであり、未確認です。*

> **ショーケースのバージョン：** OpenPencil（`10.4k★`）と NeoHtop（`9.6k★`）は Gouri `v0.13.0` を使用（GitHub Actions `macos-15`、Apple M1 VM、3 コア、7 GiB RAM で実測）。CC Switch（`160k★`）と ApiArk（`1.3k★`）は Apple M4 Pro（12 コア）での `v0.4.0` の数値を維持しています（リポジトリは `v0.5.0` を使用）。

---

## Wails v2・Rust Tauri v2・Electron との比較

| 比較軸 | Gouri（Pure Go / CGOなし） | Wails v2（Go + Cgo） | Rust Tauri v2 | Electron |
| --- | --- | --- | --- | --- |
| **Cgo / ネイティブコンパイラ要件** | **不要**（`CGO_ENABLED=0` — Xcode/MSVC/MinGW/gcc 不要） | 必要（Cgo + Xcode / gcc / MinGW） | 必要（Rust + Cargo + C リンカ） | 不要（Node + Chromium） |
| **ビルドキャッシュ（20 worktree、スターターペア、`2026-12-31`）** | **`290.95 MiB`** 共有 `GOCACHE` | Go + Cgo 共有キャッシュ（参考） | `16.26 GiB`（`0.813 GiB × 20`、計算値） | worktree 毎の `node_modules` |
| **クリーンビルド（スターターペア、release、`macos-15` CI）** | **`27.20 s`** | `5–15 s`（参考） | **`154.26 s`** | `10–45 s`（参考） |
| **1 行編集のリビルド（release、`macos-15` CI）** | **`1.31 s`** | `1–4 s`（参考） | **`37.52 s`**（`incremental=false`） | `0.5–3 s`（参考） |
| **ランタイムコア** | **`Go stdlib + ebitengine/purego + golang.org/x/net`**（外部依存 `2`、3 OS ゼロ CGO） | Go + Cgo ネイティブ OS バインディング | Rust `wry` / `tao` ランタイム | Chromium + Node.js ランタイム |
| **スターターバンドル／バイナリ容量（macOS）** | `20.57 MiB` strip 済み `.app` | `8–15 MiB`（参考） | **`11.06 MiB`** strip 済みバイナリ（より小さい） | `120–200+ MiB`（参考） |
| **組み込みエージェント `--smoke-test`** | **あり**（macOS `0.63 s` [`v0.1.0-bootstrap`, `2026-12-06`] · Windows `0.80 s` · Linux `xvfb-run`） | なし（外部 WebDriver） | なし（`tauri-driver` / WebDriver） | なし（Playwright 等） |
| **Tauri v2 フロントエンド互換性** | **あり**（`@tauri-apps/api` + 公式プラグインシム、`src/` 変更 0） | なし（Wails JS ランタイム） | ネイティブ（`@tauri-apps/api`） | なし（Electron preload/IPC） |
| **デスクトップ＆プラグイン互換性（`v0.4.0` 以降；現行 `v0.13.2`）** | **デスクトップ機能**（ウィンドウ/オリジン別 `IPCPolicy` + `DisableIPC`、自動 CSP、3 OS `OnNavigation`/`UserAgent`/`OnPageLoad`/`OnDownload`、ウィンドウ間 `event.emit()`、`opener`、`tray`、`menu` チェックマーク、`vibrancy`、ショートカット、`autostart`、`window-state`、`deep-link`、`updater`、`fs` ウォッチ、`sql`、`os`、実 3 OS `clipboard`/`shell`/`notification`、`single-instance`、`ipc.Channel`、Hardened Runtime/公証/DMG） | コアデスクトップ + メニュー/ダイアログ | 公式 + コミュニティプラグイン全般 | デスクトップ全般 + Node エコシステム |
| **クロスプラットフォームランタイム（`v0.4.0` 以降；現行 `v0.13.2`）** | **macOS・Windows・Linux**（3 OS とも CI の実ウィンドウで検証済み、`CGO_ENABLED=0`） | 成熟（macOS・Windows・Linux） | 成熟（macOS・Windows・Linux・iOS・Android） | 成熟（macOS・Windows・Linux） |

> **率直なトレードオフ：** Rust Tauri v2 と Wails v2 には長年の本番運用実績と広いサードパーティプラグインエコシステムがあり、Tauri v2 は iOS・Android モバイルもサポートします。Gouri `v0.13.2`（`v0.4.0` 以降デスクトップ機能互換）は、C/C++ ツールチェーン不要の `CGO_ENABLED=0` で macOS（`WKWebView`）・Windows（`WebView2`）・Linux（`WebKitGTK 4.1`）の CI 検証済みバックエンド、ウィンドウ／オリジン別 IPC ケイパビリティ、3 OS WebView フック、組み込み Tauri v2 デスクトッププラグインを提供します。CGO なしビルド、サブ秒のコンパイル＆検証ループ、並列エージェント worktree での単一 `GOCACHE` 共有、あるいは Tauri v2 からの Pure Go 移行パスを重視する場合に Gouri を選んでください。

### 新機能＆Tauri v2 デスクトップ互換性（`v0.4.0` 以降；現行リリース `v0.13.2`、すべて `CGO_ENABLED=0`）

すべての組み込みデスクトッププリミティブが `CGO_ENABLED=0` でコンパイルされ、対応する `@gouri-apps/tauri-compat` JS/TS バインディングを同梱しています（移行元 `src/` の変更は `0` 行）：

- **`v0.13.2` の Tauri 移行**では、既存のフロントエンドを維持し、既定で元の設定を参照します。コマンド本体を Go に移す際、対応する起動処理、ウィンドウ、トレイ、プラグインの動作を引き継げます。[対応範囲](docs/tauri-compatibility.md)をご確認ください。
- **`v0.8.0` のインストーラー** — `gouri build` は RPM に対応し、Tauri の NSIS と WiX のテンプレートを使用します。AppImage には GTK 3 と WebKitGTK が含まれます。
- **Rust のコードから Go に移植した Tauri 公式プラグイン 24 個（`v0.7.0` 以降）：** autostart, cli, clipboard-manager, deep-link, dialog, fs, global-shortcut, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell, single-instance, sql, store, updater, upload, websocket, window-state。ページは元の `@tauri-apps/plugin-*` パッケージをそのまま使います。アプリは `gourirt.WithTauriPlugins` でプラグインを追加し、`gouri migrate` はこの行を自動で書きます。Stronghold は未対応です。開発ブランチでは SQLite に加え、MySQL と PostgreSQL のドライバーも選べます。[`docs/tauri-compatibility.md`](docs/tauri-compatibility.md) を参照してください。
- **ウィンドウ／オリジン別 IPC ケイパビリティ（`DisableIPC` + `IPCPolicy`）と自動 CSP：** `WindowOptions.DisableIPC` とフェイルクローズ設計の `IPCPolicy`（`DisableIPCWindows`、`Windows`・`AllowedOrigins`・`AllowedCommands`・`DeniedCommands`・`DefaultDeny` にマッチする `CapabilityRule`）を WebView ブリッジ注入と `Router` ディスパッチの双方で強制し、外部／非信頼ウィンドウを隔離します。さらに `gouri://` アセットに対して `app.security.csp` から `Content-Security-Policy` ヘッダを自動配信します。
- **3 OS 共通 WebView フックと同期クローズガード：** `WKWebView`・`WebView2`・`WebKitGTK` 横断で `OnNavigation`、`UserAgent`（アプリ単位・ウィンドウ単位）、`OnPageLoad`（`started`/`finished`/`failed`）、`OnDownload`（インターセプト + カスタム `DestinationPath` + 完了コールバック）を統一提供。同期 `onCloseRequested` の `preventDefault()` を `OnWindowCloseRequested` に結線し、`plugin:event|*` 経由のウィンドウ間 `event.emit()` / `emitTo()` ブロードキャストに対応します。
- **宣言的 `WindowOptions`・Vibrancy・メニューチェックマーク：** `WindowOptions`（`Vibrancy`、`TrafficLightPosition`、`Decorations`、`Shadow`、`Maximizable`、`Minimizable`、`Center`、`Theme`、`AlwaysOnTop`、`SkipTaskbar`、`TitleBarStyle`、`HiddenTitle`、`Transparent`、`UserAgent`、`DisableIPC`）、`MenuItem.Checked` / `Enabled`、`OnExitRequested` / `OnOpenURLs` / `OnReopen`、ネイティブ `tauri://drag-drop`、および `plugin:window|*` 制御を完備。
- **実 3 OS デスクトッププラグイン（`@tauri-apps/plugin-opener`・Clipboard・Shell・Notification）：** スキーム検証付きのゼロ CGO `@tauri-apps/plugin-opener`（`openUrl`、`openPath`、`revealItemInDir`）、3 OS 実ネイティブ `clipboard`（`NSPasteboard`、Win32 `user32.dll` Unicode クリップボード、Linux Wayland `wl-copy`/`wl-paste` & X11 `xclip`/`xsel`）、`shell`（`open`、`ShellExecuteW`、`xdg-open`）、`notification`（macOS ネイティブ、Windows PowerShell Toast、Linux `notify-send` / `gdbus` `org.freedesktop.Notifications`）に加え、`tray`、`menu`、`global-shortcut`、`autostart`、`window-state`、`deep-link`、`os`、`log`、`single-instance` を内蔵。
- **ストレージ・ファイル監視・ストリーミング・自動アップデート：** 型付き `ipc.Channel<T>` ストリーミング、生 `gouri://` バイナリ + RFC 7233 HTTP 206 Range ストリーミング、スコープ付き再帰／デバウンス／即時ファイル監視（`watch`、`watchImmediate`、`unwatch`）を備えた `plugin:fs`、`database/sql` 上のゼロ CGO `plugin:sql`、Minisign Ed25519 検証付き `plugin:updater`、`bundle.targets` に基づく `gouri build` インストーラ生成（`.dmg`、Pure Go `.deb`、`.AppImage`、NSIS `-setup.exe`、WiX `.msi` — 各 OS の CI でインストール＆アンインストールまで検証）、アップデータ成果物（`bundle.createUpdaterArtifacts`：署名済み `.app.tar.gz` またはインストーラ、`.sig`、`latest.json` — CI で `tauri-plugin-updater` 本体のコードにより検証）、`tauri signer` 互換の `gouri signer` 鍵管理、macOS Hardened Runtime 署名・公証・DMG パッケージングをサポート。
  - **アップデータの署名検証は必須です。** `tauri-plugin-updater` と同様、`pkg/plugin/updater` は Minisign 公開鍵（`plugins.updater.pubkey` または `updater.WithPublicKey`）が未設定の場合、アップデートのダウンロードを拒否します。`updater.WithoutSignatureVerification()` は、インストーラ側で独自に真正性検証を行う埋め込み用途向けの明示的な **unsafe** オプトインであり、未検証のままでは更新エンドポイントの制御者が任意コードを配布できるため、設定時には起動時に警告ログを出力します。

---

## 30 秒クイックスタート

macOS・Windows・Linux 上で Go 1.25+ があればすぐに始められます。ビルド時に Xcode・MSVC・MinGW・gcc コンパイラは不要です（Linux は実行時にシステムの `libgtk-3` と `libwebkit2gtk-4.1` を動的ロード、Windows は Microsoft Edge WebView2 を動的ロードします）。

### 1. `gouri` をインストール

```sh
# Homebrew (macOS)
brew install choism4/tap/gouri

# ワンラインインストーラ（macOS arm64、Linux amd64/arm64 ビルド済みバイナリ + go install フォールバック）
curl -fsSL https://raw.githubusercontent.com/choism4/gouri/main/scripts/install.sh | sh

# または macOS / Windows / Linux で Go から直接インストール（ゼロ CGO）
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.13.2
```

ローカルクローンから直接実行することもできます：

```sh
git clone https://github.com/choism4/gouri
cd gouri
```

### 2. アプリの作成・検証・パッケージング

```sh
# スタンドアロンの Pure Go デスクトップアプリをひな形生成
gouri init my-app

# ビルド + 実ネイティブ WebView 起動 + IPC スモーク検証（ウォーム時 1 秒未満）
gouri dev --dir ./my-app --smoke-test

# ウォッチリビルド付きでライブウィンドウを起動
gouri dev --dir ./my-app

# strip 済みネイティブバンドルをパッケージング（macOS .app、アイコン/バージョン/マニフェスト付き Windows GUI .exe、Linux ELF + .desktop）
gouri build --dir ./my-app
```

### 3. Rust Tauri からの移行

```sh
# gouri-backend/（main.go, go.mod, gouri.conf.json, backend_migrated.go）と任意の .gouri/tauri-compat/ を生成
gouri migrate ./your-tauri-app

# 自律移行用の組み込みコーディングエージェントスキルをインストール
gouri skill install
# エージェント内で実行：/tauri-to-gouri ./your-tauri-app
```

`gouri migrate` は `tauri.conf.json` / `tauri.conf.json5` および `tauri.<platform>.conf.json` オーバーレイを読み込み、Gouri 未実装の Tauri 設定キーがあればすべて警告を出力します。`gouri dev` と `gouri build` は移行済みの `beforeDevCommand`/`beforeBuildCommand` を実行し（`tauri dev` と同様に `devUrl` の待機に対応）、`--config <json|file>` マージパッチも受け付けます。

`@tauri-apps/api` のインポートと移植済みプラグインの元の npm パッケージはそのまま使います。生成された `main.go` がネイティブブリッジにプラグインを登録します。`--no-compat` は任意の JavaScript 互換パッケージの展開を省略します。同じフロントエンドで `gouri dev --dir ./gouri-backend --smoke-test` と `gouri build --dir ./gouri-backend` を実行します。

### 4. 検証ゲート（リポジトリチェックアウト）

```sh
# Gate 1：ゼロ CGO チェック + interfaces.sha256 ロック検証 + go vet + go test ./...
bash scripts/gate1.sh

# Gate 2：./examples/smoke-app ビルド + ヘッドレス WKWebView --smoke-test
bash scripts/gate2.sh

# Gate 3：ライブウィンドウ --hold 3s + System Events + screencapture 検証
bash scripts/gate3.sh
```

---

## ベンチマークと率直なトレードオフ

### 1. 実運用規模の 756 コマンドデスクトップアプリ（非公開・旧計測）

以前 Apple M4 Pro 上で同一の 756 コマンドデスクトップアプリを Rust Tauri v2 と Pure Go Gouri（Go 1.26、`CGO_ENABLED=0`）で比較した計測です。公開再現は不可で、`46f8d8838` では未再計測です。

| 指標 | Rust Tauri v2 | Gouri（Pure Go） | 差 |
| --- | --- | --- | --- |
| ビルドキャッシュ（20 worktree） | `74 GB`（`~3.7 GB × 20`、計算値） | **`185 MB`** 共有 `GOCACHE` | **`400×` 省容量** |
| クリーンビルド | `147–572 s`（`opt-level 0/1`） | **`4.60 s`**（3 回中央値） | **`32–124×` 高速** |
| 開発リロード（1 行編集） | `44–53 s`（差分） | **`1.44 s`**（3 回中央値） | **`31–37×` 高速** |

### 2. スターターペア（`examples/smoke-app` vs `benchmarks/repro/tauri-starter`）

Apple M4 Pro（12 コア、24 GiB RAM、macOS 27.0.1 `arm64`、`go1.26.0`、`rustc 1.98.1`、`cargo 1.98.1`）上で `2026-12-31` に Gouri **`46f8d8838`**（`v0.13.0-14-g46f8d8838`）と Tauri **`2.12.7`**（`tauri-plugin-fs =2.7.1`、`release`：`opt-level=3`、`strip=true`、`debug=false`、`incremental=false`、`lto=false`、`codegen-units=16`）を並べて計測しました。生データ：[`docs/benchmarks/results.json`](docs/benchmarks/results.json)、手順と負荷の注記：[`docs/benchmarks/methodology.md`](docs/benchmarks/methodology.md)。

| 指標 | Gouri | Tauri | 備考 |
| --- | ---: | ---: | --- |
| クリーンビルド（`macos-15` CI、run `52966929181`） | **27.20 s** | **154.26 s** | `5.7×` 高速（交互 5 回、クリーン `CARGO_HOME`） |
| 1 行編集の差分ビルド（ウォーム、`macos-15` CI） | **1.31 s** | **37.52 s** | `28.7×` 高速（交互 5 回） |
| strip 済みバイナリ | 20.69 MiB（`21,691,954 B`） | **11.06 MiB**（`11,595,984 B`） | **Gouri が 1.87× 大きい** |
| `.app` バンドル（`gouri build`） | 20.57 MiB（`21,568,964 B`） | —（+~18 KiB plist/icon） | **Gouri が 1.86× 大きい（+9.51 MiB）** |
| ホスト + WebKit メモリ・起動時間 | 下表参照（`benchmarks/repro/gouri-starter`） | 下表参照（`benchmarks/repro/tauri-starter`） | CI 実測（`2026-12-31`、run `52911817012`） |

#### メモリ・起動時間（`benchmarks/repro/gouri-starter` vs `benchmarks/repro/tauri-starter`、CI run `52911817012`）

`2026-12-31` に [GitHub Actions `macos-15`](https://github.com/choism4/gouri/actions/runs/52911817012)（Apple M1 VM、3 コア、7 GiB RAM、交互順で各 10 回有効計測、同一ページ、最初の ping がバックエンドに到達した時点で計測、3 秒後にメモリ記録）で Gouri **`14bc389`**（`v0.13.0` + 以降 26 コミット）と Tauri **`2.12.7`** を計測しました。**メモリフットプリント（memory footprint）**は macOS アクティビティモニタが表示する値で、主指標として使用します。**Tauri の方がメモリ使用量は少ないです。**

| 指標 — 中央値（最小〜最大） | Gouri（`gouri-starter`） | Tauri（`tauri-starter`） | 差 |
| --- | ---: | ---: | --- |
| メモリフットプリント（アプリ + WebKit） | 65.98 MiB（65.02〜67.06） | **55.0 MiB**（54.09〜55.06） | **Gouri が 1.20× 多い** |
| メモリフットプリント（アプリ本体のみ） | 26.5 MiB（26〜27） | **17.0 MiB**（17〜17） | **Gouri が 1.56× 多い** |
| RSS（アプリ + WebKit） | 158.58 MiB（149.05〜159.36） | **136.75 MiB**（131.75〜141.78） | **Gouri が 1.16× 多い** |
| 最初の ping までの起動時間 | 1.39 s（1.27〜1.48） | **1.29 s**（1.23〜1.37） | 下の位置別中央値参照 |

起動時間は双方とも 2 群に分かれます（自身の直後に起動すると他アプリの直後より約 0.12 s 速い）。同一位置（`order_in_round`）で比べると 1 番手 `1.28 s` vs `1.23 s`（`+0.045 s`）、2 番手 `1.40 s` vs `1.35 s`（`+0.046 s`）で、**ほぼ同じだがこのマシンでは Gouri がわずかに遅い**という結果です。絶対時間は小型 VM のものなので他マシンの時間とは比較しないでください。（上のビルド・`20.57 MiB` サイズ表は `examples/smoke-app` を使用。）

#### worktree ビルドキャッシュ（スターターペア、release）

| worktree | Gouri 共有 `GOCACHE`（実測） | Tauri worktree 別 `target/` | 倍率 | Tauri 共有 `CARGO_TARGET_DIR` |
| ---: | ---: | ---: | ---: | ---: |
| 1 | **282.35 MiB** | `0.813 GiB`（`832.40 MiB`） | `2.9×` | `0.813 GiB`（`832.36 MiB`） |
| 3 | — | `2.439 GiB`（実測） | — | **`0.813 GiB`**（`65.05 s` wall） |
| 5 | **284.16 MiB** | `4.06 GiB` *（計算値 `5×`）* | `14.6×` | — |
| 20 | **290.95 MiB** | `16.26 GiB` *（計算値 `20×`）* | **`57×`** | —（共有時 `2.9×`） |

Gouri は 20 個の git worktree をすべて実ビルド済み（`wt-2..20` 増分 `+8.61 MiB`、並列 20 wall `127.83 s`）。Tauri は 3 個を実ビルドし 5 個・20 個は計算値。`CARGO_TARGET_DIR` 共有で 20 個あたり `~15.4 GiB` 削減できますが、Cargo のロックにより並列ビルドが直列化されます（並列 3 個 `65.05 s` vs 単体クリーン `37.86 s`）。

### 3. 旧スターター計測値（`v0.1.0-bootstrap`、`2026-12-06`、未再計測）

`--smoke-test` `0.631 s`（macOS）、`gate1` `0.329 s`、1 MiB `gouri://` fetch `1.00 ms`、4 MiB ルータ `6.917 µs`、クロスコンパイル `linux/amd64` `93.8 ms` / `windows/amd64` `96.8 ms`、strip 済みバイナリ `7.50 MiB`。（旧単一プロセス RSS は `docs/benchmarks/results.json` の履歴のみ保持。）

### ローカルでの再現

```sh
git clone https://github.com/choism4/gouri && cd gouri
bash benchmarks/repro/bench.sh

# スターターペアと worktree キャッシュ
python3 benchmarks/repro/compare-pair.py --name starter --work-dir /path/to/scratch \
  --out-json results/starter.json --runs 3 --gouri-dir . --gouri-pkg ./examples/smoke-app \
  --gouri-edit examples/smoke-app/main.go --tauri-dir benchmarks/repro/tauri-starter \
  --tauri-edit src/main.rs --tauri-bin tauri-starter
WORKTREES=20 TARGET=./examples/smoke-app bash benchmarks/repro/worktree-cache.sh
APP_DIR=. MANIFEST_REL=benchmarks/repro/tauri-starter/Cargo.toml WORKTREES=3 \
  CARGO_PROFILE=release bash benchmarks/repro/tauri-worktree-cache.sh
```

### 現時点で Rust Tauri v2 や Wails v2 が優位な領域

1. **モバイル対応とエコシステムの成熟度（Tauri v2 / Wails v2）。** Tauri v2 は iOS・Android に対応し、双方ともより広いプラグインエコシステムを持っています。
2. **より小さいスターターバイナリ（Tauri）。** Tauri の strip 済みバイナリは **11.06 MiB**、Gouri `.app` は **20.57 MiB**（**1.86× 大きい**）。Go ランタイム・GC・リフレクションと `v0.6.0` のウィンドウコードのためです。
3. **より少ないメモリ使用量（Tauri）。** `macos-15` CI（[run `52911817012`](https://github.com/choism4/gouri/actions/runs/52911817012)、`2026-12-31`、`v0.13.0` + 以降 26 コミット、`gouri-starter` vs `tauri-starter`）では Tauri の方がメモリ使用量が少ないです。アクティビティモニタのメモリフットプリントはアプリ + WebKit **65.98 MiB** vs **55.0 MiB**（**1.20× 多い**）、アプリ本体のみ **26.5 MiB** vs **17.0 MiB**（**1.56× 多い**）、RSS は **158.58 MiB** vs **136.75 MiB**（**1.16× 多い**）。起動時間はほぼ同じで、このマシンでは Gouri がわずかに遅いです。
4. **1 worktree・共有 `target/` キャッシュ（Tauri）。** 1 worktree または `CARGO_TARGET_DIR` 共有時の差は `57×` や `100×` ではなく `2.9×` です。
5. **ゼロ GC の CPU バウンド演算（Tauri）。** 数値・DSP・コーデック処理では GC のない LLVM が一般に **2–5×** 優位です。

---

## アーキテクチャ

```text
gouri/
├── cmd/gouri/                    # CLI：init, dev (--smoke-test / watch), build, migrate, signer, skill
├── pkg/
│   ├── core/                     # ロック済み契約（interfaces.go + interfaces.sha256）＆設定ロード
│   ├── runtime/                  # プラットフォーム中立 App ファクトリ＆メインスレッドディスパッチャ
│   │   ├── darwin/               # Pure Go macOS AppKit & WKWebView ランタイム（purego + objc/）
│   │   ├── windows/              # Pure Go Windows Win32 & WebView2 ランタイム（syscall COM vtables）
│   │   └── linux/                # Pure Go Linux GTK3 & WebKitGTK 4.1 ランタイム（purego）
│   ├── ipc/                      # Router, IPCPolicy ケイパビリティ, BindStruct リフレクション, Channel<T>, BinaryRegistry, bridge.js, .d.ts 生成
│   ├── protocol/                 # gouri:// カスタムスキームルータ, 自動 CSP 配信, FSAssetProvider, DevProxyProvider
│   ├── plugin/                   # ゼロ CGO プラグイン：window, event, opener, fs (+watch), sql, dialog, clipboard, shell, path, app, process, os, tray, menu, global-shortcut, autostart, window-state, deep-link, notification, single-instance, updater
│   ├── minisign/                 # tauri signer 互換の Pure Go Minisign Ed25519 鍵・署名
│   └── migrate/                  # Tauri v2 設定・ケイパビリティ・Rust コマンドスキャナ／Go コード生成
├── js/
│   ├── @gouri-apps/api/          # ネイティブ Gouri JS/TS IPC・イベント・バイナリ SDK
│   └── @gouri-apps/tauri-compat/ # @tauri-apps/* 互換ドロップインシム
├── examples/smoke-app/           # エンドツーエンド Pure Go リファレンスアプリ（macOS / Windows / Linux）
├── skills/                       # 組み込み tauri-to-gouri / gouri-maintainer エージェントスキル
└── scripts/                      # gate1.sh, gate2.sh, gate3.sh, install.sh, benchmark/run.sh
```

| ターゲット | コンパイル（`CGO_ENABLED=0`） | ネイティブランタイム（`v0.4.0` 以降；現行 `v0.13.2`） |
| --- | --- | --- |
| macOS（`arm64` Apple Silicon） | 検証済み（`macos-15` CI で `27.20 s` クリーン / `1.31 s` 差分） | **CI で検証済み**（`AppKit` + `WKWebView` via `purego`） |
| Windows（`amd64`, `arm64`） | 検証済み（MSVC/MinGW 不要） | **CI で検証済み**（`amd64`；`Win32` + `WebView2 158` via Pure Go `syscall` COM；`0.80 s` スモークテスト） |
| Linux（`amd64`, `arm64`） | 検証済み（gcc/`pkg-config` 不要） | **実機検証済み**（`GTK3` + `WebKitGTK 4.1` via `purego`；HTTP 206 Range 検証済み） |

---

## コントリビュートとセキュリティ

[`CONTRIBUTING.md`](CONTRIBUTING.md)、[`SECURITY.md`](SECURITY.md)、および [インタラクティブ公式サイト](https://choism4.github.io/gouri/) をご覧ください。[`scripts/gate1.sh`](scripts/gate1.sh) と [`skills/gouri-maintainer/SKILL.md`](skills/gouri-maintainer/SKILL.md) は次の 4 つの不変条件を強制します：

1. **ゼロ CGO（`CGO_ENABLED=0`）。** `import "C"` およびネイティブ C/C++ ビルド依存を禁止。
2. **ロックされたコア契約。** [`pkg/core/interfaces.go`](pkg/core/interfaces.go) は常に [`pkg/core/interfaces.sha256`](pkg/core/interfaces.sha256) と一致している必要があります。
3. **バイナリペイロードを JSON に載せない。** 生バイト列は `pkg/ipc.BinaryRegistry` と `gouri://*/binary/*` 経由で転送します。
4. **コアプラグインは最小限に保つ。** 組み込みプラグインは OS プリミティブに集中し、業務ロジックは `BindStruct` サービスや外部 `plugin.Plugin` パッケージに配置します。

---

## Star 推移

[![Star History Chart](https://api.star-history.com/svg?repos=choism4/gouri&type=Date)](https://www.star-history.com/#choism4/gouri&Date)

Gouri がディスク容量やビルド時間の節約に役立ったら、ぜひ [GitHub](https://github.com/choism4/gouri) で ⭐ をお願いします！
