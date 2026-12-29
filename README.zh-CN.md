# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

[English](README.md) · [한국어](README.ko.md) · [日本語](README.ja.md) · **简体中文** · [官网与计算器](https://choism4.github.io/gouri/)

[![Release](https://img.shields.io/github/v/release/choism4/gouri?style=flat-square&color=10b981)](https://github.com/choism4/gouri/releases) [![v0.8.1](https://img.shields.io/badge/version-v0.8.1-0284C7?style=flat-square)](https://github.com/choism4/gouri/releases) [![Go Reference](https://pkg.go.dev/badge/github.com/choism4/gouri.svg)](https://pkg.go.dev/github.com/choism4/gouri) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE) [![CGO_ENABLED=0](https://img.shields.io/badge/CGO__ENABLED-0-10b981?style=flat-square)](CONTRIBUTING.md) [![Platforms](https://img.shields.io/badge/OS-macOS%20%7C%20Windows%20%7C%20Linux-zinc?style=flat-square)](#架构设计) [![GitHub Stars](https://img.shields.io/github/stars/choism4/gouri?style=flat-square)](https://github.com/choism4/gouri/stargazers) [![Live Site](https://img.shields.io/badge/Site-choism4.github.io%2Fgouri-10b981?style=flat-square)](https://choism4.github.io/gouri/)

> 桌面端不使用 cgo。仅[移动端实验](mobile/README.md)使用 cgo 桥接。

**独立的纯 Go 零 CGO 桌面应用运行时与 Go WebView 框架 — 轻量级 Rust Tauri 替代方案，编译缓存轻 100× 以上。** 用纯 Go（`CGO_ENABLED=0`）直接构建原生桌面应用，彻底告别庞大的 `target/` 目录：亚秒级增量编译、多并行 worktree 共享同一份 `GOCACHE`、零 Cgo 依赖、原生 `gouri://` 二进制流式传输，以及面向编码 Agent 的内置 `--smoke-test` 真实 WebView 验证。欢迎体验在线交互式 [Worktree 缓存与构建计算器](https://choism4.github.io/gouri/)。

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri 在 `CGO_ENABLED=0` 下直接从 Go 调用三大操作系统的原生 WebView：macOS 通过 [`ebitengine/purego`](https://github.com/ebitengine/purego) 调用 `AppKit`/`WKWebView`，Windows 通过纯 Go `syscall` COM vtable 调用 `Win32`/`WebView2`，Linux 通过 `purego` 动态加载 `GTK3`/`WebKitGTK`（`4.1`）。整个框架仅依赖 2 个外部 Go 模块，构建时完全不需要 Rust、Xcode、MSVC、MinGW 或 gcc 编译器。在 Apple M4 Pro（热 `GOCACHE`）上，入门示例（`examples/smoke-app`，测于 `v0.1.0-bootstrap`，2026-12-06，待重测 — 见下方基准测试）增量重建仅需 `0.240 s`，756 命令桌面应用增量重建仅需 `1.44 s`；完整的 `vet` + `test` + 真实 WebView IPC 冒烟验证可在 1 秒内完成（macOS `0.960 s`，Windows 实时冒烟测试 `0.80 s`）。

> **当前状态（`v0.8.1` — 自 `v0.4.0` 起实现三平台能力隔离、WebView 钩子与 Tauri v2 桌面兼容性）：** `v0.6.0` 的窗口代码是全新的。已在 GitHub 提供的 **macOS**（`arm64`、`amd64`，`WKWebView`）、**Windows**（`amd64`，`WebView2`）与 **Linux**（`amd64`，`WebKitGTK 4.1`）机器以及一台 Ubuntu `arm64` 机器上打开真实窗口完成验证；此前在自有 Mac 与 Windows PC 上的验证使用的是旧窗口代码 — 全程 `CGO_ENABLED=0` 纯 Go，仅依赖 `Go stdlib + ebitengine/purego + golang.org/x/net`（2 个外部依赖），内置按窗口/按来源 IPC 能力边界（`DisableIPC` + `IPCPolicy`）、三平台统一的 WebView 导航/下载/生命周期钩子、自动 CSP 注入以及零 CGO Tauri v2 桌面插件。

---

## 为什么选择 Gouri？

![Gouri Hero Demo](docs/assets/demo.gif)

1. **共享一份 `GOCACHE`，零 Rust / C 工具链。** Gouri 以 `CGO_ENABLED=0` 绑定 macOS `AppKit`/`WKWebView`（`purego`）、Windows `Win32`/`WebView2`（纯 Go `syscall` COM vtable）和 Linux `GTK3`/`WebKitGTK`（`purego`），构建期无需安装 Xcode、MSVC、MinGW 或 gcc。20 个并行 Agent worktree 只需共享同一份 `185 MB` 的 `GOCACHE`，无需各自复制总计 `74 GB` 的 `target/` 目录（756 命令桌面应用，Apple M4 Pro 实测；下方各公开迁移项目的缓存体积因项目规模不同而有所差异）。
2. **1 秒内完成真实 WebView 端到端验证。** `gouri dev --smoke-test` 会编译应用、启动原生 WebView（`WKWebView`、`WebView2` 或 `WebKitGTK`）、依次验证 JSON IPC、`gouri://` 二进制传输与 HTTP 206 Range 请求以及插件调用，输出结构化 JSON（`"smoke.pass"`）并以退出码 `0` 结束（macOS **0.631 s** [`v0.1.0-bootstrap`, 2026-12-06, 待重测]，Windows **0.80 s**）。
3. **通过 `gouri://` 进行原始二进制流式传输。** `pkg/ipc.BinaryRegistry` 借助原生自定义协议处理器（`WKURLSchemeHandler`、`WebView2` `WebResourceRequested`、`WebKitGTK` URI scheme）将 `[]byte` 负载直接送入前端 `ArrayBuffer`，支持 RFC 7233 HTTP 206 Range 分段读取，完全绕过 JSON 序列化与 base64 编码开销。macOS 上 1 MiB WebView 拉取触及 `performance.now()` **1.00 ms** 计时下限；进程内 `pkg/protocol` 路由处理 4 MiB 中位数耗时 **6.917 µs**。
4. **从 Rust Tauri 迁移？前端代码零改动。** `gouri migrate` 自动扫描 `tauri.conf.json`、capabilities 权限配置和 Rust `#[tauri::command]` 签名，生成 `gouri.conf.json`、Go 绑定代码与可直接启动的 `package main` 后端，同时 `@gouri-apps/tauri-compat` 兼容层无缝接管 `@tauri-apps/*` API，无需重写 Web UI。

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## 公开可复现的真实迁移案例（可克隆验证）

> **全部 4 个公开 MIT 示范项目均已升级至 Gouri `v0.4.0`：** [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)（`160k★`）、[`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（`10.4k★`）、[`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（`9.6k★`）与 [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)（`1.3k★`）均已验证 **三平台 `CGO_ENABLED=0` 编译**（`darwin`、`windows`、`linux`）与 **按窗口能力边界**（`DisableIPC` + `IPCPolicy`）。以下每个表格中的构建时间与缓存大小均为对应应用在 Apple M4 Pro（未限频 12 核）上的独立实测值，不与 756 命令桌面应用头条数据或彼此混同。
>
> 以下示例应用的构建与体积数据均基于 `v0.4.0` 测量。使用 `v0.6.0` 构建的应用约增大 10 MB，因为窗口代码现在是 Tauri 窗口代码的完整 Go 移植。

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

### OpenPencil（`open-pencil/open-pencil`，10.4k★ MIT 开源 Figma 替代品）

我们将 [`open-pencil/open-pencil`](https://github.com/open-pencil/open-pencil)（57 个 macOS Tauri 命令，Vue + CanvasKit WebGL/WASM 设计编辑器）100% 迁移为纯 Go（`CGO_ENABLED=0`），发布在 [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)（已升级至 `v0.4.0`，通过三平台 `CGO_ENABLED=0` 编译与按窗口能力隔离验证），实现 **`src/` 0 行改动**、**57/57 命令完整移植**（涵盖 `pkg/plugin/menu` 原生菜单、`pkg/plugin/updater` Minisign 更新器、522 款 macOS 系统字体枚举、`.fig` zstd 压缩与二进制 IPC 通道）：

![OpenPencil running live on macOS WKWebView with Pure Go Gouri](docs/assets/open-pencil-gouri-live.png)

| 指标（Apple M4 Pro，未限频 12 核） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 对比 |
| --- | ---: | ---: | --- |
| 全新 Release 构建（strip 后） | `236.87 s` | **`4.01 s`** | **快 `59.1×`** |
| 全新 Debug 构建 | `56.66 s` | **`4.20 s`** | **快 `13.5×`** |
| 修改 1 行代码的增量重建 | `3.32 s` | **`0.54 s`** | **快 `6.1×`** |
| 20 个 worktree 缓存（`20 × target/` vs 共享 `GOCACHE`） | `134.5 GiB` | **`256.1 MiB`** | **节省 `538×` 磁盘** |
| Strip 后 Release 二进制体积 | `12.65 MiB` | **`8.11 MiB`** | **缩小 `1.56×`** |
| 命令与 UI 兼容度 | `57` 命令 | **`57/57` 已移植 · `src/` `0` 改动** | 零 UI 重写 |

### NeoHtop（`Abdenasser/neohtop`，9.6k★ MIT Tauri v2 系统监控应用）

我们将 [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop)（18 个 Tauri 命令，SvelteKit + 实时 CPU/内存/GPU/进程监控）100% 迁移为纯 Go（`CGO_ENABLED=0`），发布在 [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)（已升级至 `v0.4.0`，通过三平台 `CGO_ENABLED=0` 编译与按窗口能力隔离验证），实现 **`src/` 0 行改动**、**18/18 命令完整移植**（涵盖 Mach/libproc 遥测、IOKit Apple Silicon GPU 统计、`NSWorkspace` 原生应用图标及 `NSStatusBar` 托盘伴侣）：

![NeoHtop running live on macOS WKWebView with Pure Go Gouri](docs/assets/neohtop-gouri-live.png)

| 指标（Apple M4 Pro，未限频 12 核） | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 对比 |
| --- | ---: | ---: | --- |
| 全新 Release 构建（strip 后） | `99.47 s` | **`4.10 s`** | **快 `24.3×`** |
| 全新 Debug 构建 | `37.36 s` | **`4.36 s`** | **快 `8.6×`** |
| 修改 1 行代码的增量重建 | `5.54 s` | **`0.39 s`** | **快 `14.3×`** |
| 20 个 worktree 缓存（`20 × target/` vs 共享 `GOCACHE`） | `77.6 GiB` | **`245.9 MiB`** | **节省 `323×` 磁盘** |
| 命令与 UI 兼容度 | `18` 命令 | **`18/18` 已移植 · `src/` `0` 改动** | 零 UI 重写 |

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

> **4 个公开 MIT 示范项目均已通过 `v0.4.0` 验证：** CC Switch（`160k★`）、OpenPencil（`10.4k★`）、NeoHtop（`9.6k★`）与 ApiArk（`1.3k★`）均已升级至 Gouri `v0.4.0`，完成 **三平台 `CGO_ENABLED=0` 编译**（`darwin`、`windows`、`linux`）与 **按窗口能力边界**（`DisableIPC` + `IPCPolicy`）验证。上述构建与缓存数据均基于 Apple M4 Pro 实测。

---

## Gouri 与 Wails v2、Rust Tauri v2、Electron 对比

| 维度 | Gouri（纯 Go 零 CGO） | Wails v2（Go + Cgo） | Rust Tauri v2 | Electron |
| --- | --- | --- | --- | --- |
| **是否需要 Cgo / 原生编译器** | **否**（`CGO_ENABLED=0` — 无需 Xcode/MSVC/MinGW/gcc） | 是（Cgo + Xcode / gcc / MinGW） | 是（Rust + Cargo + C 链接器） | 否（Node + Chromium） |
| **共享构建缓存（20 worktrees，756 命令应用，Apple M4 Pro）** | **`185 MB`** 共享 `GOCACHE` | 共享 Go + Cgo 缓存（约 300–600 MB，参考范围） | **`~74 GB`**（每个 worktree 独立 `target/`） | 每个 worktree 独立 `node_modules` |
| **全新构建（入门应用 `examples/smoke-app`）** | **`3.44 s`**（空 `GOCACHE`，`v0.1.0-bootstrap`, 2026-12-06, 待重测） | `5–15 s`（Cgo + 头文件） | `45–180 s`（`cargo tauri build`） | `10–45 s`（打包器） |
| **开发重载（修改 1 行代码）** | **`0.24 s`** 入门（`v0.1.0-bootstrap`）· **`1.44 s`**（756 命令应用） | `1–4 s`（Cgo 重新链接） | `2–12 s` 入门 · `44–53 s`（756 命令应用） | `0.5–3 s`（JS 重建） |
| **核心运行时** | **`Go stdlib + ebitengine/purego + golang.org/x/net`**（`2` 个外部依赖，三平台零 CGO） | Go + Cgo 原生系统绑定 | Rust `wry` / `tao` 运行时 | Chromium + Node.js 运行时 |
| **入门安装包体积（macOS `.app`）** | **`18.57 MiB`** strip 后 `.app`（`v0.1.0-bootstrap`, 2026-12-06, 待重测） | `8–15 MiB` | `3–10 MiB` | `120–200+ MiB` |
| **内置 Agent `--smoke-test`** | **支持**（macOS `0.63 s` [`v0.1.0-bootstrap`] · Windows `0.80 s` · Linux `xvfb-run`） | 不内置（需外部 WebDriver） | 不内置（需 `tauri-driver` / WebDriver） | 不内置（需 Playwright 等外部工具） |
| **Tauri v2 前端兼容性** | **支持**（`@tauri-apps/api` + 官方插件兼容层，`src/` 零改动） | 否（Wails JS 运行时） | 原生（`@tauri-apps/api`） | 否（Electron preload/IPC） |
| **桌面端与插件兼容度（自 `v0.4.0`；当前 `v0.8.1`）** | **桌面功能**（按窗口/来源 `IPCPolicy` + `DisableIPC`、自动 CSP、三平台 `OnNavigation`/`UserAgent`/`OnPageLoad`/`OnDownload`、跨窗口 `event.emit()`、`opener`、`tray`、`menu` 勾选状态、`vibrancy`、全局快捷键、`autostart`、`window-state`、`deep-link`、`updater`、`fs` 文件监听、`sql`、`os`、真实三平台 `clipboard`/`shell`/`notification`、`single-instance`、`ipc.Channel`、Hardened Runtime/公证/DMG） | 核心桌面功能 + 菜单/对话框 | 完整官方 + 社区插件生态 | 完整桌面能力 + Node 生态 |
| **跨平台运行时（自 `v0.4.0`；当前 `v0.8.1`）** | **macOS、Windows、Linux**（三平台均在 CI 中以真实窗口验证，`CGO_ENABLED=0`） | 成熟（macOS、Windows、Linux） | 成熟（macOS、Windows、Linux、iOS、Android） | 成熟（macOS、Windows、Linux） |

> **坦诚的权衡：** Rust Tauri v2 与 Wails v2 拥有多年的生产环境验证、更庞大的第三方插件生态，且 Tauri v2 原生支持 iOS 与 Android 移动端。Gouri `v0.8.1`（自 `v0.4.0` 起实现桌面功能对等）提供经 CI 验证的 macOS（`WKWebView`）、Windows（`WebView2`）与 Linux（`WebKitGTK 4.1`）`CGO_ENABLED=0` 后端，内置按窗口/按来源 IPC 能力隔离、三平台 WebView 钩子、Tauri v2 桌面插件，且构建期无需任何 C/C++ 工具链。如果你追求零 CGO 编译、亚秒级编译/验证反馈、多并行 Agent worktree 共享同一份 `GOCACHE`，或希望以纯 Go 平滑替代 Rust Tauri v2 桌面后端，Gouri 会是理想选择。

### 新特性与 Tauri v2 桌面兼容性（自 `v0.4.0`；当前发布 `v0.8.1`，全部 `CGO_ENABLED=0`）

所有内置桌面原语均以 `CGO_ENABLED=0` 编译，并提供匹配的 `@gouri-apps/tauri-compat` JS/TS 绑定（迁移项目 `src/` 0 改动）：

- **`v0.8.1` 的 Tauri 迁移**保留启动窗口、托盘图标、camelCase 参数和 IPC 通道。请参阅[兼容范围](docs/tauri-compatibility.md)。
- **`v0.8.0` 安装包** — `gouri build` 支持 RPM，使用 Tauri 的 NSIS 和 WiX 模板，并在 AppImage 中打包 GTK 3 和 WebKitGTK。
- **从 Rust 代码移植到 Go 的 24 个 Tauri 官方插件（自 `v0.7.0`）：** autostart, cli, clipboard-manager, deep-link, dialog, fs, global-shortcut, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell, single-instance, sql, store, updater, upload, websocket, window-state。页面继续使用原来的 `@tauri-apps/plugin-*` 包；应用通过 `gourirt.WithTauriPlugins` 逐个添加插件，`gouri migrate` 会自动写入这一行。stronghold 以及 sql 的 MySQL、PostgreSQL 尚未移植。参见 [`docs/tauri-compatibility.md`](docs/tauri-compatibility.md)。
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
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.8.1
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
# 生成 gouri-backend/（main.go、go.mod、gouri.conf.json、Go 绑定）+ .gouri/tauri-compat/
gouri migrate ./your-tauri-app

# 安装内置编码 Agent 迁移技能以完成全自动迁移
gouri skill install
# 随后在你的编码 Agent 中运行：/tauri-to-gouri ./your-tauri-app
```

`gouri migrate` 会读取 `tauri.conf.json` 或 `tauri.conf.json5` 以及 `tauri.<platform>.conf.json` 平台覆盖配置，并对所有 Gouri 尚未实现的 Tauri 配置项输出警告。`gouri dev` 与 `gouri build` 会自动执行迁移后的 `beforeDevCommand`/`beforeBuildCommand`（与 `tauri dev` 一样等待 `devUrl` 就绪），并支持通过 `--config <json|file>` 传入合并补丁。

如需手动配置前端别名，请在 `vite.config.ts` 和 `tsconfig.json` 中将 `@tauri-apps/api`、`@tauri-apps/api/core`、`@tauri-apps/api/event`、`@tauri-apps/plugin-opener`、`@tauri-apps/plugin-dialog`、`@tauri-apps/plugin-fs` 和 `@tauri-apps/plugin-clipboard-manager` 指向 `./.gouri/tauri-compat`，然后执行 `gouri dev --dir ./gouri-backend --smoke-test` 与 `gouri build --dir ./gouri-backend`。

### 4. 验证门禁（仓库源码检出）

```sh
# Gate 1：零 CGO 检查 + interfaces.sha256 校验 + go vet + go test ./...（0.329 s）
bash scripts/gate1.sh

# Gate 2：编译 ./examples/smoke-app + 无头 WKWebView --smoke-test（0.631 s）
bash scripts/gate2.sh

# Gate 3：实时窗口 --hold 3s + System Events + screencapture 截图验证
bash scripts/gate3.sh
```

---

## 基准测试与坦诚权衡

单位说明：底层采用二进制计量处均标注 `MiB`/`GiB`；756 命令桌面应用头条缓存数据按原始测量方式以十进制 `MB`/`GB` 报告。下方所有数据均标明所测应用、硬件环境与测量版本或日期。

### 1. 真实 756 命令桌面应用

在 Apple M4 Pro 上对同一款 756 命令桌面应用进行 Rust Tauri v2 与纯 Go Gouri（Go 1.26，`CGO_ENABLED=0`）并排实测：

| 指标 | Rust Tauri v2 | Gouri（纯 Go） | 差异 |
| --- | --- | --- | --- |
| 构建缓存（20 个 worktree） | `74 GB`（`~3.7 GB × 20`） | **`185 MB`** 共享 `GOCACHE` | **缩小 `400×`** |
| 全新构建 | `147–572 s` *（opt-level 0/1）* | **`4.60 s`** *（3 次中位数）* | **快 `32–124×`** |
| 开发重载（修改 1 行代码） | `44–53 s` *（增量）* | **`1.44 s`** *（3 次中位数）* | **快 `31–37×`** |

### 2. 最小入门应用（`examples/smoke-app`）

在 Apple M4 Pro（12 核，24 GiB RAM，macOS `arm64`，`go1.26.0`，`CGO_ENABLED=0`）上基于 Gouri **`v0.1.0-bootstrap`（测于 2026-12-06）** 记录于 [`docs/benchmarks/results.json`](docs/benchmarks/results.json)。该组入门基准数据早于当前 `v0.8.1` 发布版本，**目前待重新测量（pending re-measurement）**，且在文中引用处均标注其测量版本。Tauri 与 Electron 列为公开常见参考区间，并非同机实测值。

| 指标 | Gouri `v0.1.0-bootstrap`（测于 2026-12-06，待重测） | Tauri v2（参考范围） | Electron（参考范围） |
| --- | --- | --- | --- |
| 全新构建 | **3.440 s**（空 `GOCACHE`，`-s -w`） | 45–180 s（`cargo tauri build`） | 10–45 s（打包器） |
| 增量构建（修改 1 行代码） | **0.240 s**（热 `GOCACHE`） | 2–12 s（`rustc` 增量 + 链接） | 0.5–3 s（JS 重建） |
| 验证闭环（编译 + WebView + IPC） | **0.631 s**（`Gate 2`）/ **0.960 s**（`Gate 1+2`） | 5–20 s | 3–12 s |
| Strip 后 `.app` 包体积 | **18.57 MiB**（`19,477,172` B） | **3–10 MiB** | 120–200+ MiB |
| 宿主进程 RSS（macOS） | **115.03 MiB** *（同进程 AppKit/WebKit）* | **8–20 MiB** | 150–300+ MiB |
| 核心运行时 | **`Go stdlib + ebitengine/purego + golang.org/x/net`**（`2` 个外部依赖） | Rust `wry` + `tao` | Chromium + Node.js |
| 1 MiB `gouri://` 拉取（`WKWebView`） | **1.00 ms**（`ArrayBuffer`） | — | — |
| 4 MiB `pkg/protocol` 路由 | **6.917 µs** 中位数 | — | — |
| 零 CGO 交叉编译（`CGO_ENABLED=0`） | `linux/amd64` **93.8 ms** · `windows/amd64` **96.8 ms** | 需目标链接器/SDK | 需目标打包工具 |

`gouri build` 打包 strip 后 `.app` 的内部构建耗时为 **206 ms**（墙上时间 **233.4 ms**，`v0.1.0-bootstrap`，2026-12-06，待重测）。

### 本地复现基准（< 10 秒）

任何开发者都可以直接在自己的机器上复现全新构建时间、1 行代码增量重建、`GOCACHE` 大小、strip 后二进制与 `.app` 体积、`gouri dev --smoke-test` 墙上时间以及 `CGO_ENABLED=0` 交叉编译耗时（`linux/amd64`、`windows/amd64`）：

```sh
git clone https://github.com/choism4/gouri && cd gouri
bash benchmarks/repro/bench.sh
```

结果会以 Markdown 表格打印并保存到 `benchmarks/repro/last_run.json`（已列入 `.gitignore`）。

### Rust Tauri v2 和 Wails v2 目前更有优势的场景

1. **移动端目标与生态成熟度（Tauri v2 / Wails v2）。** Tauri v2 同时支持桌面端以及 iOS 和 Android 移动端；Tauri v2 与 Wails v2 均经过多年生产实践，拥有更丰富的社区插件生态。
2. **更小的极简二进制体积（Tauri）。** 极简 Tauri v2 应用通常落在 **3–6 MiB**；由于包含 Go 运行时、GC 与反射元数据，Gouri strip 后的 macOS `.app` 为 **18.57 MiB**（`v0.1.0-bootstrap`，2026-12-06，待重测）。
3. **更低的空闲宿主进程 RSS（Tauri）。** 在 WebKit 映射窗口之前，Rust 后端的空闲 RSS 仅约 **8–20 MiB**；而 Gouri 在 macOS 上启动 `WKWebView` 并完成 1 MiB 传输后的宿主进程 RSS 为 **115.03 MiB**（Cocoa/AppKit/WebKit 框架及其渲染后备存储与 Go 堆位于同一进程中）。
4. **无 GC 停顿的重 CPU / DSP Rust 插件（Tauri）。** 对于重度数值计算、DSP 或编解码等对 P99 延迟极度敏感的紧凑循环，无 GC 的 LLVM 原生代码通常领先 **2–5×**。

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

| 目标平台 | 编译（`CGO_ENABLED=0`） | 原生运行时（自 `v0.4.0`；当前 `v0.8.1`） |
| --- | --- | --- |
| macOS（`arm64` Apple Silicon） | 已验证（`3.440 s` 全新 / `0.240 s` 增量，入门基准 `v0.1.0-bootstrap`, 2026-12-06, 待重测） | **CI 已验证**（`AppKit` + `WKWebView` via `purego`） |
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
