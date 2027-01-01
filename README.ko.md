# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

[English](README.md) · **한국어** · [日本語](README.ja.md) · [简体中文](README.zh-CN.md) · [공식 웹사이트](https://choism4.github.io/gouri/)

[![Release](https://img.shields.io/github/v/release/choism4/gouri?style=flat-square&color=10b981)](https://github.com/choism4/gouri/releases) [![v0.13.2](https://img.shields.io/badge/version-v0.13.2-0284C7?style=flat-square)](https://github.com/choism4/gouri/releases) [![Go Reference](https://pkg.go.dev/badge/github.com/choism4/gouri.svg)](https://pkg.go.dev/github.com/choism4/gouri) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE) [![CGO_ENABLED=0](https://img.shields.io/badge/CGO__ENABLED-0-10b981?style=flat-square)](CONTRIBUTING.md) [![Platforms](https://img.shields.io/badge/OS-macOS%20%7C%20Windows%20%7C%20Linux-zinc?style=flat-square)](#아키텍처) [![GitHub Stars](https://img.shields.io/github/stars/choism4/gouri?style=flat-square)](https://github.com/choism4/gouri/stargazers) [![Live Site](https://img.shields.io/badge/Site-choism4.github.io%2Fgouri-10b981?style=flat-square)](https://choism4.github.io/gouri/)

> 데스크톱은 cgo를 사용하지 않습니다. [모바일 실험](mobile/README.md)에서만 cgo 브리지를 사용합니다.

**독립형 순수 Go 데스크톱 앱 프레임워크 (zero cgo 웹뷰) — Rust Tauri 대안 Go 런타임으로 캐시 부담을 100× 이상 줄입니다.** 비대한 `target/` 디렉터리 대신 순수 Go(`CGO_ENABLED=0`)로 네이티브 데스크톱 앱을 배포하세요: 1초 미만의 증분 컴파일 루프, 병렬 워크트리 간 단일 `GOCACHE` 공유, 완전한 Zero-Cgo, `gouri://` 바이너리 스트리밍, 에이전트 네이티브 `--smoke-test` 실 웹뷰 검증까지 기본 제공합니다. 인터랙티브 [Worktree 캐시 & 빌드 계산기](https://choism4.github.io/gouri/)도 직접 확인해 보세요.

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri는 `CGO_ENABLED=0` 상태에서 Go 코드로 각 운영체제의 네이티브 WebView를 직접 호출합니다: macOS는 [`ebitengine/purego`](https://github.com/ebitengine/purego) 기반 `AppKit`/`WKWebView`, Windows는 순수 Go `syscall` COM vtable 기반 `Win32`/`WebView2`, Linux는 `purego` 기반 `GTK3`/`WebKitGTK`(`4.1`). 외부 핵심 Go 모듈 의존성은 단 2개뿐이며 빌드 시 Rust, Xcode, MSVC, MinGW, gcc 컴파일러가 전혀 필요하지 않습니다. GitHub Actions `macos-15`(Apple M1 VM, 3코어, 7 GiB RAM, run `52966929181`, 스타터 페어 `examples/smoke-app` vs `tauri-starter`, 클린 `CARGO_HOME`, `2026-12-31`) 기준 warm 1줄 증분 리빌드는 Gouri `1.31 s`, Tauri `37.52 s`입니다.

> **현재 상태 (`v0.13.2` — `v0.4.0`부터 3-OS Capability 격리, WebView 훅 및 Tauri v2 데스크톱 호환성):** `v0.6.0`에서 창 코드가 새로 바뀌었습니다. GitHub의 **macOS**(`arm64`·`amd64`, `WKWebView`), **Windows**(`amd64`, `WebView2`), **Linux**(`amd64`, `WebKitGTK 4.1`) 머신과 Ubuntu `arm64` 머신에서 실제 창을 띄워 검증했습니다. 직접 보유한 Mac과 Windows PC에서의 이전 검증은 바뀌기 전 창 코드로 한 것입니다. 모두 `CGO_ENABLED=0` 순수 Go(`Go stdlib + ebitengine/purego + golang.org/x/net`, 외부 의존성 2개)로 구동되며, 창/오리진별 IPC 권한 격리(`DisableIPC` + `IPCPolicy`), 3-OS 공통 WebView 네비게이션/다운로드/라이프사이클 훅, 자동 CSP 전달, Zero-Cgo 내장 Tauri v2 플러그인을 제공합니다.

---

## 왜 Gouri인가?

![Gouri Hero Demo](docs/assets/demo.gif)

1. **하나의 `GOCACHE`, Rust·C 툴체인 제로.** macOS `AppKit`/`WKWebView`(`purego`), Windows `Win32`/`WebView2`(순수 Go `syscall` COM vtable), Linux `GTK3`/`WebKitGTK`(`purego`)를 `CGO_ENABLED=0`로 바인딩하여 빌드 시 Xcode, MSVC, MinGW, gcc가 전혀 필요 없습니다. 누구나 직접 확인할 수 있는 공개 예제 앱 2종(`v0.13.0`, GitHub Actions `macos-15` CI 실측, 클린 `CARGO_HOME`, wrapper/jobs 제한 없음)에서 OpenPencil 14개 워크트리는 `89.66 GiB` 대신 공유 `GOCACHE` `402.2 MiB`(전체 바이너리 포함 `1,019.4 MiB`, `228.2×` / `90.1×`, run `53041032571`), NeoHtop 20개 워크트리는 `63.77 GiB` 대신 공유 `GOCACHE` `415.0 MiB`(전체 바이너리 포함 `1,280.7 MiB`, `157.4×` / `51.0×`, run `53011479245`)를 공유합니다. 재현 가능한 스타터 페어에서는 `16.26 GiB` 대신 `290.95 MiB`(`57×`, `0.813 GiB × 20` 계산값)를 공유하고, 이전의 더 큰 비공개 756-커맨드 앱에서는 `74 GB` 대신 `185 MB`(`400×`, `~3.7 GB × 20` 계산값)를 공유했습니다.
2. **실제 WebView 검증을 1초 미만으로.** `gouri dev --smoke-test`는 앱을 컴파일하고 실제 네이티브 WebView(`WKWebView`, `WebView2`, `WebKitGTK`)를 띄운 뒤 JSON IPC, `gouri://` 바이너리 + HTTP 206 Range, 플러그인 동작을 확인하고 구조화된 JSON(`"smoke.pass"`)을 출력한 다음 종료 코드 `0`으로 종료합니다(이전 `v0.1.0-bootstrap`, `2026-12-06`: macOS **0.631 s**, CI 재측정 예정; Windows **0.80 s**).
3. **`gouri://` 커스텀 스킴 기반 원시 바이너리 스트리밍.** `pkg/ipc.BinaryRegistry`가 네이티브 커스텀 스킴 핸들러(`WKURLSchemeHandler`, `WebView2` `WebResourceRequested`, `WebKitGTK` URI 스킴)를 통해 `[]byte` 페이로드를 JSON/base64 오버헤드 없이 곧장 프런트엔드 `ArrayBuffer`로 스트리밍하며 RFC 7233 HTTP 206 Range도 지원합니다. macOS에서 1 MiB WebView fetch는 `performance.now()` 타이머 하한인 **1.00 ms**에 도달하고, 인프로세스 `pkg/protocol` 라우팅은 4 MiB를 중앙값 **6.917 µs**로 처리합니다.
4. **Tauri 앱을 옮기려면** `gouri migrate`로 기존 설정, 권한과 Rust 명령 시그니처를 읽어 `gouri.conf.json`, Go 바인딩과 `package main` 백엔드를 생성하세요. 프론트엔드는 그대로 두고 명령 구현을 Go로 옮기세요.

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## 공개 검증 가능 마이그레이션 쇼케이스 (클론 & 직접 검증)

> **공개 MIT 쇼케이스 버전 안내:** [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)(`10.4k★`)와 [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)(`9.6k★`)는 이제 Gouri **`v0.13.0`**을 사용하며 GitHub Actions **`macos-15`**(Apple M1 VM, 3코어, 7 GiB RAM, 클린 `CARGO_HOME`, wrapper/jobs 제한 없음; OpenPencil: `14` 워크트리 실측, run `53041032571`; NeoHtop: `20` 워크트리 실측, run `53011479245`)에서 재측정했습니다. [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)(`160k★`)와 [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)(`1.3k★`)는 Apple M4 Pro(12코어)의 **`v0.4.0`** 수치를 유지합니다(저장소는 `v0.5.0` 사용, 두 앱의 20-워크트리 Rust 수치는 `target/` 1개 실측값 × 20 계산값). 각 표의 수치는 해당 앱별 측정 결과이며 756-커맨드 앱이나 다른 앱과 동일하지 않습니다.

### CC Switch (`farion1231/cc-switch`, 160k★ MIT — Claude Code / Codex / OpenCode 데스크톱 앱)

> **아키텍처 안내 (선행 고지):** CC Switch는 4개 쇼케이스 중 유일하게 엔드투엔드 100% 순수 Go가 아닌 하이브리드 구성입니다. 데스크톱 셸(WebView, 창, 트레이, 메뉴, 자동 실행, 딥링크, 업데이터, 로그)은 `CGO_ENABLED=0` 순수 Go로 구현했고, 도메인 로직은 Tauri 의존성이 없는 C-ABI `cdylib`로 분리해 `purego.Dlopen`으로 로드합니다(`cdylib`는 1회 빌드 `81.0 s`). 나머지 3개 쇼케이스(`OpenPencil`, `NeoHtop`, `ApiArk`)는 100% 순수 Go입니다. 규모가 큰 네이티브 도메인 코드를 가진 실제 앱이 선택하는 현실적인 Rung 2 하이브리드 마이그레이션 경로를 투명하게 보여드리기 위해 공개하며, 아래 표의 개발 루프 수치는 매일 반복 수정하는 Go 데스크톱 셸 기준입니다.

[`farion1231/cc-switch`](https://github.com/farion1231/cc-switch)(Rust `433k` LOC, `373`개 Tauri 커맨드)를 Gouri의 **Rung 2 하이브리드 아키텍처**(`WKWebView`/`window`/`webview.setZoom`/`tray`/`menu`/`autostart`/`deep-link`/`updater`/`log`를 담당하는 100% 순수 Go `CGO_ENABLED=0` 데스크톱 셸 + `purego.Dlopen`으로 로드하는 Zero-Tauri/Zero-WRY/Zero-TAO/Zero-WebKit C-ABI 도메인 `cdylib`)로 [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri)(`v0.4.0` 업그레이드 완료)에 포팅했으며, **`src/` 및 `src-tauri/` 0줄 수정**과 **373/373 커맨드 이식**을 완료했습니다(`v0.4.0` 기준 3-OS `CGO_ENABLED=0` 컴파일 및 창별 Capability 경계 검증 완료):

![CC Switch running live on macOS WKWebView with Gouri](docs/assets/cc-switch-gouri-live.png)

| 지표 (Apple M4 Pro, 언스로틀 12코어) | Rust Tauri v2 (`src-tauri/`) | Gouri Go 셸 (`CGO_ENABLED=0`) | 차이 |
| --- | ---: | ---: | --- |
| 클린 릴리즈 빌드 (Go 셸; 1회성 Zero-Tauri `cdylib`: `81.0 s`) | `175.97 s` | **`3.55 s`** | **`49.6×` 빠름** |
| 클린 디버그 빌드 | `96.53 s` | **`3.74 s`** | **`25.8×` 빠름** |
| 1줄 수정 증분 리빌드 (3회 중앙값) | `20.59 s` | **`0.445 s`** | **`46.3×` 빠름** |
| 20-워크트리 캐시 (`20 × target/` vs 공유 `GOCACHE`) | `95.1 GiB` | **`137.5 MiB`** | **`708×` 디스크 절감** |
| 합산 릴리즈 아티팩트 (`49 MB` vs `17 MB` Go + `27 MB` `cdylib`) | `49 MB` | **`44 MB`** | 합산 `-5 MB` |
| 커맨드 & UI 호환성 | `373` 커맨드 | **`373/373` 포팅 · `src/` 수정 `0`** | UI 재작성 제로 |

*참고: 위 Rust 시간은 Cargo 2잡 제한이 적용되었을 수 있는 컴퓨터에서 측정된 값이며 확인되지 않았습니다.*

### OpenPencil (`open-pencil/open-pencil`, 10.4k★ MIT 오픈소스 Figma 대안)

[`open-pencil/open-pencil`](https://github.com/open-pencil/open-pencil)(57개 macOS Tauri 커맨드, Vue + CanvasKit WebGL/WASM 디자인 에디터)을 100% 순수 Go(`CGO_ENABLED=0`)로 [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri)(현재 `v0.13.0` 사용)에 마이그레이션했습니다. **`src/` 0줄 수정**으로 **57/57 커맨드 포팅**(`pkg/plugin/menu` 네이티브 메뉴, `pkg/plugin/updater` Minisign 업데이터, macOS 시스템 폰트 522종, `.fig` zstd 압축, 바이너리 IPC 채널 포함):

![OpenPencil running live on macOS WKWebView with Pure Go Gouri](docs/assets/open-pencil-gouri-live.png)

| 지표 (`macos-15` CI, Gouri `v0.13.0`, run `53041032571`) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 차이 |
| --- | ---: | ---: | --- |
| 클린 릴리즈 빌드 (strip 적용) | `525.77 s` | **`34.12 s`** | **`15.4×` 빠름** |
| 클린 디버그 빌드 | `232.23 s` | **`34.98 s`** | **`6.6×` 빠름** |
| 1줄 수정 증분 리빌드 (3회 중앙값) | `7.71 s` | **`2.62 s`** | **`2.9×` 빠름** |
| 14-워크트리 캐시, debug + release (실측) | `89.66 GiB` | **`402.2 MiB`** (전체 바이너리 포함 `1,019.4 MiB`) | **`228.2×` / `90.1×` 절감** |
| strip 적용 릴리즈 바이너리 | `12.66 MiB` | `18.12 MiB` | **`1.43×` 큼** |
| 커맨드 & UI 호환성 | `57` 커맨드 | **`57/57` 포팅 · `src/` 수정 `0`** | UI 재작성 제로 |

*GitHub Actions `macos-15`([run `53041032571`](https://github.com/choism4/gouri/actions/runs/53041032571), Apple M1 VM, 3코어, 7 GiB RAM, 클린 `CARGO_HOME`, `rustc 1.98.1`, `go1.26.12`, wrapper/jobs 제한 없음) 실측. `b`는 350분 타임아웃 전까지 `14` 워크트리를 완료했습니다(남은 공간 `113.57 GiB`). `a`(`446.1 MiB` / 전체 바이너리 포함 `1,327.8 MiB`)와 공유 `CARGO_TARGET_DIR`(`9.68 GiB`)는 `20`을 완료했습니다.*

### NeoHtop (`Abdenasser/neohtop`, 9.6k★ MIT Tauri v2 앱)

[`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop)(18개 Tauri 커맨드, SvelteKit + 실시간 CPU/메모리/GPU/프로세스 모니터링)을 100% 순수 Go(`CGO_ENABLED=0`)로 [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri)(현재 `v0.13.0` 사용)에 마이그레이션했습니다. **`src/` 0줄 수정**으로 **18/18 커맨드 포팅**(Mach/libproc 텔레메트리, IOKit Apple Silicon GPU 통계, `NSWorkspace` 네이티브 앱 아이콘, `NSStatusBar` 트레이 컴패니언 포함):

![NeoHtop running live on macOS WKWebView with Pure Go Gouri](docs/assets/neohtop-gouri-live.png)

| 지표 (`macos-15` CI, Gouri `v0.13.0`, run `53011479245`) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 차이 |
| --- | ---: | ---: | --- |
| 클린 릴리즈 빌드 (strip 적용) | `255.71 s` | **`24.79 s`** | **`10.3×` 빠름** |
| 클린 디버그 빌드 | `152.88 s` | **`24.35 s`** | **`6.3×` 빠름** |
| 1줄 수정 증분 리빌드 (3회 중앙값) | `13.59 s` | **`1.79 s`** | **`7.6×` 빠름** |
| 20-워크트리 캐시, debug + release (실측) | `63.77 GiB` | **`415.0 MiB`** (전체 바이너리 포함 `1,280.7 MiB`) | **`157.4×` / `51.0×` 절감** |
| strip 적용 릴리즈 바이너리 (프론트엔드 포함) | `5.69 MiB` | `18.03 MiB` | **`3.17×` 큼** |
| 커맨드 & UI 호환성 | `18` 커맨드 | **`18/18` 포팅 · `src/` 수정 `0`** | UI 재작성 제로 |

*GitHub Actions `macos-15`([run `53011479245`](https://github.com/choism4/gouri/actions/runs/53011479245), Apple M1 VM, 3코어, 7 GiB RAM, 클린 `CARGO_HOME`, `rustc 1.101.0`, `go1.26.12`, wrapper/jobs 제한 없음) 실측. `a`, `b`, 공유 `CARGO_TARGET_DIR`(`3.20 GiB`, `7.9×` `a1` / `2.6×` `a2`) 모두 `20` 워크트리를 완료했습니다.*

### ApiArk (`berbicanes/apiark`, 1.3k★ MIT Tauri v2 앱)

[`berbicanes/apiark`](https://github.com/berbicanes/apiark)(117개 Tauri 커맨드, Rust 16,745 LOC, React 19 + Monaco Editor) 역시 100% 순수 Go(`CGO_ENABLED=0`)로 [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri)(`v0.4.0` 업그레이드, 3-OS `CGO_ENABLED=0` 컴파일 및 창별 Capability 경계 검증 완료)에 마이그레이션했습니다. **`apps/desktop/src/` 0줄 수정**으로 **117/117 커맨드 포팅**:

![ApiArk running on Pure Go Gouri WKWebView](docs/assets/apiark-gouri-live.png)

| 지표 (Apple M4 Pro, 언스로틀 12코어) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | 차이 |
| --- | ---: | ---: | --- |
| 클린 릴리즈 빌드 (strip 적용) | `173.88 s` | **`10.07 s`** | **`17.3×` 빠름** |
| 클린 디버그 빌드 | `48.02 s` | **`9.79 s`** | **`4.9×` 빠름** |
| 1줄 수정 증분 리빌드 | `4.57 s` | **`1.30 s`** | **`3.5×` 빠름** |
| 20-워크트리 캐시 (`20 × target/` vs 공유 `GOCACHE`) | `96–148 GiB` | **`218 MiB`** | **`451–695×` 디스크 절감** |
| 커맨드 & UI 호환성 | `117` 커맨드 | **`117/117` 포팅 · `apps/desktop/src/` 수정 `0`** | UI 재작성 제로 |

*참고: 위 Rust 시간은 Cargo 2잡 제한이 적용되었을 수 있는 컴퓨터에서 측정된 값이며 확인되지 않았습니다.*

> **쇼케이스 버전:** OpenPencil(`10.4k★`)과 NeoHtop(`9.6k★`)은 Gouri `v0.13.0`을 사용합니다(GitHub Actions `macos-15`, Apple M1 VM, 3코어, 7 GiB RAM 실측). CC Switch(`160k★`)와 ApiArk(`1.3k★`)는 Apple M4 Pro(12코어)의 `v0.4.0` 수치를 유지합니다(저장소는 `v0.5.0` 사용).

---

## Wails v2, Rust Tauri v2, Electron과의 비교

| 비교 항목 | Gouri (순수 Go / Zero-Cgo) | Wails v2 (Go + Cgo) | Rust Tauri v2 | Electron |
| --- | --- | --- | --- | --- |
| **Cgo / 네이티브 컴파일러 필요 여부** | **불필요** (`CGO_ENABLED=0` — Xcode/MSVC/MinGW/gcc 불필요) | 필요 (Cgo + Xcode / gcc / MinGW) | 필요 (Rust + Cargo + C 링커) | 불필요 (Node + Chromium) |
| **빌드 캐시 (20 워크트리, 스타터 페어, `2026-12-31`)** | **`290.95 MiB`** 공유 `GOCACHE` | 공유 Go + Cgo 캐시 (참고) | `16.26 GiB` (`0.813 GiB × 20`, 계산값) | 워크트리별 `node_modules` |
| **클린 빌드 (스타터 페어, release, `macos-15` CI)** | **`27.20 s`** | `5–15 s` (참고) | **`154.26 s`** | `10–45 s` (참고) |
| **1줄 수정 리빌드 (release, `macos-15` CI)** | **`1.31 s`** | `1–4 s` (참고) | **`37.52 s`** (`incremental=false`) | `0.5–3 s` (참고) |
| **런타임 코어** | **`Go stdlib + ebitengine/purego + golang.org/x/net`** (외부 의존성 `2`개, 3-OS Zero-Cgo) | Go + Cgo 네이티브 OS 바인딩 | Rust `wry` / `tao` 런타임 | Chromium + Node.js 런타임 |
| **스타터 번들 / 바이너리 크기 (macOS)** | `20.57 MiB` strip `.app` | `8–15 MiB` (참고) | **`11.06 MiB`** strip 바이너리 (더 작음) | `120–200+ MiB` (참고) |
| **내장 에이전트 `--smoke-test`** | **지원** (macOS `0.63 s` [`v0.1.0-bootstrap`, `2026-12-06`] · Windows `0.80 s` · Linux `xvfb-run`) | 미내장 (외부 WebDriver) | 미내장 (`tauri-driver` / WebDriver) | 미내장 (Playwright 등 외부 도구) |
| **Tauri v2 프런트엔드 호환성** | **지원** (`@tauri-apps/api` + 공식 플러그인 심, `src/` 0줄 수정) | 미지원 (Wails JS 런타임) | 네이티브 (`@tauri-apps/api`) | 미지원 (Electron preload/IPC) |
| **데스크톱 & 플러그인 호환성 (`v0.4.0`부터; 현재 `v0.13.2`)** | **데스크톱 기능** (창/오리진별 `IPCPolicy` + `DisableIPC`, 자동 CSP, 3-OS `OnNavigation`/`UserAgent`/`OnPageLoad`/`OnDownload`, 창 간 `event.emit()`, `opener`, `tray`, `menu` 체크마크, `vibrancy`, 단축키, `autostart`, `window-state`, `deep-link`, `updater`, `fs` watch, `sql`, `os`, 실제 3-OS `clipboard`/`shell`/`notification`, `single-instance`, `ipc.Channel`, Hardened Runtime/공증/DMG) | 핵심 데스크톱 + 메뉴/다이얼로그 | 공식 + 커뮤니티 플러그인 생태계 | 데스크톱 전반 + Node 생태계 |
| **크로스 플랫폼 런타임 (`v0.4.0`부터; 현재 `v0.13.2`)** | **macOS, Windows, Linux** (3-OS 실기 검증 완료, `CGO_ENABLED=0`) | 성숙 (macOS, Windows, Linux) | 성숙 (macOS, Windows, Linux, iOS, Android) | 성숙 (macOS, Windows, Linux) |

> **솔직한 트레이드오프:** Rust Tauri v2와 Wails v2는 수년간의 프로덕션 검증과 더 넓은 서드파티 플러그인 생태계를 갖추고 있으며, Tauri v2는 iOS/Android 모바일까지 지원합니다. Gouri `v0.13.2`(`v0.4.0`부터 데스크톱 기능 동등성 달성)은 C/C++ 빌드 툴체인 없이 `CGO_ENABLED=0`로 macOS(`WKWebView`), Windows(`WebView2`), Linux(`WebKitGTK 4.1`) 실기 검증 백엔드와 창/오리진별 IPC 권한 격리, 3-OS WebView 훅, 내장 Tauri v2 데스크톱 플러그인을 제공합니다. Zero-Cgo 빌드, 1초 미만 컴파일/검증 루프, 병렬 에이전트 워크트리의 단일 `GOCACHE` 공유, 또는 Tauri v2에서의 순수 Go 마이그레이션 경로가 필요하다면 Gouri가 최적입니다.

### 새 기능 및 Tauri v2 데스크톱 호환성 (`v0.4.0`부터; 현재 릴리즈 `v0.13.2`, 전체 `CGO_ENABLED=0`)

모든 내장 데스크톱 프리미티브는 `CGO_ENABLED=0`로 컴파일되며 대응하는 `@gouri-apps/tauri-compat` JS/TS 바인딩을 함께 제공합니다(마이그레이션한 `src/` 수정 `0`줄):

- **`v0.13.2` Tauri 이식**은 기존 프론트엔드를 유지하고 기본적으로 원본 설정을 참조합니다. 명령 본문을 Go로 옮기면 지원하는 시작 동작과 창, 트레이, 플러그인 동작을 유지할 수 있습니다. [호환 범위](docs/tauri-compatibility.md)를 확인하세요.
- **`v0.8.0` 설치 파일** — `gouri build`가 RPM을 지원하고 Tauri의 NSIS·WiX 템플릿을 사용합니다. AppImage에는 GTK 3와 WebKitGTK가 포함됩니다.
- **Rust 코드를 Go로 옮긴 Tauri 공식 플러그인 24개(`v0.7.0`부터):** autostart, cli, clipboard-manager, deep-link, dialog, fs, global-shortcut, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell, single-instance, sql, store, updater, upload, websocket, window-state. 페이지는 원래의 `@tauri-apps/plugin-*` 패키지를 그대로 씁니다. 앱은 `gourirt.WithTauriPlugins`로 플러그인을 하나씩 추가하고, `gouri migrate`는 이 줄을 자동으로 써 줍니다. Stronghold는 아직 지원하지 않습니다. 개발 브랜치에서는 SQLite 외에 MySQL과 PostgreSQL 드라이버도 선택할 수 있습니다. [`docs/tauri-compatibility.md`](docs/tauri-compatibility.md) 참고.
- **창/오리진별 IPC 권한 격리(`DisableIPC` + `IPCPolicy`) 및 자동 CSP:** `WindowOptions.DisableIPC`와 fail-closed `IPCPolicy`(`DisableIPCWindows`, `Windows`·`AllowedOrigins`·`AllowedCommands`·`DeniedCommands`·`DefaultDeny`를 매칭하는 `CapabilityRule`)를 WebView 브리지 주입과 `Router` 디스패치 양쪽에서 강제해 외부/비신뢰 창을 격리하며, `gouri://` 에셋 응답에 `app.security.csp` 기반 `Content-Security-Policy` 헤더를 자동 주입합니다.
- **3-OS 공통 WebView 훅 & 동기 닫기 가드:** `WKWebView`, `WebView2`, `WebKitGTK` 전반에서 일관된 `OnNavigation`, `UserAgent`(앱/창 단위), `OnPageLoad`(`started`/`finished`/`failed`), `OnDownload`(가로채기 + 커스텀 `DestinationPath` + 완료 콜백)를 제공하며, 동기 `onCloseRequested`의 `preventDefault()`를 `OnWindowCloseRequested`에 연결하고 `plugin:event|*` 기반 창 간 `event.emit()` / `emitTo()` 브로드캐스트를 지원합니다.
- **선언적 `WindowOptions`, Vibrancy 및 메뉴 체크마크:** 선언적 `WindowOptions`(`Vibrancy`, `TrafficLightPosition`, `Decorations`, `Shadow`, `Maximizable`, `Minimizable`, `Center`, `Theme`, `AlwaysOnTop`, `SkipTaskbar`, `TitleBarStyle`, `HiddenTitle`, `Transparent`, `UserAgent`, `DisableIPC`), `MenuItem.Checked` / `Enabled` 상태, `OnExitRequested` / `OnOpenURLs` / `OnReopen`, 네이티브 `tauri://drag-drop`, `plugin:window|*` 제어를 제공합니다.
- **실제 3-OS 데스크톱 플러그인(`@tauri-apps/plugin-opener`, 클립보드, 셸, 알림):** 스킴 검증이 포함된 Zero-Cgo `@tauri-apps/plugin-opener`(`openUrl`, `openPath`, `revealItemInDir`), 실제 3-OS `clipboard`(`NSPasteboard`, Win32 `user32.dll` Unicode 클립보드, Linux Wayland `wl-copy`/`wl-paste` 및 X11 `xclip`/`xsel`), `shell`(`open`, `ShellExecuteW`, `xdg-open`), `notification`(macOS 네이티브, Windows PowerShell Toast, Linux `notify-send` / `gdbus` `org.freedesktop.Notifications`)과 함께 `tray`, `menu`, `global-shortcut`, `autostart`, `window-state`, `deep-link`, `os`, `log`, `single-instance`를 기본 내장합니다.
- **스토리지, 파일 감시, 스트리밍 & 자동 업데이트:** 타입 안전 `ipc.Channel<T>` 스트리밍, 원시 `gouri://` 바이너리 + RFC 7233 HTTP 206 Range 스트리밍, 스코프 제한 및 재귀/디바운스/즉시 감시(`watch`, `watchImmediate`, `unwatch`)를 갖춘 `plugin:fs`, `database/sql` 기반 Zero-Cgo `plugin:sql`, Minisign Ed25519 검증 `plugin:updater`, `bundle.targets` 기반 `gouri build` 인스톨러(`.dmg`, 순수 Go `.deb`, `.AppImage`, NSIS `-setup.exe`, WiX `.msi` — 각 OS CI에서 설치 및 제거까지 실증), 업데이터 아티팩트(`bundle.createUpdaterArtifacts`: 서명된 `.app.tar.gz` 또는 인스톨러, `.sig`, `latest.json` — CI에서 `tauri-plugin-updater` 자체 코드로 검증), `tauri signer`와 호환되는 `gouri signer` 키 도구, macOS Hardened Runtime 서명·공증·DMG 패키징을 지원합니다.
  - **업데이터 서명 검증은 필수입니다.** `tauri-plugin-updater`와 마찬가지로 `pkg/plugin/updater`는 Minisign 공개 키(`plugins.updater.pubkey` 또는 `updater.WithPublicKey`)가 설정되지 않으면 업데이트 다운로드를 거부합니다. `updater.WithoutSignatureVerification()`은 인스톨러가 자체적으로 무결성을 검증하는 임베딩 환경만을 위한 명시적 **unsafe** 옵트인이며, 그렇지 않은 경우 업데이트 엔드포인트를 장악한 공격자가 임의 코드를 배포할 수 있으므로 설정 시 시작 로그에 경고를 출력합니다.

---

## 30초 퀵스타트

macOS, Windows, Linux에서 Go 1.25+만 설치하면 바로 시작할 수 있습니다. 빌드 시 Xcode, MSVC, MinGW, gcc 컴파일러가 필요 없습니다(Linux는 런타임에 시스템 `libgtk-3`와 `libwebkit2gtk-4.1`을 동적 로드하며, Windows는 Microsoft Edge WebView2를 동적 로드합니다).

### 1. `gouri` 설치

```sh
# Homebrew (macOS)
brew install choism4/tap/gouri

# 원라인 인스톨러 (macOS arm64, Linux amd64/arm64 사전 빌드 바이너리 + go install 폴백)
curl -fsSL https://raw.githubusercontent.com/choism4/gouri/main/scripts/install.sh | sh

# 또는 macOS, Windows, Linux에서 Go로 직접 Zero-Cgo 설치
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.13.2
```

또는 로컬 클론에서 바로 실행할 수 있습니다:

```sh
git clone https://github.com/choism4/gouri
cd gouri
```

### 2. 앱 생성, 검증 및 패키징

```sh
# 독립형 순수 Go 데스크톱 앱 스캐폴딩
gouri init my-app

# 빌드 + 실제 네이티브 WebView 부팅 + IPC 스모크 체크 (warm 기준 1초 미만)
gouri dev --dir ./my-app --smoke-test

# 파일 변경 감시 리빌드와 함께 라이브 창 실행
gouri dev --dir ./my-app

# strip 적용 네이티브 번들 패키징 (macOS .app, 아이콘/버전/매니페스트 포함 Windows GUI .exe, Linux ELF + .desktop)
gouri build --dir ./my-app
```

### 3. Rust Tauri에서 마이그레이션하기

```sh
# gouri-backend/ (main.go, go.mod, gouri.conf.json, backend_migrated.go)와 선택 사항인 .gouri/tauri-compat/ 생성
gouri migrate ./your-tauri-app

# 자율 마이그레이션용 내장 코딩 에이전트 스킬 설치
gouri skill install
# 이후 코딩 에이전트에서 실행: /tauri-to-gouri ./your-tauri-app
```

`gouri migrate`는 `tauri.conf.json` 또는 `tauri.conf.json5`와 `tauri.<platform>.conf.json` 오버레이를 읽고, Gouri가 구현하지 않은 모든 Tauri 설정 키에 대해 경고를 출력합니다. `gouri dev`와 `gouri build`는 마이그레이션된 `beforeDevCommand`/`beforeBuildCommand`를 실행하며(`tauri dev`처럼 `devUrl` 대기 지원) `--config <json|file>` 병합 패치도 받습니다.

`@tauri-apps/api` 임포트와 이식된 플러그인의 npm 패키지를 그대로 두세요. 생성한 `main.go`가 네이티브 브리지에 플러그인을 등록합니다. `--no-compat` 옵션은 선택 사항인 JavaScript 호환 패키지 추출을 건너뜁니다. 같은 프론트엔드로 `gouri dev --dir ./gouri-backend --smoke-test`와 `gouri build --dir ./gouri-backend`를 실행하세요.

### 4. 검증 게이트 (레포 체크아웃)

```sh
# Gate 1: Zero-Cgo 검사 + interfaces.sha256 체크섬 잠금 + go vet + go test ./...
bash scripts/gate1.sh

# Gate 2: ./examples/smoke-app 빌드 + 헤드리스 WKWebView --smoke-test
bash scripts/gate2.sh

# Gate 3: 라이브 창 --hold 3s + System Events + screencapture 검증
bash scripts/gate3.sh
```

---

## 벤치마크와 솔직한 트레이드오프

### 1. 실전 756-커맨드 데스크톱 앱 (비공개, 이전 측정)

Apple M4 Pro에서 동일한 756-커맨드 데스크톱 앱을 Rust Tauri v2와 순수 Go Gouri(Go 1.26, `CGO_ENABLED=0`)로 비교한 이전 측정입니다. 공개 재현이 불가하며 `46f8d8838`에서 재측정하지 않았습니다.

| 지표 | Rust Tauri v2 | Gouri (순수 Go) | 차이 |
| --- | --- | --- | --- |
| 빌드 캐시 (20 워크트리) | `74 GB` (`~3.7 GB × 20`, 계산값) | **`185 MB`** 공유 `GOCACHE` | **`400×` 절감** |
| 클린 빌드 | `147–572 s` (`opt-level 0/1`) | **`4.60 s`** (3회 중앙값) | **`32–124×` 빠름** |
| 개발 리로드 (1줄 수정) | `44–53 s` (증분) | **`1.44 s`** (3회 중앙값) | **`31–37×` 빠름** |

### 2. 스타터 페어 (`examples/smoke-app` vs `benchmarks/repro/tauri-starter`)

Apple M4 Pro(12코어, 24 GiB RAM, macOS 27.0.1 `arm64`, `go1.26.0`, `rustc 1.98.1`, `cargo 1.98.1`)에서 `2026-12-31`에 Gouri 커밋 **`46f8d8838`**(`v0.13.0-14-g46f8d8838`)과 Tauri **`2.12.7`**(`tauri-plugin-fs =2.7.1`, `release`: `opt-level=3`, `strip=true`, `debug=false`, `incremental=false`, `lto=false`, `codegen-units=16`)을 나란히 측정했습니다. 원시 결과: [`docs/benchmarks/results.json`](docs/benchmarks/results.json), 측정 규칙 및 부하 설명: [`docs/benchmarks/methodology.md`](docs/benchmarks/methodology.md).

| 지표 | Gouri | Tauri | 비고 |
| --- | ---: | ---: | --- |
| 클린 빌드 (`macos-15` CI, run `52966929181`) | **27.20 s** | **154.26 s** | `5.7×` 빠름 (교대 5회, 클린 `CARGO_HOME`) |
| 1줄 증분 리빌드 (warm, `macos-15` CI) | **1.31 s** | **37.52 s** | `28.7×` 빠름 (교대 5회) |
| strip 바이너리 | 20.69 MiB (`21,691,954 B`) | **11.06 MiB** (`11,595,984 B`) | **Gouri가 1.87× 큼** |
| `.app` 번들 (`gouri build`) | 20.57 MiB (`21,568,964 B`) | — (+~18 KiB plist/icon) | **Gouri가 1.86× 큼 (+9.51 MiB)** |
| 호스트 + WebKit 메모리·시작 시간 | 아래 표 참조 (`benchmarks/repro/gouri-starter`) | 아래 표 참조 (`benchmarks/repro/tauri-starter`) | CI 실측 (`2026-12-31`, run `52911817012`) |

#### 메모리·시작 시간 (`benchmarks/repro/gouri-starter` vs `benchmarks/repro/tauri-starter`, CI run `52911817012`)

`2026-12-31` [GitHub Actions `macos-15`](https://github.com/choism4/gouri/actions/runs/52911817012)(Apple M1 VM, 3코어, 7 GiB RAM, 교대 순서 유효 실행 각 10회, 동일 페이지, 첫 ping 백엔드 도달 시점 측정, 3초 후 메모리 샘플링)에서 Gouri **`14bc389`**(`v0.13.0` + 이후 커밋 26개)와 Tauri **`2.12.7`**을 측정했습니다. **메모리 풋프린트(memory footprint)**는 macOS 활성 상태 보기가 표시하는 값이며 주요 수치로 사용합니다. **Tauri가 메모리를 더 적게 사용합니다.**

| 지표 — 중앙값 (최소~최대) | Gouri (`gouri-starter`) | Tauri (`tauri-starter`) | 차이 |
| --- | ---: | ---: | --- |
| 메모리 풋프린트, 앱 + WebKit | 65.98 MiB (65.02~67.06) | **55.0 MiB** (54.09~55.06) | **Gouri 1.20× 더 많음** |
| 메모리 풋프린트, 앱 프로세스만 | 26.5 MiB (26~27) | **17.0 MiB** (17~17) | **Gouri 1.56× 더 많음** |
| RSS, 앱 + WebKit | 158.58 MiB (149.05~159.36) | **136.75 MiB** (131.75~141.78) | **Gouri 1.16× 더 많음** |
| 첫 ping까지 시작 시간 | 1.39 s (1.27~1.48) | **1.29 s** (1.23~1.37) | 아래 순서별 중앙값 참조 |

시작 시간은 양쪽 모두 두 그룹으로 나뉩니다(자기 직후 다시 실행하면 다른 앱 직후보다 약 0.12 s 빠름). 같은 순서(`order_in_round`)로 비교하면 1번 자리 `1.28 s` vs `1.23 s`(`+0.045 s`), 2번 자리 `1.40 s` vs `1.35 s`(`+0.046 s`)로 **비슷하며 이 환경에서 Gouri가 약간 느립니다**. 이 절대 시간은 소형 VM 기준이므로 다른 컴퓨터의 시간과 비교하지 마세요. (위 빌드 및 `20.57 MiB` 크기 표는 `examples/smoke-app` 기준입니다.)

#### 워크트리 빌드 캐시 (스타터 페어, release)

| 워크트리 | Gouri 공유 `GOCACHE` (실측) | Tauri 워크트리별 `target/` | 배율 | Tauri 공유 `CARGO_TARGET_DIR` |
| ---: | ---: | ---: | ---: | ---: |
| 1 | **282.35 MiB** | `0.813 GiB` (`832.40 MiB`) | `2.9×` | `0.813 GiB` (`832.36 MiB`) |
| 3 | — | `2.439 GiB` (실측) | — | **`0.813 GiB`** (`65.05 s` wall) |
| 5 | **284.16 MiB** | `4.06 GiB` *(계산값 `5×`)* | `14.6×` | — |
| 20 | **290.95 MiB** | `16.26 GiB` *(계산값 `20×`)* | **`57×`** | — (공유 시 `2.9×`) |

Gouri는 20개 git 워크트리를 모두 실제 빌드했습니다(`wt-2..20` 증가분 `+8.61 MiB`, 동시 20개 wall `127.83 s`). Tauri는 3개를 실제 빌드했으며 5개·20개는 계산값입니다. `CARGO_TARGET_DIR` 공유 시 20개 기준 `~15.4 GiB`를 절감하지만 Cargo 락으로 병렬 빌드가 직렬화됩니다(동시 3개 `65.05 s` vs 1개 클린 `37.86 s`).

### 3. 이전 스타터 측정 (`v0.1.0-bootstrap`, `2026-12-06`, 미재측정)

`--smoke-test` `0.631 s` (macOS), `gate1` `0.329 s`, 1 MiB `gouri://` fetch `1.00 ms`, 4 MiB 라우터 `6.917 µs`, 크로스 컴파일 `linux/amd64` `93.8 ms` / `windows/amd64` `96.8 ms`, strip 바이너리 `7.50 MiB`. (이전 단일 프로세스 RSS 수치는 `docs/benchmarks/results.json` 이력에만 보관합니다.)

### 로컬에서 재현하기

```sh
git clone https://github.com/choism4/gouri && cd gouri
bash benchmarks/repro/bench.sh

# 스타터 페어 및 워크트리 캐시
python3 benchmarks/repro/compare-pair.py --name starter --work-dir /path/to/scratch \
  --out-json results/starter.json --runs 3 --gouri-dir . --gouri-pkg ./examples/smoke-app \
  --gouri-edit examples/smoke-app/main.go --tauri-dir benchmarks/repro/tauri-starter \
  --tauri-edit src/main.rs --tauri-bin tauri-starter
WORKTREES=20 TARGET=./examples/smoke-app bash benchmarks/repro/worktree-cache.sh
APP_DIR=. MANIFEST_REL=benchmarks/repro/tauri-starter/Cargo.toml WORKTREES=3 \
  CARGO_PROFILE=release bash benchmarks/repro/tauri-worktree-cache.sh
```

### 현재 Rust Tauri v2와 Wails v2가 앞서는 영역

1. **모바일 타깃 & 생태계 성숙도 (Tauri v2 / Wails v2).** Tauri v2는 iOS·Android를 지원하며 두 프레임워크 모두 더 넓은 플러그인 생태계를 갖추고 있습니다.
2. **더 작은 스타터 바이너리 (Tauri).** Tauri strip 스타터 바이너리는 **11.06 MiB**, Gouri `.app`은 **20.57 MiB**(**1.86× 큼**)입니다. Go 런타임·GC·리플렉션 메타데이터와 `v0.6.0`의 창 코드 때문입니다.
3. **더 낮은 메모리 사용량 (Tauri).** `macos-15` CI([run `52911817012`](https://github.com/choism4/gouri/actions/runs/52911817012), `2026-12-31`, `v0.13.0` + 이후 커밋 26개, `gouri-starter` vs `tauri-starter`)에서 Tauri가 메모리를 더 적게 사용합니다. 활성 상태 보기 메모리 풋프린트는 앱 + WebKit **65.98 MiB** vs **55.0 MiB**(**1.20× 더 많음**), 앱 프로세스만 **26.5 MiB** vs **17.0 MiB**(**1.56× 더 많음**), RSS는 **158.58 MiB** vs **136.75 MiB**(**1.16× 더 많음**)입니다. 시작 시간은 비슷하며 이 환경에서 Gouri가 약간 느립니다.
4. **1개 워크트리 및 공유 `target/` 캐시 (Tauri).** 1개 워크트리이거나 `CARGO_TARGET_DIR`를 공유하면 차이는 `57×`·`100×`가 아니라 `2.9×`입니다.
5. **Zero-GC CPU 집약적 연산 (Tauri).** 수치·DSP·코덱 루프에서는 GC 없는 LLVM 코드가 보통 **2–5×** 앞섭니다.

---

## 아키텍처

```text
gouri/
├── cmd/gouri/                    # CLI: init, dev (--smoke-test / watch), build, migrate, signer, skill
├── pkg/
│   ├── core/                     # 잠금 핵심 계약(interfaces.go + interfaces.sha256) 및 설정
│   ├── runtime/                  # 플랫폼 중립 App 팩토리 및 메인 스레드 디스패처
│   │   ├── darwin/               # 순수 Go macOS AppKit & WKWebView 런타임 (purego + objc/)
│   │   ├── windows/              # 순수 Go Windows Win32 & WebView2 런타임 (syscall COM vtables)
│   │   └── linux/                # 순수 Go Linux GTK3 & WebKitGTK 4.1 런타임 (purego)
│   ├── ipc/                      # Router, IPCPolicy 권한 격리, BindStruct 리플렉션, Channel<T>, BinaryRegistry, bridge.js, .d.ts 생성
│   ├── protocol/                 # gouri:// 커스텀 스킴 라우터, 자동 CSP 전달, FSAssetProvider, DevProxyProvider
│   ├── plugin/                   # Zero-Cgo 플러그인: window, event, opener, fs (+watch), sql, dialog, clipboard, shell, path, app, process, os, tray, menu, global-shortcut, autostart, window-state, deep-link, notification, single-instance, updater
│   ├── minisign/                 # tauri signer 호환 순수 Go Minisign Ed25519 키 및 서명
│   └── migrate/                  # Tauri v2 설정, capability, Rust 커맨드 스캐너/Go 코드 생성기
├── js/
│   ├── @gouri-apps/api/          # 네이티브 Gouri JS/TS IPC, 이벤트, 바이너리 SDK
│   └── @gouri-apps/tauri-compat/ # 드롭인 @tauri-apps/* 호환 심
├── examples/smoke-app/           # 엔드투엔드 순수 Go 레퍼런스 앱 (macOS, Windows, Linux)
├── skills/                       # 내장 tauri-to-gouri 및 gouri-maintainer 에이전트 스킬
└── scripts/                      # gate1.sh, gate2.sh, gate3.sh, install.sh, benchmark/run.sh
```

| 대상 플랫폼 | 컴파일 (`CGO_ENABLED=0`) | 네이티브 런타임 (`v0.4.0`부터; 현재 `v0.13.2`) |
| --- | --- | --- |
| macOS (`arm64` Apple Silicon) | 검증 완료 (`macos-15` CI `27.20 s` 클린 / `1.31 s` 증분) | **CI에서 검증 완료** (`AppKit` + `WKWebView` via `purego`) |
| Windows (`amd64`, `arm64`) | 검증 완료 (MSVC/MinGW 불필요) | **CI에서 검증 완료** (`amd64`; `Win32` + `WebView2 158` via 순수 Go `syscall` COM; `0.80 s` 스모크 테스트) |
| Linux (`amd64`, `arm64`) | 검증 완료 (gcc/`pkg-config` 불필요) | **실제 하드웨어 검증 완료** (`GTK3` + `WebKitGTK 4.1` via `purego`; HTTP 206 Range 검증 완료) |

---

## 기여 및 보안

[`CONTRIBUTING.md`](CONTRIBUTING.md), [`SECURITY.md`](SECURITY.md) 및 [인터랙티브 랜딩 페이지](https://choism4.github.io/gouri/)를 참고하세요. [`scripts/gate1.sh`](scripts/gate1.sh)와 [`skills/gouri-maintainer/SKILL.md`](skills/gouri-maintainer/SKILL.md)는 다음 네 가지 불변 규칙을 강제합니다:

1. **Zero Cgo (`CGO_ENABLED=0`).** `import "C"`나 네이티브 C/C++ 빌드 의존성을 금지합니다.
2. **핵심 계약 잠금.** [`pkg/core/interfaces.go`](pkg/core/interfaces.go)는 항상 [`pkg/core/interfaces.sha256`](pkg/core/interfaces.sha256)과 일치해야 합니다.
3. **바이너리 페이로드는 JSON 제외.** 원시 바이트는 `pkg/ipc.BinaryRegistry`와 `gouri://*/binary/*`로만 전송합니다.
4. **코어 플러그인 최소화.** 내장 플러그인은 OS 프리미티브에 집중하고, 도메인 로직은 `BindStruct` 서비스나 외부 `plugin.Plugin` 패키지로 분리합니다.

---

## Star 히스토리

[![Star History Chart](https://api.star-history.com/svg?repos=choism4/gouri&type=Date)](https://www.star-history.com/#choism4/gouri&Date)

Gouri가 디스크 공간이나 빌드 시간을 아껴주었다면 [GitHub](https://github.com/choism4/gouri)에서 ⭐로 응원해 주세요!
