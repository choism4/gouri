# Gouri Roadmap

Gouri is a Pure Go runtime for building applications with native WebViews,
without Cgo (`CGO_ENABLED=0`). Today it targets desktop. The long-term
ambition is broader: one development loop — fast, shared-cache,
agent-friendly — across every platform and operating system where a native
WebView and a Go toolchain can reasonably meet.

This roadmap uses **Now / Next / Later** instead of dates. A tier moves
forward only when its technical prerequisites are demonstrated in public,
not when a calendar says so. Nothing below is a release promise.

## Guiding principles

1. **The development loop is the product.** Parallel agents and repeated
   edit–verify cycles are the default way software is now written. Every
   platform decision is judged by whether it keeps rebuilds fast, caches
   shared, and verification cheap.
2. **Zero Cgo is a constraint, not a slogan.** If a platform cannot be
   reached with `CGO_ENABLED=0`, that is stated plainly as a blocker
   rather than quietly dropping the guarantee.
3. **Native WebViews, honestly described.** Gouri uses the operating
   system's WebView (WKWebView, WebView2, WebKitGTK today). Engine
   differences between platforms are documented, not papered over.
4. **Migration over greenfield.** Tauri v2 migration support is a
   first-class path. Existing apps should be able to move without
   rewriting their frontend.
5. **Proof before promotion.** A platform is "supported" when there is a
   public, reproducible verification (build + boot + IPC smoke test),
   not when it compiles once on a maintainer's machine.

## Platform tiers

### Tier 1 — Desktop (Now)

| Platform | WebView | Status |
| --- | --- | --- |
| macOS | WKWebView | Supported (bundles default to `LSMinimumSystemVersion` 12.0; older versions not tested) |
| Windows | WebView2 | Supported (minimum Windows/WebView2 version not yet documented) |
| Linux | WebKitGTK | Supported (WebKitGTK 4.1 preferred, 4.0 fallback; Ubuntu tested, other distros not yet) |

Current focus for Tier 1:

- Stability of the core runtime, IPC, and plugin surface.
- Tauri v2 migration coverage and compatibility reporting.
- Packaging, signing, notarization, and updater flows per OS
  (today: DMG/deb/AppImage/NSIS/MSI installers, macOS codesign +
  notarization flags, signed updater artifacts; rpm not built).
- A published WebView support matrix documenting engine versions and
  known per-platform limitations.
- Reproducible benchmarks of the edit–verify loop (clean build,
  incremental rebuild, parallel worktrees, cache size).

### Tier 2 — Mobile and Web (Next)

| Platform | Likely WebView | Status |
| --- | --- | --- |
| iOS | WKWebView | Not yet supported; research |
| Android | Android WebView | Not yet supported; research |
| Web (browser) | The browser itself | Not yet supported; research |

Honest prerequisites and unknowns:

- **iOS.** Go programs on iOS face App Store and toolchain constraints
  (code signing, no arbitrary JIT, restricted dynamic loading). Whether
  the zero-Cgo approach can reach WKWebView APIs on iOS without Cgo is
  an open, untested question. A spike must demonstrate: build, sign,
  install on a real device, boot a WebView, and round-trip IPC.
- **Android.** Similar unknowns around how Go code is packaged and
  loaded, how the Android WebView is driven from Go without Cgo, and
  how the app lifecycle (pause/resume, process death) maps onto
  Gouri's runtime model is likewise untested.
- **Web.** "Web support" could mean compiling the Go backend to
  WebAssembly and running the frontend in a browser tab, but that
  changes the security and IPC model fundamentally (no native window,
  no OS capabilities). The intended semantics must be decided before
  any implementation; that design decision has not been made yet.
- **Shared work.** Mobile and web require the portable core (IPC,
  protocol, plugin contracts) to be cleanly separated from desktop
  platform adapters. That separation is a prerequisite, not an
  afterthought.

No Tier 2 platform will be announced as supported until the same
public verification bar as Tier 1 is met on real hardware.

### Tier 3 — Other operating systems and embedded (Later)

Examples include BSD variants, other desktop environments, and
embedded Linux devices with a WebView-capable display stack.

Honest prerequisites and unknowns:

- Each OS needs a maintained native WebView. Where none exists, Gouri
  cannot conjure one; bundling a browser engine would contradict the
  project's size and loop-speed goals.
- Embedded targets add constraints on memory, storage, display
  servers, and update mechanisms that have not been evaluated yet.
- Tier 3 work is expected to be community-driven: a platform moves up
  when a contributor is willing to own its adapter and its
  verification, not merely request it.

## Milestones (in order, not on a schedule)

1. **Now — Desktop trust.** Documentation site, support matrix,
   security model, reproducible benchmarks, and migration reporting
   that let a new user verify Gouri's claims in minutes.
2. **Now — Ecosystem basics.** Published JS/TS packages versioned with
   the runtime, framework templates, and a public plugin contract.
3. **Next — Core/adapter separation.** Portable core with platform
   adapters behind stable interfaces, proven by Tier 1 continuing to
   pass its verification gates unchanged.
4. **Next — Tier 2 spikes.** Public feasibility reports for iOS,
   Android, and Web, including negative results. A spike that fails
   honestly is a successful spike.
5. **Later — Tier 2 support.** Only for platforms whose spikes clear
   the verification bar.
6. **Later — Tier 3 and standardization.** Community platform
   adapters, conformance tests, and an agent-facing protocol so tools
   other than Gouri itself can build on the same contracts.

## Non-goals

- **Bundling a browser engine.** Gouri will not ship Chromium or an
  equivalent. If a platform lacks a native WebView, that is a stated
  limitation.
- **Hiding platform differences.** A lowest-common-denominator API
  that pretends WKWebView, WebView2, and WebKitGTK are identical helps
  no one. Differences are documented in the support matrix.
- **Replacing the frontend ecosystem.** Gouri does not mandate a UI
  framework. Your frontend stays yours.
- **Date-driven releases.** Features ship when verified, not to meet
  an announced date.
- **Silent scope creep in the core.** Domain logic belongs in
  applications and external plugins, not in the runtime.

## How decisions are made

- Roadmap changes are proposed in public (issue or discussion) with
  the technical prerequisite they depend on.
- A platform or feature is promoted when its verification exists in
  public and a maintainer accepts ownership of keeping it green.
- Decisions that trade off the guiding principles above (especially
  zero Cgo and loop speed) require explicit written rationale in the
  repository.
- See [GOVERNANCE.md](GOVERNANCE.md) for roles and process.

## How to influence this roadmap

- Open an issue describing your platform, your app, and what you have
  already verified yourself. Concrete reports move tiers; feature
  requests without evidence do not.
- Contribute a spike, a benchmark, or a migration report. Public
  proof is the fastest path to "supported."
