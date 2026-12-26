// Render the pinned K1 sources for the separate WebView exercise, and the activity of tauri.
package main

import (
	"log"
	"os"

	"github.com/choism4/gouri/internal/port/tauri/mobile"
	"github.com/choism4/gouri/internal/port/wry"
)

func main() {
	const out = "android/build/generated/wry"
	if err := os.MkdirAll(out, 0755); err != nil {
		log.Fatal(err)
	}
	if _, err := wry.RenderAndroidKotlin(out, "org.example.probe.a3", "probe", os.LookupEnv); err != nil {
		log.Fatal(err)
	}
	if _, err := mobile.RenderAndroidCodegen(out, "org.example.probe.a3", "probe"); err != nil {
		log.Fatal(err)
	}
}
