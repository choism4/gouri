# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

[English](README.md) · [한국어](README.ko.md) · [日本語](README.ja.md) · **简体中文** · [官网与计算器](https://choism4.github.io/gouri/)

[![Release](https://img.shields.io/github/v/release/choism4/gouri?style=flat-square&color=10b981)](https://github.com/choism4/gouri/releases) [![v0.13.2](https://img.shields.io/badge/version-v0.13.2-0284C7?style=flat-square)](https://github.com/choism4/gouri/releases) [![Go Reference](https://pkg.go.dev/badge/github.com/choism4/gouri.svg)](https://pkg.go.dev/github.com/choism4/gouri) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE) [![CGO_ENABLED=0](https://img.shields.io/badge/CGO__ENABLED-0-10b981?style=flat-square)](CONTRIBUTING.md) [![Platforms](https://img.shields.io/badge/OS-macOS%20%7C%20Windows%20%7C%20Linux-zinc?style=flat-square)](#架构设计) [![GitHub Stars](https://img.shields.io/github/stars/choism4/gouri?style=flat-square)](https://github.com/choism4/gouri/stargazers) [![Live Site](https://img.shields.io/badge/Site-choism4.github.io%2Fgouri-10b981?style=flat-square)](https://choism4.github.io/gouri/)

> 桌面端不使用 cgo。仅[移动端实验](mobile/README.md)使用 cgo 桥接。

**独立的纯 Go 零 CGO 桌面应用运行时与 Go WebView 框架 — 轻量级 Rust Tauri 替代方案，编译缓存轻 100× 以上。** 用纯 Go（`CGO_ENABLED=0`）直接构建原生桌面应用，彻底告别庞大的 `target/` 目录：亚秒级增量编译、多并行 worktree 共享同一份 `GOCACHE`、零 Cgo 依赖、原生 `gouri://` 二进制流式传输，以及面向编码 Agent 的内置 `--smoke-test` 真实 WebView 验证。欢迎体验在线交互式 [Worktree 缓存与构建计算器](https://choism4.github.io/gouri/)。

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri 在 `CGO_ENABLED=0` 下直接从 Go 调用三大操作系统的原生 WebView：macOS 通过 [`ebitengine/purego`](https://github.com/ebitengine/purego) 调用 `AppKit`/`WKWebView`，Windows 通过纯 Go `syscall` COM vtable 调用 `Win32`/`WebView2`，Linux 通过 `purego` 动态加载 `GTK3`/`WebKitGTK`（`4.1`）。整个框架仅依赖 2 个核心外部 Go 模块，构建时完全不需要 Rust、Xcode、MSVC、MinGW 或 gcc 编译器。在 GitHub Actions `macos-15`（Apple M1 VM，3 核，7 GiB RAM，run `52966929181`，入门对比 `examples/smoke-app` vs `tauri-starter`，干净 `CARGO_HOME`，`2026-12-31`）上，热缓存修改 1 行代码的增量重建为 Gouri `1.31 s`、Tauri `37.52 s`。

> **当前状态（`v0.13.2` — 自 `v0.4.0` 起实现三平台能力隔离、WebView 钩子与 Tauri v2 桌面兼容性）：** `v0.6.0` 的窗口代码是全新的。已在 GitHub 提供的 **macOS**（`arm64`、`amd64`，`WKWebView`）、**Windows**（`amd64`，`WebView2`）与 **Linux**（`amd64`，`WebKitGTK 4.1`）机器以及一台 Ubuntu `arm64` 机器上打开真实窗口完成验证；此前在自有 Mac 与 Windows PC 上的验证使用的是旧窗口代码 — 全程 `CGO_ENABLED=0` 纯 Go，仅依赖 `Go stdlib + ebitengine/purego + golang.org/x/net`（2 个外部依赖），内置按窗口/按来源 IPC 能力边界（`DisableIPC` + `IPCPolicy`）、三平台统一的 WebView 导航/下载/生命周期钩子、自动 CSP 注入以及零 CGO Tauri v2 桌面插件。

---

## 为什么选择 Gouri？

![Gouri Hero Demo](docs/assets/demo.gif)

1. **共享一份 `GOCACHE`，零 Rust / C 工具链。** Gouri 以 `CGO_ENABLED=0` 绑定 macOS `AppKit`/`WKWebView`（`purego`）、Windows `Win32`/`WebView2`（纯 Go `syscall` COM vtable）和 Linux `GTK3`/`WebKitGTK`（`purego`），构建期无需安装 Xcode、MSVC、MinGW 或 gcc。在任何人都可以自行验证的两个公开示例应用（`v0.13.0`，GitHub Actions `macos-15` CI 实测，干净 `CARGO_HOME`，无 wrapper/jobs 限制）中，OpenPencil 14 个 worktree 共享一份 `402.2 MiB` 的 `GOCACHE`（含全部二进制 `1,019.4 MiB`，对比 `89.66 GiB`，`228.2×` / `90.1×`，run `53041032571`），NeoHtop 20 个 worktree 共享一份 `415.0 MiB` 的 `GOCACHE`（含全部二进制 `1,280.7 MiB`，对比 `63.77 GiB`，`157.4×` / `51.0×`，run `53011479245`）。在可复现的入门对比中，20 个 worktree 共享一份 `290.95 MiB` 的 `GOCACHE`（对比 `16.26 GiB`，`57×`，`0.813 GiB × 20` 计算值）；在更早、更大的私有 756 命令应用中，则共享一份 `185 MB` 的 `GOCACHE`（对比 `74 GB`，`400×`，`~3.7 GB × 20` 计算值）。
2. **1 秒内完成真实 WebView 端到端验证。** `gouri dev --smoke-test` 会编译应用、启动原生 WebView（`WKWebView`、`WebView2` 或 `WebKitGTK`）、依次验证 JSON IPC、`gouri://` 二进制传输与 HTTP 206 Range 请求以及插件调用，输出结构化 JSON（`"smoke.pass"`）并以退出码 `0` 结束（旧 `v0.1.0-bootstrap`，`2026-12-06`：macOS **0.631 s**，待 CI 重测；Windows **0.80 s**）。
3. **通过 `gouri://` 进行原始二进制流式传输。** `pkg/ipc.BinaryRegistry` 借助原生自定义协议处理器（`WKURLSchemeHandler`、`WebView2` `WebResourceRequested`、`WebKitGTK` URI scheme）将 `[]byte` 负载直接送入前端 `ArrayBuffer`，支持 RFC 7233 HTTP 206 Range 分段读取，完全绕过 JSON 序列化与 base64 编码开销。macOS 上 1 MiB WebView 拉取触及 `performance.now()` **1.00 ms** 计时下限；进程内 `pkg/protocol` 路由处理 4 MiB 中位数耗时 **6.917 µs**。
4. **迁移 Tauri 应用**。`gouri migrate` 读取现有配置、权限和 Rust 命令签名，生成 `gouri.conf.json`、Go 绑定和 `package main` 后端。保留原有前端，将命令实现移植到 Go。

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## 公开可复现的真实迁移案例（可克隆验证）

> **公开 MIT 示范项目版本：** [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（`10.4k★`）与 [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（`9.6k★`）现已使用 Gouri **`v0.13.0`**，并在 GitHub Actions **`macos-15`**（Apple M1 VM，3 核，7 GiB RAM，干净 `CARGO_HOME`，无 wrapper/jobs 限制；OpenPencil：`14` 个 worktree 实测，run `53041032571`；NeoHtop：`20` 个 worktree 实测，run `53011479245`）重新测量。[`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)（`160k★`）与 [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)（`1.3k★`）保留 Apple M4 Pro（12 核）的 **`v0.4.0`** 数据（仓库使用 `v0.5.0`，这两个应用的 20 个 worktree Rust 数值为单份实测 `target/` 乘以 20 的计算值）。各表数据对应各自应用，不与 756 命令应用或彼此混同。

### CC Switch（`farion1231/cc-switch`，160k★ MIT — Claude Code / Codex / OpenCode 桌面应用）

> **架构说明（前置披露）：** CC Switch 是 4 个示范项目中唯一未采用端到端 100% 纯 Go 的混合架构案例。其桌面壳层（WebView、窗口、托盘、菜单、开机自启、deep-link、自动更新、日志）为 `CGO_ENABLED=0` 纯 Go 实现；核心业务域保留为零 Tauri 依赖的 C-ABI `cdylib`，通过 `purego.Dlopen` 动态加载（`cdylib` 仅需一次性编译，耗时 `81.0 s`）。其余 3 个示范项目（`OpenPencil`、`NeoHtop`、`ApiArk`）均为 100% 纯 Go。我们刻意保留这一 Rung 2 混合架构案例，因为它真实反映了拥有重度原生核心代码的大型应用在迁移时的最佳实践——下表中的日常开发循环指标反映的正是开发者每天迭代的 Go 桌面壳层。

我们将 [`farion1231/cc-switch`](https://github.com/farion1231/cc-switch)（`433k` 行 Rust，`373` 个 Tauri 命令）通过 Gouri 的 **Rung 2 混合架构**（100% 纯 Go `CGO_ENABLED=0` 桌面壳层负责 `WKWebView`/`window`/`webview.setZoom`/`tray`/`menu`/`autostart`/`deep-link`/`updater`/`log` + 零 Tauri / 零 WRY / 零 TAO / 零 WebKit 的 C-ABI 领域 `cdylib` 经由 `purego.Dlopen` 加载）迁移至 [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)（已升级至 `v0.4.0`），实现 **`src/` 与 `src-tauri/` 0 行改动**、**373/373 命令全部移植**（已在 `v0.4.0` 上验证三平台 `CGO_ENABLED=0` 编译与按窗口能力隔离）：

![CC Switch running live on macOS WKWebView with Gouri](docs/assets/cc-switch-gouri-live.png)

| 指标（Apple M4 Pro，未限频 12 核） | Rust Tauri v2 (`src-tauri/`) | Gouri Go 壳层 (`CGO_ENABLED=0`) | 对比 |
| --- | ---: | ---: | --- |
| 全新 Release 构建（Go 壳层；一次性零 Tauri `cdylib`：`81.0 s`） | `175.97 s` | **`3.55 s`** | **快 `49.6×`** |
| 全新 Debug 构建 | `96.53 s` | **`3.74 s`** | **快 `25.8×`** |
| 修改 1 行代码的增量重建（3 次中位数） | `20.59 s` | **`0.445 s`** | **快 `46.3×`** |
| 20 个 worktree 缓存（`20 × target/` vs 共享 `GOCACHE`） | `95.1 GiB` | **`137.5 MiB`** | **节省 `708×` 磁盘** |
| 合并 Release 产物（`49 MB` vs `17 MB` Go + `27 MB` `cdylib`） | `49 MB` | **`44 MB`** | 合计 `-5 MB` |
| 命令与 UI 兼容度 | `373` 命令 | **`373/373` 已移植 · `src/` `0` 改动** | 零 UI 重写 |

*注：上述 Rust 时间来自一台可能启用了 Cargo 双任务限制的电脑，尚未确认。*

### OpenPencil（`open-pencil/open-pencil`，10.4k★ MIT 开源 Figma 替代品）

我们将 [`open-pencil/open-pencil`](https://github.com/open-pencil/open-pencil)（57 个 macOS Tauri 命令，Vue + CanvasKit WebGL/WASM 设计编辑器）100% 迁移为纯 Go（`CGO_ENABLED=0`），发布在 [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（现使用 `v0.13.0`），实现 **`src/` 0 行改动**、**57/57 命令完整移植**（涵盖 `pkg/plugin/menu` 原生菜单、`pkg/plugin/updater` Minisign 更新器、522 款 macOS 系统字体枚举、`.fig` zstd 压缩与二进制 IPC 通道）：

![OpenPencil running live on macOS WKWebView with Pure Go Gouri](docs/assets/open-pencil-gouri-live.png)

| 指标（`macos-15` CI，Gouri `v0.13.0`，run `53041032571`） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 对比 |
| --- | ---: | ---: | --- |
| 全新 Release 构建（strip 后） | `525.77 s` | **`34.12 s`** | **快 `15.4×`** |
| 全新 Debug 构建 | `232.23 s` | **`34.98 s`** | **快 `6.6×`** |
| 修改 1 行代码的增量重建（3 次中位数） | `7.71 s` | **`2.62 s`** | **快 `2.9×`** |
| 14 个 worktree 缓存，debug + release（实测） | `89.66 GiB` | **`402.2 MiB`**（含全部二进制 `1,019.4 MiB`） | **节省 `228.2×` / `90.1×`** |
| Strip 后 Release 二进制体积 | `12.66 MiB` | `18.12 MiB` | **大 `1.43×`** |
| 命令与 UI 兼容度 | `57` 命令 | **`57/57` 已移植 · `src/` `0` 改动** | 零 UI 重写 |

*在 GitHub Actions `macos-15`（[run `53041032571`](https://github.com/choism4/gouri/actions/runs/53041032571)，Apple M1 VM，3 核，7 GiB RAM，干净 `CARGO_HOME`，`rustc 1.98.1`，`go1.26.12`，无 wrapper/jobs 限制）实测。`b` 在 350 分钟超时前完成 `14` 个 worktree（剩余 `113.57 GiB`）；`a`（`446.1 MiB` / 含全部二进制 `1,327.8 MiB`）与共享 `CARGO_TARGET_DIR`（`9.68 GiB`）完成 `20` 个。*

### NeoHtop（`Abdenasser/neohtop`，9.6k★ MIT Tauri v2 系统监控应用）

我们将 [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop)（18 个 Tauri 命令，SvelteKit + 实时 CPU/内存/GPU/进程监控）100% 迁移为纯 Go（`CGO_ENABLED=0`），发布在 [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（现使用 `v0.13.0`），实现 **`src/` 0 行改动**、**18/18 命令完整移植**（涵盖 Mach/libproc 遥测、IOKit Apple Silicon GPU 统计、`NSWorkspace` 原生应用图标及 `NSStatusBar` 托盘伴侣）：

![NeoHtop running live on macOS WKWebView with Pure Go Gouri](docs/assets/neohtop-gouri-live.png)

| 指标（`macos-15` CI，Gouri `v0.13.0`，run `53011479245`） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 对比 |
| --- | ---: | ---: | --- |
| 全新 Release 构建（strip 后） | `255.71 s` | **`24.79 s`** | **快 `10.3×`** |
| 全新 Debug 构建 | `152.88 s` | **`24.35 s`** | **快 `6.3×`** |
| 修改 1 行代码的增量重建（3 次中位数） | `13.59 s` | **`1.79 s`** | **快 `7.6×`** |
| 20 个 worktree 缓存，debug + release（实测） | `63.77 GiB` | **`415.0 MiB`**（含全部二进制 `1,280.7 MiB`） | **节省 `157.4×` / `51.0×`** |
| Strip 后 Release 二进制体积（含内嵌前端） | `5.69 MiB` | `18.03 MiB` | **大 `3.17×`** |
| 命令与 UI 兼容度 | `18` 命令 | **`18/18` 已移植 · `src/` `0` 改动** | 零 UI 重写 |

*在 GitHub Actions `macos-15`（[run `53011479245`](https://github.com/choism4/gouri/actions/runs/53011479245)，Apple M1 VM，3 核，7 GiB RAM，干净 `CARGO_HOME`，`rustc 1.101.0`，`go1.26.12`，无 wrapper/jobs 限制）实测；`a`、`b` 与共享 `CARGO_TARGET_DIR`（`3.20 GiB`，`7.9×` `a1` / `2.6×` `a2`）均完成 `20` 个 worktree。*

### ApiArk（`berbicanes/apiark`，1.3k★ MIT Tauri v2 API 客户端）

我们将 [`berbicanes/apiark`](https://github.com/berbicanes/apiark)（117 个 Tauri 命令，16,745 行 Rust，React 19 + Monaco Editor）100% 迁移为纯 Go（`CGO_ENABLED=0`），发布在 [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)（已升级至 `v0.4.0`，通过三平台 `CGO_ENABLED=0` 编译与按窗口能力隔离验证），实现 **`apps/desktop/src/` 0 行改动**、**117/117 命令完整移植**：

![ApiArk running on Pure Go Gouri WKWebView](docs/assets/apiark-gouri-live.png)

| 指标（Apple M4 Pro，未限频 12 核） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 对比 |
| --- | ---: | ---: | --- |
| 全新 Release 构建（strip 后） | `173.88 s` | **`10.07 s`** | **快 `17.3×`** |
| 全新 Debug 构建 | `48.02 s` | **`9.79 s`** | **快 `4.9×`** |
| 修改 1 行代码的增量重建 | `4.57 s` | **`1.30 s`** | **快 `3.5×`** |
| 20 个 worktree 缓存（`20 × target/` vs 共享 `GOCACHE`） | `96–148 GiB` | **`218 MiB`** | **节省 `451–695×` 磁盘** |
| 命令与 UI 兼容度 | `117` 命令 | **`117/117` 已移植 · `apps/desktop/src/` `0` 改动** | 零 UI 重写 |

*注：上述 Rust 时间来自一台可能启用了 Cargo 双任务限制的电脑，尚未确认。*

> **示范项目版本：** OpenPencil（`10.4k★`）与 NeoHtop（`9.6k★`）使用 Gouri `v0.13.0`（GitHub Actions `macos-15`，Apple M1 VM，3 核，7 GiB RAM 实测）。CC Switch（`160k★`）与 ApiArk（`1.3k★`）保留 Apple M4 Pro（12 核）的 `v0.4.0` 数据（仓库使用 `v0.5.0`）。

---

## Gouri 与 Wails v2、Rust Tauri v2、Electron 对比

| 维度 | Gouri（纯 Go 零 CGO） | Wails v2（Go + Cgo） | Rust Tauri v2 | Electron |
| --- | --- | --- | --- | --- |
| **是否需要 Cgo / 原生编译器** | **否**（`CGO_ENABLED=0` — 无需 Xcode/MSVC/MinGW/gcc） | 是（Cgo + Xcode / gcc / MinGW） | 是（Rust + Cargo + C 链接器） | 否（Node + Chromium） |
| **构建缓存（20 worktree，入门对比，`2026-12-31`）** | **`290.95 MiB`** 共享 `GOCACHE` | 共享 Go + Cgo 缓存（参考） | `16.26 GiB`（`0.813 GiB × 20`，计算值） | 每个 worktree 独立 `node_modules` |
| **全新构建（入门对比，release，`macos-15` CI）** | **`27.20 s`** | `5–15 s`（参考） | **`154.26 s`** | `10–45 s`（参考） |
| **修改 1 行代码重建（release，`macos-15` CI）** | **`1.31 s`** | `1–4 s`（参考） | **`37.52 s`**（`incremental=false`） | `0.5–3 s`（参考） |
| **核心运行时** | **`Go stdlib + ebitengine/purego + golang.org/x/net`**（`2` 个外部依赖，三平台零 CGO） | Go + Cgo 原生系统绑定 | Rust `wry` / `tao` 运行时 | Chromium + Node.js 运行时 |
| **入门安装包 / 二进制体积（macOS）** | `20.57 MiB` strip 后 `.app` | `8–15 MiB`（参考） | **`11.06 MiB`** strip 后二进制（更小） | `120–200+ MiB`（参考） |
| **内置 Agent `--smoke-test`** | **支持**（macOS `0.63 s` [`v0.1.0-bootstrap`, `2026-12-06`] · Windows `0.80 s` · Linux `xvfb-run`） | 不内置（需外部 WebDriver） | 不内置（需 `tauri-driver` / WebDriver） | 不内置（需 Playwright 等外部工具） |
| **Tauri v2 前端兼容性** | **支持**（`@tauri-apps/api` + 官方插件兼容层，`src/` 零改动） | 否（Wails JS 运行时） | 原生（`@tauri-apps/api`） | 否（Electron preload/IPC） |
| **桌面端与插件兼容度（自 `v0.4.0`；当前 `v0.13.2`）** | **桌面功能**（按窗口/来源 `IPCPolicy` + `DisableIPC`、自动 CSP、三平台 `OnNavigation`/`UserAgent`/`OnPageLoad`/`OnDownload`、跨窗口 `event.emit()`、`opener`、`tray`、`menu` 勾选状态、`vibrancy`、全局快捷键、`autostart`、`window-state`、`deep-link`、`updater`、`fs` 文件监听、`sql`、`os`、真实三平台 `clipboard`/`shell`/`notification`、`single-instance`、`ipc.Channel`、Hardened Runtime/公证/DMG） | 核心桌面功能 + 菜单/对话框 | 完整官方 + 社区插件生态 | 完整桌面能力 + Node 生态 |
| **跨平台运行时（自 `v0.4.0`；当前 `v0.13.2`）** | **macOS、Windows、Linux**（三平台均在 CI 中以真实窗口验证，`CGO_ENABLED=0`） | 成熟（macOS、Windows、Linux） | 成熟（macOS、Windows、Linux、iOS、Android） | 成熟（macOS、Windows、Linux） |

> **坦诚的权衡：** Rust Tauri v2 与 Wails v2 拥有多年的生产环境验证、更庞大的第三方插件生态，且 Tauri v2 原生支持 iOS 与 Android 移动端。Gouri `v0.13.2`（自 `v0.4.0` 起实现桌面功能对等）提供经 CI 验证的 macOS（`WKWebView`）、Windows（`WebView2`）与 Linux（`WebKitGTK 4.1`）`CGO_ENABLED=0` 后端，内置按窗口/按来源 IPC 能力隔离、三平台 WebView 钩子、Tauri v2 桌面插件，且构建期无需任何 C/C++ 工具链。如果你追求零 CGO 编译、亚秒级编译/验证反馈、多并行 Agent worktree 共享同一份 `GOCACHE`，或希望以纯 Go 平滑替代 Rust Tauri v2 桌面后端，Gouri 会是理想选择。

### 新特性与 Tauri v2 桌面兼容性（自 `v0.4.0`；当前发布 `v0.13.2`，全部 `CGO_ENABLED=0`）

所有内置桌面原语均以 `CGO_ENABLED=0` 编译，并提供匹配的 `@gouri-apps/tauri-compat` JS/TS 绑定（迁移项目 `src/` 0 改动）：

- **`v0.13.2` 的 Tauri 迁移**保留原有前端，默认引用源项目的配置。将命令实现移植到 Go 时，可以保留已支持的启动、窗口、托盘和插件行为。详见[兼容范围](docs/tauri-compatibility.md)。
- **`v0.8.0` 安装包** — `gouri build` 支持 RPM，使用 Tauri 的 NSIS 和 WiX 模板，并在 AppImage 中打包 GTK 3 和 WebKitGTK。
- **从 Rust 代码移植到 Go 的 24 个 Tauri 官方插件（自 `v0.7.0`）：** autostart, cli, clipboard-manager, deep-link, dialog, fs, global-shortcut, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell, single-instance, sql, store, updater, upload, websocket, window-state。页面继续使用原来的 `@tauri-apps/plugin-*` 包；应用通过 `gourirt.WithTauriPlugins` 逐个添加插件，`gouri migrate` 会自动写入这一行。暂不支持 Stronghold。开发分支在 SQLite 的基础上增加了可选的 MySQL 和 PostgreSQL 驱动。参见 [`docs/tauri-compatibility.md`](docs/tauri-compatibility.md)。
- **按窗口 / 按来源 IPC 能力边界（`DisableIPC` + `IPCPolicy`）与自动 CSP：** 通过 `WindowOptions.DisableIPC` 与默认拒绝的 `IPCPolicy`（`DisableIPCWindows`、`CapabilityRule` 匹配 `Windows`、`AllowedOrigins`、`AllowedCommands`、`DeniedCommands`、`DefaultDeny`）隔离外部或不受信任的窗口，在 WebView 桥接脚本注入与 `Router` 分发两层同时强制校验；并在 `gouri://` 资源响应上依据 `app.security.csp` 自动下发 `Content-Security-Policy` 响应头。
- **三平台统一 WebView 钩子与同步关闭拦截：** 在 `WKWebView`、`WebView2` 和 `WebKitGTK` 上提供一致的 `OnNavigation`、`UserAgent`（应用级与窗口级）、`OnPageLoad`（`started`/`finished`/`failed`）和 `OnDownload`（拦截 + 自定义 `DestinationPath` + 完成回调）；同步 `onCloseRequested` `preventDefault()` 绑定至 `OnWindowCloseRequested`；支持基于 `plugin:event|*` 的跨窗口 `event.emit()` / `emitTo()` 广播。
- **声明式 `WindowOptions`、毛玻璃（Vibrancy）与菜单勾选态：** 完整声明式 `WindowOptions`（`Vibrancy`、`TrafficLightPosition`、`Decorations`、`Shadow`、`Maximizable`、`Minimizable`、`Center`、`Theme`、`AlwaysOnTop`、`SkipTaskbar`、`TitleBarStyle`、`HiddenTitle`、`Transparent`、`UserAgent`、`DisableIPC`），`MenuItem.Checked` / `Enabled` 状态控制，`OnExitRequested` / `OnOpenURLs` / `OnReopen`，原生 `tauri://drag-drop` 以及 `plugin:window|*` 窗口控制。
- **真实三平台桌面插件（`@tauri-apps/plugin-opener`、剪贴板、Shell、通知）：** 内置零 CGO `@tauri-apps/plugin-opener`（带协议校验的 `openUrl`、`openPath`、`revealItemInDir`），真实三平台 `clipboard`（`NSPasteboard`、Win32 `user32.dll` Unicode 剪贴板、Linux Wayland `wl-copy`/`wl-paste` 与 X11 `xclip`/`xsel`）、`shell`（`open`、`ShellExecuteW`、`xdg-open`）和 `notification`（macOS 原生通知、Windows PowerShell Toast、Linux `notify-send` / `gdbus` `org.freedesktop.Notifications`），并涵盖 `tray`、`menu`、`global-shortcut`、`autostart`、`window-state`、`deep-link`、`os`、`log` 与 `single-instance`。
- **存储、文件监听、流式传输与自动更新：** 类型化 `ipc.Channel<T>` 流式通道、原始 `gouri://` 二进制与 RFC 7233 HTTP 206 Range 流式传输、带作用域限制与递归/防抖/即时监听（`watch`、`watchImmediate`、`unwatch`）的 `plugin:fs`、基于 `database/sql` 的零 CGO `plugin:sql`、Minisign Ed25519 验签的 `plugin:updater`、支持 `bundle.targets` 的 `gouri build` 安装包构建（`.dmg`、纯 Go `.deb`、`.AppImage`、NSIS `-setup.exe`、WiX `.msi`，均在各对应操作系统 CI 中完成安装与卸载实测）、更新产物生成（`bundle.createUpdaterArtifacts`：带签名的 `.app.tar.gz` 或安装包、`.sig` 与 `latest.json`，在 CI 中直接通过 `tauri-plugin-updater` 自身代码验证）以及与 `tauri signer` 互通的 `gouri signer` 密钥工具，同时支持 macOS Hardened Runtime 签名、公证与 DMG 打包。
  - **更新包签名校验默认强制启用。** 与 `tauri-plugin-updater` 一致，`pkg/plugin/updater` 在未配置 Minisign 公钥（`plugins.updater.pubkey` 或 `updater.WithPublicKey`）时将拒绝下载更新。`updater.WithoutSignatureVerification()` 是明确标记为 **不安全（unsafe）** 的显式选项，仅适用于安装器自身负责完整性校验的嵌入场景；否则任何控制更新端点的人都可能下发任意代码，启用该选项时更新器会在启动日志中输出警告。

---

## 30 秒快速上手

在 macOS、Windows 或 Linux 上安装 Go 1.25+ 即可。构建期无需 Xcode、MSVC、MinGW 或 gcc 编译器（Linux 运行时动态加载系统 `libgtk-3` 与 `libwebkit2gtk-4.1`；Windows 运行时动态加载 Microsoft Edge WebView2）。

### 1. 安装 `gouri`

```sh
# Homebrew (macOS)
brew install choism4/tap/gouri

# 一键安装脚本（macOS arm64、Linux amd64/arm64 预编译二进制 + go install 回退）
curl -fsSL https://raw.githubusercontent.com/choism4/gouri/main/scripts/install.sh | sh

# 或在 macOS、Windows、Linux 上通过 Go 直接零 CGO 安装
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.13.2
```

也可以直接克隆仓库本地运行：

```sh
git clone https://github.com/choism4/gouri
cd gouri
```

### 2. 创建、验证并打包桌面应用

```sh
# 初始化独立的纯 Go 桌面应用
gouri init my-app

# 编译 + 启动真实原生 WebView + 运行 IPC 冒烟验证（热缓存 < 1 秒）
gouri dev --dir ./my-app --smoke-test

# 启动实时窗口并开启热重载监听
gouri dev --dir ./my-app

# 打包 strip 后的原生安装包（macOS .app、带图标/版本/清单的 Windows GUI .exe、Linux ELF + .desktop）
gouri build --dir ./my-app
```

### 3. 从 Rust Tauri 迁移

```sh
# 生成 gouri-backend/（main.go、go.mod、gouri.conf.json、backend_migrated.go）和可选的 .gouri/tauri-compat/
gouri migrate ./your-tauri-app

# 安装内置编码 Agent 迁移技能以完成全自动迁移
gouri skill install
# 随后在你的编码 Agent 中运行：/tauri-to-gouri ./your-tauri-app
```

`gouri migrate` 会读取 `tauri.conf.json` 或 `tauri.conf.json5` 以及 `tauri.<platform>.conf.json` 平台覆盖配置，并对所有 Gouri 尚未实现的 Tauri 配置项输出警告。`gouri dev` 与 `gouri build` 会自动执行迁移后的 `beforeDevCommand`/`beforeBuildCommand`（与 `tauri dev` 一样等待 `devUrl` 就绪），并支持通过 `--config <json|file>` 传入合并补丁。

保留 `@tauri-apps/api` 导入和已移植插件的原始 npm 包。生成的 `main.go` 通过原生桥接注册这些插件。`--no-compat` 跳过可选的 JavaScript 兼容包提取。用同一前端运行 `gouri dev --dir ./gouri-backend --smoke-test` 和 `gouri build --dir ./gouri-backend`。

### 4. 验证门禁（仓库源码检出）

```sh
# Gate 1：零 CGO 检查 + interfaces.sha256 校验 + go vet + go test ./...
bash scripts/gate1.sh

# Gate 2：编译 ./examples/smoke-app + 无头 WKWebView --smoke-test
bash scripts/gate2.sh

# Gate 3：实时窗口 --hold 3s + System Events + screencapture 截图验证
bash scripts/gate3.sh
```

---

## 基准测试与坦诚权衡

### 1. 真实 756 命令桌面应用（私有，旧测量）

此前在 Apple M4 Pro 上对同一款 756 命令桌面应用进行的 Rust Tauri v2 与纯 Go Gouri（Go 1.26，`CGO_ENABLED=0`）对比测量。不公开复现，未在 `46f8d8838` 上重测。

| 指标 | Rust Tauri v2 | Gouri（纯 Go） | 差异 |
| --- | --- | --- | --- |
| 构建缓存（20 worktree） | `74 GB`（`~3.7 GB × 20`，计算值） | **`185 MB`** 共享 `GOCACHE` | **缩小 `400×`** |
| 全新构建 | `147–572 s`（`opt-level 0/1`） | **`4.60 s`**（3 次中位数） | **快 `32–124×`** |
| 开发重载（修改 1 行代码） | `44–53 s`（增量） | **`1.44 s`**（3 次中位数） | **快 `31–37×`** |

### 2. 入门对比（`examples/smoke-app` vs `benchmarks/repro/tauri-starter`）

在 Apple M4 Pro（12 核，24 GiB RAM，macOS 27.0.1 `arm64`，`go1.26.0`，`rustc 1.98.1`，`cargo 1.98.1`）上于 `2026-12-31` 并排实测 Gouri **`46f8d8838`**（`v0.13.0-14-g46f8d8838`）与 Tauri **`2.12.7`**（`tauri-plugin-fs =2.7.1`，`release`：`opt-level=3`、`strip=true`、`debug=false`、`incremental=false`、`lto=false`、`codegen-units=16`）。原始数据：[`docs/benchmarks/results.json`](docs/benchmarks/results.json)，方法与负载说明：[`docs/benchmarks/methodology.md`](docs/benchmarks/methodology.md)。

| 指标 | Gouri | Tauri | 说明 |
| --- | ---: | ---: | --- |
| 全新构建（`macos-15` CI，run `52966929181`） | **27.20 s** | **154.26 s** | 快 `5.7×`（交替 5 次，干净 `CARGO_HOME`） |
| 修改 1 行增量重建（热缓存，`macos-15` CI） | **1.31 s** | **37.52 s** | 快 `28.7×`（交替 5 次） |
| Strip 后二进制 | 20.69 MiB（`21,691,954 B`） | **11.06 MiB**（`11,595,984 B`） | **Gouri 大 1.87×** |
| `.app` 包体积（`gouri build`） | 20.57 MiB（`21,568,964 B`） | —（+~18 KiB plist/icon） | **Gouri 大 1.86×（+9.51 MiB）** |
| 宿主 + WebKit 内存与启动时间 | 见下表（`benchmarks/repro/gouri-starter`） | 见下表（`benchmarks/repro/tauri-starter`） | CI 实测（`2026-12-31`，run `52911817012`） |

#### 内存与启动时间（`benchmarks/repro/gouri-starter` vs `benchmarks/repro/tauri-starter`，CI run `52911817012`）

于 `2026-12-31` 在 [GitHub Actions `macos-15`](https://github.com/choism4/gouri/actions/runs/52911817012)（Apple M1 虚拟机，3 核，7 GiB RAM，交替顺序各 10 次有效运行，同一页面，首次 ping 到达后端记为就绪，3 秒后采样内存）实测 Gouri **`14bc389`**（`v0.13.0` + 后续 26 个提交）与 Tauri **`2.12.7`**。**内存占用（memory footprint）**是 macOS 活动监视器显示的数值，用作主要内存指标。**Tauri 占用更少内存。**

| 指标 — 中位数（最小至最大） | Gouri（`gouri-starter`） | Tauri（`tauri-starter`） | 差异 |
| --- | ---: | ---: | --- |
| 内存占用（应用 + WebKit） | 65.98 MiB（65.02 至 67.06） | **55.0 MiB**（54.09 至 55.06） | **Gouri 多 1.20×** |
| 内存占用（仅应用进程） | 26.5 MiB（26 至 27） | **17.0 MiB**（17 至 17） | **Gouri 多 1.56×** |
| RSS（应用 + WebKit） | 158.58 MiB（149.05 至 159.36） | **136.75 MiB**（131.75 至 141.78） | **Gouri 多 1.16×** |
| 启动至首次 ping | 1.39 s（1.27 至 1.48） | **1.29 s**（1.23 至 1.37） | 见下方按位置中位数 |

启动时间在两侧都分成两组（紧接自身启动比紧接另一应用快约 0.12 s）。按相同位置（`order_in_round`）比较：位置 1 为 `1.28 s` vs `1.23 s`（`+0.045 s`），位置 2 为 `1.40 s` vs `1.35 s`（`+0.046 s`），结果是**基本相近，Gouri 在这台机器上略慢**。这些绝对时间属于小型虚拟机，请勿与其他电脑的时间比较。（上方构建与 `20.57 MiB` 体积表使用的是 `examples/smoke-app`。）

#### worktree 构建缓存（入门对比，release）

| worktree | Gouri 共享 `GOCACHE`（实测） | Tauri 独立 `target/` | 倍率 | Tauri 共享 `CARGO_TARGET_DIR` |
| ---: | ---: | ---: | ---: | ---: |
| 1 | **282.35 MiB** | `0.813 GiB`（`832.40 MiB`） | `2.9×` | `0.813 GiB`（`832.36 MiB`） |
| 3 | — | `2.439 GiB`（实测） | — | **`0.813 GiB`**（`65.05 s` wall） |
| 5 | **284.16 MiB** | `4.06 GiB` *（计算值 `5×`）* | `14.6×` | — |
| 20 | **290.95 MiB** | `16.26 GiB` *（计算值 `20×`）* | **`57×`** | —（共享时 `2.9×`） |

Gouri 实际构建了全部 20 个 git worktree（`wt-2..20` 总增长 `+8.61 MiB`，20 并发 wall `127.83 s`）。Tauri 实际构建 3 个，5 个与 20 个为计算值。共享 `CARGO_TARGET_DIR` 在 20 个 worktree 时可节省 `~15.4 GiB`，但 Cargo 锁会串行化并发构建（并发 3 个 `65.05 s` vs 单个冷构建 `37.86 s`）。

### 3. 旧入门基准（`v0.1.0-bootstrap`，`2026-12-06`，未重测）

`--smoke-test` `0.631 s`（macOS）、`gate1` `0.329 s`、1 MiB `gouri://` 拉取 `1.00 ms`、4 MiB 路由 `6.917 µs`、交叉编译 `linux/amd64` `93.8 ms` / `windows/amd64` `96.8 ms`、strip 二进制 `7.50 MiB`。（旧单进程 RSS 仅保留在 `docs/benchmarks/results.json` 历史记录中。）

### 本地复现

```sh
git clone https://github.com/choism4/gouri && cd gouri
bash benchmarks/repro/bench.sh

# 入门对比与 worktree 缓存
python3 benchmarks/repro/compare-pair.py --name starter --work-dir /path/to/scratch \
  --out-json results/starter.json --runs 3 --gouri-dir . --gouri-pkg ./examples/smoke-app \
  --gouri-edit examples/smoke-app/main.go --tauri-dir benchmarks/repro/tauri-starter \
  --tauri-edit src/main.rs --tauri-bin tauri-starter
WORKTREES=20 TARGET=./examples/smoke-app bash benchmarks/repro/worktree-cache.sh
APP_DIR=. MANIFEST_REL=benchmarks/repro/tauri-starter/Cargo.toml WORKTREES=3 \
  CARGO_PROFILE=release bash benchmarks/repro/tauri-worktree-cache.sh
```

### Rust Tauri v2 和 Wails v2 目前更有优势的场景

1. **移动端目标与生态成熟度（Tauri v2 / Wails v2）。** Tauri v2 支持 iOS 和 Android，两者都拥有更成熟的插件生态。
2. **更小的入门二进制（Tauri）。** Tauri strip 入门二进制为 **11.06 MiB**，Gouri `.app` 为 **20.57 MiB**（**大 1.86×**），包含 Go 运行时、GC、反射元数据与 `v0.6.0` 窗口代码。
3. **更低的内存占用（Tauri）。** 在 `macos-15` CI（[run `52911817012`](https://github.com/choism4/gouri/actions/runs/52911817012)，`2026-12-31`，`v0.13.0` + 后续 26 个提交，`gouri-starter` vs `tauri-starter`）中 Tauri 占用更少内存。活动监视器内存占用：应用 + WebKit **65.98 MiB** vs **55.0 MiB**（**多 1.20×**），仅应用进程 **26.5 MiB** vs **17.0 MiB**（**多 1.56×**）；RSS 为 **158.58 MiB** vs **136.75 MiB**（**多 1.16×**）。启动时间基本相近，Gouri 在这台机器上略慢。
4. **1 个 worktree 与共享 `target/` 缓存（Tauri）。** 仅 1 个 worktree 或共享 `CARGO_TARGET_DIR` 时，差距为 `2.9×`，并非 `57×` 或 `100×`。
5. **无 GC 停顿的重 CPU / DSP 计算（Tauri）。** 数值、DSP 与编解码循环中无 GC 的 LLVM 代码通常领先 **2–5×**。

---

## 架构设计

```text
gouri/
├── cmd/gouri/                    # CLI：init、dev（--smoke-test / watch）、build、migrate、signer、skill
├── pkg/
│   ├── core/                     # 锁定核心契约（interfaces.go + interfaces.sha256）与配置解析
│   ├── runtime/                  # 平台无关 App 工厂与主线程调度器
│   │   ├── darwin/               # 纯 Go macOS AppKit & WKWebView 运行时（purego + objc/）
│   │   ├── windows/              # 纯 Go Windows Win32 & WebView2 运行时（syscall COM vtables）
│   │   └── linux/                # 纯 Go Linux GTK3 & WebKitGTK 4.1 运行时（purego）
│   ├── ipc/                      # Router、IPCPolicy 能力隔离、BindStruct 反射、Channel<T>、BinaryRegistry、bridge.js、.d.ts 生成
│   ├── protocol/                 # gouri:// 自定义协议路由、自动 CSP 注入、FSAssetProvider、DevProxyProvider
│   ├── plugin/                   # 零 CGO 插件：window、event、opener、fs（+watch）、sql、dialog、clipboard、shell、path、app、process、os、tray、menu、global-shortcut、autostart、window-state、deep-link、notification、single-instance、updater
│   ├── minisign/                 # 纯 Go Minisign Ed25519 密钥与签名（兼容 tauri signer）
│   └── migrate/                  # Tauri v2 配置、能力权限与 Rust 命令扫描/Go 代码生成器
├── js/
│   ├── @gouri-apps/api/          # 原生 Gouri JS/TS IPC、事件与二进制 SDK
│   └── @gouri-apps/tauri-compat/ # 零改动替代 @tauri-apps/* 的前端兼容层
├── examples/smoke-app/           # 端到端纯 Go 参考示例（macOS、Windows、Linux）
├── skills/                       # 内置 tauri-to-gouri 与 gouri-maintainer Agent 技能
└── scripts/                      # gate1.sh、gate2.sh、gate3.sh、install.sh、benchmark/run.sh
```

| 目标平台 | 编译（`CGO_ENABLED=0`） | 原生运行时（自 `v0.4.0`；当前 `v0.13.2`） |
| --- | --- | --- |
| macOS（`arm64` Apple Silicon） | 已验证（`macos-15` CI `27.20 s` 全新 / `1.31 s` 增量） | **CI 已验证**（`AppKit` + `WKWebView` via `purego`） |
| Windows（`amd64`、`arm64`） | 已验证（无需 MSVC/MinGW） | **CI 已验证**（`amd64`；`Win32` + `WebView2 158` via 纯 Go `syscall` COM；`0.80 s` 冒烟测试） |
| Linux（`amd64`、`arm64`） | 已验证（无需 gcc/`pkg-config`） | **真实硬件已验证**（`GTK3` + `WebKitGTK 4.1` via `purego`；已验证 HTTP 206 Range） |

---

## 贡献与安全

请参阅 [`CONTRIBUTING.md`](CONTRIBUTING.md)、[`SECURITY.md`](SECURITY.md) 以及 [交互式官网](https://choism4.github.io/gouri/)。[`scripts/gate1.sh`](scripts/gate1.sh) 与 [`skills/gouri-maintainer/SKILL.md`](skills/gouri-maintainer/SKILL.md) 强制守护四条核心不变量：

1. **零 CGO（`CGO_ENABLED=0`）。** 禁止 `import "C"` 或任何原生 C/C++ 构建期依赖。
2. **核心契约锁定。** [`pkg/core/interfaces.go`](pkg/core/interfaces.go) 必须始终与 [`pkg/core/interfaces.sha256`](pkg/core/interfaces.sha256) 保持一致。
3. **二进制数据不走 JSON。** 原始字节统一经由 `pkg/ipc.BinaryRegistry` 和 `gouri://*/binary/*` 流式传输。
4. **核心插件保持精简。** 内置插件聚焦于操作系统基础原语；业务逻辑应放在 `BindStruct` 服务或外部 `plugin.Plugin` 包中。

---

## Star 趋势

[![Star History Chart](https://api.star-history.com/svg?repos=choism4/gouri&type=Date)](https://www.star-history.com/#choism4/gouri&Date)

如果 Gouri 为你节省了磁盘空间或编译等待时间，欢迎在 [GitHub](https://github.com/choism4/gouri) 点一颗 ⭐ 支持项目！
