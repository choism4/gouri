//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

// The pages of an application with app.withGlobalTauri get the api-iife.js of each plugin, unchanged from the published
// crates in port/upstream.json.
func TestGlobalAPIsAreThoseOfTauri(t *testing.T) {
	want := map[string]string{
		"autostart":         "fe83bd7cf32bc76a196361605dd1b7a78a505105f0091dcd0d5c572bedef3784",
		"biometric":         "befcb41c759ebf77dbd155fc7d613514e37489ee7646cdf8779aed48310335a3",
		"cli":               "46fc089eafb5d603db8b65421ee048632c0890aa7ee451499ea6ef110e06e2b4",
		"clipboard-manager": "3d710c3270db8d578f84005d9e84a9c64135877dcfece5bc25c34fcd0196a58c",
		"deep-link":         "6015c6b9bd3eb6fa873ce0037a001034e8540258092084f94b9145f149f6b426",
		"dialog":            "de776dfd4433e353fc78aa3d7ce67a4f0d9b205245e0e8d507105850636ec85f",
		"fs":                "7a4e555809b16225748cade61162a2b8cc192c7c9425c27a05d978c168486fda",
		"geolocation":       "7f4990eb32196832b8081fb0394cdcbc465794b11aa8dfebc1a0280ed626122c",
		"global-shortcut":   "1637898f029ef22e26f0840b59a0825066c4151a3d1c91a799c59f823edab26f",
		"haptics":           "408c4e74158aa7d7d7f43b6a0fb0be4333d100810d657c8d155b7d7f413bac34",
		"http":              "ba9c14215df63e4f947e9aa42ca1aae16c9d9da8320c94e0fa7c99cac7af40f1",
		"log":               "bfa711a2844c0358ab04e47a81022e891b11c77713a0a2b5ba5ee4d3fd08d90f",
		"notification":      "e49db3a890dd327934fb91c4c38d7d2c23f8ab6f489d9e32ee10311136de7652",
		"opener":            "51ec09887edf6813c83d51df1c04aeb684fd4bed0043893c9afb35fb26a55997",
		"os":                "1c9f85f961f637036689c6f467ba442a6ae8ed88f733dbf9d4ee25fcd76947ec",
		"positioner":        "adf6a62bc2403ccdfef2f2572edea80446e46217f558df1c8139f0a88e2160bb",
		"process":           "47aaf317d82db5501ac310d2a375eca62d840a8fab676a38d3c14dc0b6e9009c",
		"shell":             "de15f49cb5114656a0817a70504b08866c7b3f3de99a6b98f831d4e18d047c35",
		"sql":               "a0c2f323f10442ac5656c22f254e532be627a99122a9740460bfb82444cea7b5",
		"store":             "a7077257933c79e828aac84316f8dda26c2bf4cf50653d3d65e306fb5c23e44b",
		"updater":           "2b06134e561371bb2568c6024a90c2cd98362a2f9486d5de682f775abb999f53",
		"upload":            "4784be69ff41afdd5c25d7dbdeca72249f32a053e7a2b41eca7307831dd3d1eb",
		"websocket":         "579b25c4dbb336a1ec4e68b47e789316b84a55090be178ded5ca7f7be6cc9b65",
		"window-state":      "53e57416c05b32aa9124ce995134037bba629f5e09e200ffdc1b47f6dc11f576",
		"localhost":         "", // These have no page side.
		"persisted-scope":   "",
		"single-instance":   "",
	}
	all := []Plugin{Autostart(), Biometric(), CLI(), ClipboardManager(), DeepLink(), Dialog(), FS(), Geolocation(), GlobalShortcut(), Haptics(), HTTP(), Localhost(0), Log(), Notification(), Opener(), OS(), PersistedScope(), Positioner(), Process(), Shell(), SingleInstance(nil), SQL(), Store(), Updater(), Upload(), WebSocket(), WindowState()}
	if len(all) != len(want) {
		t.Errorf("%d plugins, %d checksums", len(all), len(want))
	}
	for _, p := range all {
		port, ok := p.Port.(*tauri.Plugin)
		if !ok || port.Name != p.Name {
			t.Errorf("%s: %T", p.Name, p.Port)
			continue
		}
		got := ""
		if port.GlobalAPI != "" {
			got = fmt.Sprintf("%x", sha256.Sum256([]byte(port.GlobalAPI)))
		}
		if sum, ok := want[p.Name]; !ok || got != sum {
			t.Errorf("%s: %q, want %q", p.Name, got, sum)
		}
	}
}
