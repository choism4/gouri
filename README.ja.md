# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

[English](README.md) · [한국어](README.ko.md) · **日本語** · [简体中文](README.zh-CN.md) · [公式サイト](https://choism4.github.io/gouri/)

[![Release](https://img.shields.io/github/v/release/choism4/gouri?style=flat-square&color=10b981)](https://github.com/choism4/gouri/releases) [![v0.8.1](https://img.shields.io/badge/version-v0.8.1-0284C7?style=flat-square)](https://github.com/choism4/gouri/releases) [![Go Reference](https://pkg.go.dev/badge/github.com/choism4/gouri.svg)](https://pkg.go.dev/github.com/choism4/gouri) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE) [![CGO_ENABLED=0](https://img.shields.io/badge/CGO__ENABLED-0-10b981?style=flat-square)](CONTRIBUTING.md) [![Platforms](https://img.shields.io/badge/OS-macOS%20%7C%20Windows%20%7C%20Linux-zinc?style=flat-square)](#アーキテクチャ) [![GitHub Stars](https://img.shields.io/github/stars/choism4/gouri?style=flat-square)](https://github.com/choism4/gouri/stargazers) [![Live Site](https://img.shields.io/badge/Site-choism4.github.io%2Fgouri-10b981?style=flat-square)](https://choism4.github.io/gouri/)

> デスクトップでは cgo を使用しません。[モバイル実験](mobile/README.md)のみ cgo ブリッジを使用します。

**スタンドアロンの Pure Go デスクトップアプリ実行環境（CGOなし / ゼロCGO）— Rust Tauri 代替・Wails CGOなし選択肢として 100× 以上軽量なキャッシュを実現。** 肥大化する `target/` ではなくネイティブデスクトップアプリそのものを Pure Go で高速にビルド：サブ秒のインクリメンタルビルド、並列 worktree 間で共有する単一 `GOCACHE`、完全ゼロ CGO、`gouri://` 生バイナリストリーミング、そしてエージェントネイティブな `--smoke-test` 実 WebView 検証を備えています。インタラクティブな [Worktree キャッシュ＆ビルド計算機](https://choism4.github.io/gouri/) もお試しください。

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri は `CGO_ENABLED=0` のまま Go から各 OS のネイティブ WebView を直接呼び出します：macOS は [`ebitengine/purego`](https://github.com/ebitengine/purego) 経由の `AppKit`/`WKWebView`、Windows は Pure Go `syscall` COM vtable 経由の `Win32`/`WebView2`、Linux は `purego` 経由の `GTK3`/`WebKitGTK`（`4.1`）。外部 Go モジュール依存は 2 つのみで、ビルド時に Rust・Xcode・MSVC・MinGW・gcc のいずれも不要です。Apple M4 Pro（ウォーム `GOCACHE`）環境では、スターターアプリ（`examples/smoke-app`、`v0.1.0-bootstrap`・2026-12-06 計測・再計測予定 — 詳細はベンチマーク参照）のインクリメンタルビルドが `0.240 s`、756 コマンド規模のアプリでも `1.44 s` で完了し、`vet` + `test` + 実 WebView IPC 検証のフルループが 1 秒未満（macOS `0.960 s`、Windows 実機スモークテスト `0.80 s`）で終わります。

> **ステータス（`v0.8.1` — `v0.4.0` 以降 3 OS ケイパビリティ分離・WebView フック・Tauri v2 デスクトップ互換性）：** `v0.6.0` でウィンドウのコードが新しくなりました。GitHub の **macOS**（`arm64`・`amd64`、`WKWebView`）、**Windows**（`amd64`、`WebView2`）、**Linux**（`amd64`、`WebKitGTK 4.1`）のマシンと Ubuntu `arm64` マシンで、実際のウィンドウを開いて検証しています。手元の Mac と Windows PC での以前の検証は、変更前のコードによるものです。すべて `CGO_ENABLED=0` の Pure Go（`Go stdlib + ebitengine/purego + golang.org/x/net`、外部依存 2 つ）で動作し、ウィンドウ／オリジン単位の IPC ケイパビリティ（`DisableIPC` + `IPCPolicy`）、3 OS 統一のナビゲーション／ダウンロード／ライフサイクル WebView フック、自動 CSP 配信、ゼロ CGO の Tauri v2 互換プラグインを内蔵しています。

---

## なぜ Gouri なのか？

![Gouri Hero Demo](docs/assets/demo.gif)

1. **共有 `GOCACHE` 1 つ、Rust も C ツールチェーンも不要。** macOS `AppKit`/`WKWebView`（`purego`）、Windows `Win32`/`WebView2`（Pure Go `syscall` COM vtable）、Linux `GTK3`/`WebKitGTK`（`purego`）を `CGO_ENABLED=0` で直接バインド。ビルド時に Xcode・MSVC・MinGW・gcc は一切不要です。20 個の並列エージェント worktree でも、`74 GB` 分の `target/` を複製する代わりに単一の `185 MB` `GOCACHE` を共有できます（756 コマンドアプリ、Apple M4 Pro 計測。下の各ショーケースのキャッシュ容量はアプリ規模ごとに異なります）。
2. **実 WebView の検証を 1 秒未満で完結。** `gouri dev --smoke-test` はアプリをビルドし、本物のネイティブ WebView（`WKWebView` / `WebView2` / `WebKitGTK`）を起動して JSON IPC、`gouri://` バイナリ + HTTP 206 Range、プラグイン動作を確認したうえで構造化 JSON（`"smoke.pass"`）を出力し、終了コード `0` で終了します（macOS **0.631 s** [`v0.1.0-bootstrap`, 2026-12-06, 再計測予定]、Windows **0.80 s**）。
3. **`gouri://` による生バイナリストリーミング。** `pkg/ipc.BinaryRegistry` は各 OS のカスタムスキームハンドラ（`WKURLSchemeHandler`、`WebView2` `WebResourceRequested`、`WebKitGTK` URI スキーム）を通じて `[]byte` を JSON や base64 のオーバーヘッドなしでそのまま `ArrayBuffer` へ届け、RFC 7233 HTTP 206 Range にも対応します。macOS では 1 MiB の WebView fetch が `performance.now()` タイマー下限の **1.00 ms** に到達し、インプロセス `pkg/protocol` ルーティングは 4 MiB を中央値 **6.917 µs** で処理します。
4. **Rust Tauri からの移行でもフロントエンドは無改変。** `gouri migrate` が `tauri.conf.json`、capabilities、Rust の `#[tauri::command]` シグネチャを解析して `gouri.conf.json`・Go バインディング・起動可能な `package main` バックエンドを生成し、`@gouri-apps/tauri-compat` が `@tauri-apps/*` API をシムします。Web UI を書き直さずに移行できます。

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## 公開・検証可能な移行ショーケース（クローンして再現可能）

> **公開 MIT ショーケース全 4 本を Gouri `v0.4.0` へアップグレード済み：** [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)（`160k★`）、[`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（`10.4k★`）、[`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（`9.6k★`）、[`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)（`1.3k★`）のすべてで **3 OS `CGO_ENABLED=0` コンパイル**（`darwin` / `windows` / `linux`）と **ウィンドウ別ケイパビリティ境界**（`DisableIPC` + `IPCPolicy`）を検証済みです。各表のビルド時間・キャッシュ容量はそれぞれのアプリを Apple M4 Pro（スロットリングなし 12 コア）で個別計測した値であり、756 コマンドアプリのヘッドライン値や他アプリ同士と一致するものではありません。
>
> 以下のショーケースのビルド・サイズの数値は `v0.4.0` で計測したものです。`v0.6.0` でビルドしたアプリは約 10 MB 大きくなります。ウィンドウのコードが Tauri のコード全体を Go に移植したものに変わったためです。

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

### OpenPencil（`open-pencil/open-pencil`、10.4k★ MIT オープンソース Figma 代替）

[`open-pencil/open-pencil`](https://github.com/open-pencil/open-pencil)（57 macOS Tauri コマンド、Vue + CanvasKit WebGL/WASM デザインエディタ）を 100% Pure Go（`CGO_ENABLED=0`）で [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（`v0.4.0` 対応・3 OS `CGO_ENABLED=0` ビルド＆ウィンドウ別ケイパビリティ境界検証済み）へ移行。**`src/` 0 行変更**で **57/57 コマンド移植**（`pkg/plugin/menu` ネイティブメニュー、`pkg/plugin/updater` Minisign アップデータ、macOS システムフォント 522 種、`.fig` zstd 圧縮、バイナリ IPC チャネルを含む）：

![OpenPencil running live on macOS WKWebView with Pure Go Gouri](docs/assets/open-pencil-gouri-live.png)

| 計測項目（Apple M4 Pro、スロットリングなし 12 コア） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 比較 |
| --- | ---: | ---: | --- |
| クリーン Release ビルド（strip 済み） | `236.87 s` | **`4.01 s`** | **`59.1×` 高速** |
| クリーン Debug ビルド | `56.66 s` | **`4.20 s`** | **`13.5×` 高速** |
| 1 行編集のインクリメンタルビルド | `3.32 s` | **`0.54 s`** | **`6.1×` 高速** |
| 20 worktree キャッシュ（`20 × target/` vs 共有 `GOCACHE`） | `134.5 GiB` | **`256.1 MiB`** | **ディスク `538×` 削減** |
| strip 済み Release バイナリ | `12.65 MiB` | **`8.11 MiB`** | **`1.56×` 軽量** |
| コマンド＆UI 互換性 | `57` コマンド | **`57/57` 移植 · `src/` 変更 `0`** | UI 書き直しゼロ |

### NeoHtop（`Abdenasser/neohtop`、9.6k★ MIT Tauri v2 アプリ）

[`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop)（18 Tauri コマンド、SvelteKit + リアルタイム CPU/メモリ/GPU/プロセス監視）を 100% Pure Go（`CGO_ENABLED=0`）で [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（`v0.4.0` 対応・3 OS `CGO_ENABLED=0` ビルド＆ウィンドウ別ケイパビリティ境界検証済み）へ移行。**`src/` 0 行変更**で **18/18 コマンド移植**（Mach/libproc テレメトリ、IOKit Apple Silicon GPU 統計、`NSWorkspace` ネイティブアプリアイコン、`NSStatusBar` トレイ常駐を含む）：

![NeoHtop running live on macOS WKWebView with Pure Go Gouri](docs/assets/neohtop-gouri-live.png)

| 計測項目（Apple M4 Pro、スロットリングなし 12 コア） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 比較 |
| --- | ---: | ---: | --- |
| クリーン Release ビルド（strip 済み） | `99.47 s` | **`4.10 s`** | **`24.3×` 高速** |
| クリーン Debug ビルド | `37.36 s` | **`4.36 s`** | **`8.6×` 高速** |
| 1 行編集のインクリメンタルビルド | `5.54 s` | **`0.39 s`** | **`14.3×` 高速** |
| 20 worktree キャッシュ（`20 × target/` vs 共有 `GOCACHE`） | `77.6 GiB` | **`245.9 MiB`** | **ディスク `323×` 削減** |
| コマンド＆UI 互換性 | `18` コマンド | **`18/18` 移植 · `src/` 変更 `0`** | UI 書き直しゼロ |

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

> **公開 MIT ショーケース全 4 本で `v0.4.0` 検証済み：** CC Switch（`160k★`）、OpenPencil（`10.4k★`）、NeoHtop（`9.6k★`）、ApiArk（`1.3k★`）はいずれも Gouri `v0.4.0` にアップグレード済みで、**3 OS `CGO_ENABLED=0` コンパイル**（`darwin` / `windows` / `linux`）と **ウィンドウ別ケイパビリティ境界**（`DisableIPC` + `IPCPolicy`）を検証しています。上記ビルド時間・キャッシュ容量は Apple M4 Pro での計測結果です。

---

## Wails v2・Rust Tauri v2・Electron との比較

| 比較軸 | Gouri（Pure Go / CGOなし） | Wails v2（Go + Cgo） | Rust Tauri v2 | Electron |
| --- | --- | --- | --- | --- |
| **Cgo / ネイティブコンパイラ要件** | **不要**（`CGO_ENABLED=0` — Xcode/MSVC/MinGW/gcc 不要） | 必要（Cgo + Xcode / gcc / MinGW） | 必要（Rust + Cargo + C リンカ） | 不要（Node + Chromium） |
| **共有ビルドキャッシュ（20 worktree、756 コマンドアプリ、Apple M4 Pro）** | **`185 MB`** 共有 `GOCACHE` | Go + Cgo 共有キャッシュ（約 300–600 MB、参考範囲） | **`~74 GB`**（worktree 毎の `target/`） | worktree 毎の `node_modules` |
| **クリーンビルド（スターター `examples/smoke-app`）** | **`3.44 s`**（空 `GOCACHE`、`v0.1.0-bootstrap`, 2026-12-06, 再計測予定） | `5–15 s`（Cgo + ヘッダ） | `45–180 s`（`cargo tauri build`） | `10–45 s`（バンドラ） |
| **開発リロード（1 行編集）** | **`0.24 s`** スターター（`v0.1.0-bootstrap`）· **`1.44 s`**（756 コマンド） | `1–4 s`（Cgo 再リンク） | `2–12 s` スターター · `44–53 s`（756 コマンド） | `0.5–3 s`（JS 再ビルド） |
| **ランタイムコア** | **`Go stdlib + ebitengine/purego + golang.org/x/net`**（外部依存 `2`、3 OS ゼロ CGO） | Go + Cgo ネイティブ OS バインディング | Rust `wry` / `tao` ランタイム | Chromium + Node.js ランタイム |
| **スターターバンドル容量（macOS `.app`）** | **`18.57 MiB`** strip 済み `.app`（`v0.1.0-bootstrap`, 2026-12-06, 再計測予定） | `8–15 MiB` | `3–10 MiB` | `120–200+ MiB` |
| **組み込みエージェント `--smoke-test`** | **あり**（macOS `0.63 s` [`v0.1.0-bootstrap`] · Windows `0.80 s` · Linux `xvfb-run`） | なし（外部 WebDriver） | なし（`tauri-driver` / WebDriver） | なし（Playwright 等） |
| **Tauri v2 フロントエンド互換性** | **あり**（`@tauri-apps/api` + 公式プラグインシム、`src/` 変更 0） | なし（Wails JS ランタイム） | ネイティブ（`@tauri-apps/api`） | なし（Electron preload/IPC） |
| **デスクトップ＆プラグイン互換性（`v0.4.0` 以降；現行 `v0.8.1`）** | **デスクトップ機能**（ウィンドウ/オリジン別 `IPCPolicy` + `DisableIPC`、自動 CSP、3 OS `OnNavigation`/`UserAgent`/`OnPageLoad`/`OnDownload`、ウィンドウ間 `event.emit()`、`opener`、`tray`、`menu` チェックマーク、`vibrancy`、ショートカット、`autostart`、`window-state`、`deep-link`、`updater`、`fs` ウォッチ、`sql`、`os`、実 3 OS `clipboard`/`shell`/`notification`、`single-instance`、`ipc.Channel`、Hardened Runtime/公証/DMG） | コアデスクトップ + メニュー/ダイアログ | 公式 + コミュニティプラグイン全般 | デスクトップ全般 + Node エコシステム |
| **クロスプラットフォームランタイム（`v0.4.0` 以降；現行 `v0.8.1`）** | **macOS・Windows・Linux**（3 OS とも CI の実ウィンドウで検証済み、`CGO_ENABLED=0`） | 成熟（macOS・Windows・Linux） | 成熟（macOS・Windows・Linux・iOS・Android） | 成熟（macOS・Windows・Linux） |

> **率直なトレードオフ：** Rust Tauri v2 と Wails v2 には長年の本番運用実績と広いサードパーティプラグインエコシステムがあり、Tauri v2 は iOS・Android モバイルもサポートします。Gouri `v0.8.1`（`v0.4.0` 以降デスクトップ機能互換）は、C/C++ ツールチェーン不要の `CGO_ENABLED=0` で macOS（`WKWebView`）・Windows（`WebView2`）・Linux（`WebKitGTK 4.1`）の CI 検証済みバックエンド、ウィンドウ／オリジン別 IPC ケイパビリティ、3 OS WebView フック、組み込み Tauri v2 デスクトッププラグインを提供します。CGO なしビルド、サブ秒のコンパイル＆検証ループ、並列エージェント worktree での単一 `GOCACHE` 共有、あるいは Tauri v2 からの Pure Go 移行パスを重視する場合に Gouri を選んでください。

### 新機能＆Tauri v2 デスクトップ互換性（`v0.4.0` 以降；現行リリース `v0.8.1`、すべて `CGO_ENABLED=0`）

すべての組み込みデスクトッププリミティブが `CGO_ENABLED=0` でコンパイルされ、対応する `@gouri-apps/tauri-compat` JS/TS バインディングを同梱しています（移行元 `src/` の変更は `0` 行）：

- **`v0.8.1` の Tauri 移行**では起動時のウィンドウ、トレイアイコン、camelCase の引数、IPC チャネルを維持します。[対応範囲](docs/tauri-compatibility.md)をご確認ください。
- **`v0.8.0` のインストーラー** — `gouri build` は RPM に対応し、Tauri の NSIS と WiX のテンプレートを使用します。AppImage には GTK 3 と WebKitGTK が含まれます。
- **Rust のコードから Go に移植した Tauri 公式プラグイン 24 個（`v0.7.0` 以降）：** autostart, cli, clipboard-manager, deep-link, dialog, fs, global-shortcut, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell, single-instance, sql, store, updater, upload, websocket, window-state。ページは元の `@tauri-apps/plugin-*` パッケージをそのまま使います。アプリは `gourirt.WithTauriPlugins` でプラグインを追加し、`gouri migrate` はこの行を自動で書きます。stronghold と、sql の MySQL・PostgreSQL は移植していません。[`docs/tauri-compatibility.md`](docs/tauri-compatibility.md) を参照してください。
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
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.8.1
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
# gouri-backend/（main.go, go.mod, gouri.conf.json, Go バインディング）+ .gouri/tauri-compat/ を生成
gouri migrate ./your-tauri-app

# 自律移行用の組み込みコーディングエージェントスキルをインストール
gouri skill install
# エージェント内で実行：/tauri-to-gouri ./your-tauri-app
```

`gouri migrate` は `tauri.conf.json` / `tauri.conf.json5` および `tauri.<platform>.conf.json` オーバーレイを読み込み、Gouri 未実装の Tauri 設定キーがあればすべて警告を出力します。`gouri dev` と `gouri build` は移行済みの `beforeDevCommand`/`beforeBuildCommand` を実行し（`tauri dev` と同様に `devUrl` の待機に対応）、`--config <json|file>` マージパッチも受け付けます。

フロントエンドのエイリアスを手動設定する場合は、`vite.config.ts` と `tsconfig.json` で `@tauri-apps/api`、`@tauri-apps/api/core`、`@tauri-apps/api/event`、`@tauri-apps/plugin-opener`、`@tauri-apps/plugin-dialog`、`@tauri-apps/plugin-fs`、`@tauri-apps/plugin-clipboard-manager` を `./.gouri/tauri-compat` に向け、`gouri dev --dir ./gouri-backend --smoke-test` と `gouri build --dir ./gouri-backend` を実行します。

### 4. 検証ゲート（リポジトリチェックアウト）

```sh
# Gate 1：ゼロ CGO チェック + interfaces.sha256 ロック検証 + go vet + go test ./...（0.329 s）
bash scripts/gate1.sh

# Gate 2：./examples/smoke-app ビルド + ヘッドレス WKWebView --smoke-test（0.631 s）
bash scripts/gate2.sh

# Gate 3：ライブウィンドウ --hold 3s + System Events + screencapture 検証
bash scripts/gate3.sh
```

---

## ベンチマークと率直なトレードオフ

単位について：元の計測が二進単位の項目には `MiB`/`GiB` を使用し、756 コマンドアプリのヘッドラインキャッシュ値は原計測通り十進 `MB`/`GB` で記載しています。以下の全数値に対象アプリ・マシン環境・計測バージョンまたは計測日を明記しています。

### 1. 実運用規模の 756 コマンドデスクトップアプリ

Apple M4 Pro 上で同一の 756 コマンドデスクトップアプリを Rust Tauri v2 と Pure Go Gouri（Go 1.26、`CGO_ENABLED=0`）で並べて実測：

| 指標 | Rust Tauri v2 | Gouri（Pure Go） | 差 |
| --- | --- | --- | --- |
| ビルドキャッシュ（20 worktree） | `74 GB`（`~3.7 GB × 20`） | **`185 MB`** 共有 `GOCACHE` | **`400×` 省容量** |
| クリーンビルド | `147–572 s` *（opt-level 0/1）* | **`4.60 s`** *（3 回中央値）* | **`32–124×` 高速** |
| 開発リロード（1 行編集） | `44–53 s` *（インクリメンタル）* | **`1.44 s`** *（3 回中央値）* | **`31–37×` 高速** |

### 2. 最小スターターアプリ（`examples/smoke-app`）

Apple M4 Pro（12 コア、24 GiB RAM、macOS `arm64`、`go1.26.0`、`CGO_ENABLED=0`）上で Gouri **`v0.1.0-bootstrap`（2026-12-06 計測）** により取得し [`docs/benchmarks/results.json`](docs/benchmarks/results.json) に記録した値です。現行 `v0.8.1` より前の計測であり **再計測予定（pending re-measurement）** のため、引用箇所ごとに計測バージョンを明示しています。Tauri と Electron の列は同一マシン計測ではなく一般的な公開参考レンジです。

| 指標 | Gouri `v0.1.0-bootstrap`（2026-12-06 計測・再計測予定） | Tauri v2（参考） | Electron（参考） |
| --- | --- | --- | --- |
| クリーンビルド | **3.440 s**（空 `GOCACHE`、`-s -w`） | 45–180 s（`cargo tauri build`） | 10–45 s（バンドラ） |
| インクリメンタルビルド（1 行編集） | **0.240 s**（ウォーム `GOCACHE`） | 2–12 s（`rustc` 差分 + リンク） | 0.5–3 s（JS 再ビルド） |
| 検証ループ（ビルド + WebView + IPC） | **0.631 s**（`Gate 2`）/ **0.960 s**（`Gate 1+2`） | 5–20 s | 3–12 s |
| strip 済み `.app` バンドル | **18.57 MiB**（`19,477,172` B） | **3–10 MiB** | 120–200+ MiB |
| ホストプロセス RSS（macOS） | **115.03 MiB** *（インプロセス AppKit/WebKit）* | **8–20 MiB** | 150–300+ MiB |
| ランタイムコア | **`Go stdlib + ebitengine/purego + golang.org/x/net`**（外部依存 `2`） | Rust `wry` + `tao` | Chromium + Node.js |
| 1 MiB `gouri://` fetch（`WKWebView`） | **1.00 ms**（`ArrayBuffer`） | — | — |
| 4 MiB `pkg/protocol` ルータ | **6.917 µs** 中央値 | — | — |
| クロスコンパイル（`CGO_ENABLED=0`） | `linux/amd64` **93.8 ms** · `windows/amd64` **96.8 ms** | 対象リンカ/SDK 要 | 対象パッケージャ要 |

`gouri build` による strip 済み `.app` パッケージングは内部ビルド時間 **206 ms**（経過時間 **233.4 ms**、`v0.1.0-bootstrap`・2026-12-06 計測・再計測予定）です。

### ローカル環境での再現（10 秒未満）

クリーンビルド時間、1 行編集インクリメンタルビルド、`GOCACHE` 容量、strip 済みバイナリ／`.app` サイズ、`gouri dev --smoke-test` 所要時間、および `CGO_ENABLED=0` クロスコンパイル時間（`linux/amd64`・`windows/amd64`）を手元のマシンで誰でも直接検証できます：

```sh
git clone https://github.com/choism4/gouri && cd gouri
bash benchmarks/repro/bench.sh
```

結果は Markdown テーブルとして出力され、`benchmarks/repro/last_run.json`（gitignore 対象）にも保存されます。

### 現時点で Rust Tauri v2 や Wails v2 が優位な領域

1. **モバイル対応とエコシステムの成熟度（Tauri v2 / Wails v2）。** Tauri v2 はデスクトップに加えて iOS・Android にも対応しており、Tauri v2・Wails v2 ともに長年の本番実績と充実したコミュニティプラグインエコシステムを備えています。
2. **最小バイナリサイズ（Tauri）。** 最小構成の Tauri v2 アプリは **3–6 MiB** 程度に収まります。Gouri の strip 済み macOS `.app` は Go ランタイム・GC・リフレクションメタデータの分 **18.57 MiB**（`v0.1.0-bootstrap`・2026-12-06 計測・再計測予定）になります。
3. **アイドル時のホスト RSS（Tauri）。** WebKit がウィンドウをマップする前の Rust バックエンド RSS は **8–20 MiB** です。一方 Gouri の macOS ホストプロセスは、`WKWebView` 起動および 1 MiB 転送後の RSS が **115.03 MiB** です（Cocoa/AppKit/WebKit フレームワークとバッキングストアが Go ヒープと同一プロセス内に常駐するため）。
4. **ゼロ GC の CPU バウンドな Rust プラグインと厳密な P99 ループ（Tauri）。** 重い数値計算・DSP・コーデック処理など GC 停止を避けたいタイトなループでは、LLVM ネイティブコードが一般に **2–5×** 優位です。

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

| ターゲット | コンパイル（`CGO_ENABLED=0`） | ネイティブランタイム（`v0.4.0` 以降；現行 `v0.8.1`） |
| --- | --- | --- |
| macOS（`arm64` Apple Silicon） | 検証済み（`3.440 s` クリーン / `0.240 s` 差分、スターター `v0.1.0-bootstrap`, 2026-12-06, 再計測予定） | **CI で検証済み**（`AppKit` + `WKWebView` via `purego`） |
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
