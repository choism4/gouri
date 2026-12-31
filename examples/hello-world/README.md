# Hello World (`pkg/gouri`)

A 23-line Pure Go (`CGO_ENABLED=0`) desktop application demonstrating:

- Zero-boilerplate setup via `pkg/gouri.New` (auto-discovers `gouri.conf.json`, `dist/`, and `capabilities/`)
- Reflection-free generic IPC command binding via `gouri.HandleValue` (preserves Go linker dead-code elimination)
- Static AST TypeScript binding generation via `gouri generate bindings`
- Built-in offscreen WebView self-verification via `gouri verify`

## Run

```sh
gouri doctor
gouri generate bindings --dir . --out dist/gouri.gen.ts
gouri verify --dir . --json
gouri dev --dir .
gouri build --dir .
```
