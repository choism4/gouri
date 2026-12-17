// Command example-go is the smallest Gouri Android core: it binds one
// command and serves the host wire protocol on stdin/stdout.
//
// Build it into the APK with ../build-go.sh (GOOS=android, -buildmode=pie,
// CGO_ENABLED=0). It also runs on desktop, which is how the protocol is
// smoke-tested without a device:
//
//	echo '{"type":"invoke","payload":{"id":"req_1","cmd":"ping","args":{"msg":"hi"}}}' | go run ./mobile/android/example-go
package main

import (
	"context"
	"log"
	"os"

	androidrt "github.com/choism4/gouri/pkg/runtime/android"
)

type backend struct{}

func (backend) Ping(_ context.Context, args struct {
	Msg string `json:"msg"`
}) string {
	return "pong: " + args.Msg
}

func main() {
	// stdout is the wire protocol; all logging goes to stderr, which the
	// Kotlin host drains to Logcat.
	log.SetOutput(os.Stderr)

	host := androidrt.NewHost(androidrt.WithLifecycleHandler(func(event string) {
		log.Printf("lifecycle: %s", event)
	}))
	if err := host.BindStruct(backend{}); err != nil {
		log.Fatalf("bind: %v", err)
	}
	if err := host.Run(); err != nil {
		log.Fatalf("run: %v", err)
	}
}
