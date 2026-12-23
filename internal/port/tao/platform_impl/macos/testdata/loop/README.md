# macOS loop recording

On a macOS GitHub Actions runner with Go 1.26 and stable Rust, from a fresh
archive of this commit, run

```sh
cd internal/port/tao/platform_impl/macos/testdata/loop
bash compare.sh
```

Both programs run real AppKit loops, each in a separate process with one
hidden window. Build caches and traces are under this directory's target.
The Rust program uses the published, unmodified tao 0.37.3. The Go test
requires both traces and checks the complete sequence of milestones. It
ignores unrelated window notifications, extra idle iterations and elapsed
wall time. It does not exercise Dock rendering, activity handoff, real input,
termination by the OS, DPI changes, panic or a second run.
