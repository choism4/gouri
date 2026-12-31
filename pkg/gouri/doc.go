// Package gouri provides a high-level, Go-first API for building Pure Go
// (CGO_ENABLED=0) desktop applications with minimal boilerplate.
//
// A complete desktop app with embedded assets, typed IPC commands, and
// built-in AI-agent verification (`gouri verify` / `--smoke-test`) takes
// roughly 15 lines of Go:
//
//	//go:embed all:dist gouri*.conf.json all:capabilities
//	var assets embed.FS
//
//	func main() {
//		app, err := gouri.New(gouri.Options{Assets: assets})
//		if err != nil {
//			log.Fatal(err)
//		}
//		gouri.HandleValue(app, "greet", func(ctx context.Context, name string) string {
//			return "Hello, " + name
//		})
//		if err := app.Run(); err != nil {
//			log.Fatal(err)
//		}
//	}
//
// Unlike reflection-based struct binders, pkg/gouri uses generic command
// registration ([Handle], [HandleValue], [HandleNoArgs]) and [runtime.NewSlimApp],
// keeping reflect.Type.Method unreachable so the Go linker dead-code eliminates
// unused runtime symbols.
package gouri
