package migrate

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDetectNativeEngineSignalsIgnoresStandardTauriBuild(t *testing.T) {
	cargoToml := `
[package]
name = "sample-app"
version = "0.1.0"
edition = "2021"

[build-dependencies]
tauri-build = { version = "2", features = [] }

[dependencies]
tauri = { version = "2", features = [] }
tauri-plugin-opener = "2"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
tokio = { version = "1", features = ["full"] }
`
	buildRS := `
fn main() {
    tauri_build::build()
}
`
	if got := DetectNativeEngineSignals(cargoToml, buildRS); len(got) != 0 {
		t.Fatalf("DetectNativeEngineSignals on standard tauri-build = %v, want empty (0 signals)", got)
	}
}

func TestDetectNativeEngineSignalsDetectsRealNativeCratesAndBuildScripts(t *testing.T) {
	cargoToml := `
[package]
name = "media-app"
version = "0.1.0"

[build-dependencies]
tauri-build = "2"
cc = "1.0"
bindgen = "0.69"

[dependencies]
tauri = "2"
ffmpeg-next = "7.0"
rusqlite = { version = "0.31", features = ["bundled"] }
wgpu = "0.20"
# commented out: openssl = "0.10"
`
	buildRS := `
fn main() {
    cc::Build::new().file("native/bridge.c").compile("bridge");
    println!("cargo:rustc-link-lib=framework=CoreAudio");
    tauri_build::build();
}
`
	got := DetectNativeEngineSignals(cargoToml, buildRS)
	want := []string{
		"build.rs:cargo:rustc-link-lib=",
		"build.rs:cc::Build",
		"cargo:bindgen",
		"cargo:cc",
		"cargo:ffmpeg-next",
		"cargo:rusqlite",
		"cargo:wgpu",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectNativeEngineSignals = %v, want %v", got, want)
	}
}

func TestDetectNativeEngineSignalsInDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[build-dependencies]\ntauri-build = \"2\"\n\n[dependencies]\ntauri = \"2\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "build.rs"), []byte("fn main() {\n    tauri_build::build()\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	signals, err := DetectNativeEngineSignalsInDir(dir)
	if err != nil {
		t.Fatalf("DetectNativeEngineSignalsInDir failed: %v", err)
	}
	if len(signals) != 0 {
		t.Fatalf("expected 0 signals for standard tauri-build project, got %v", signals)
	}
}

func TestTranslateConfigForwardsUserAgentAndDisableIPC(t *testing.T) {
	dir := t.TempDir()
	confJSON := `{
  "productName": "SecureBrowser",
  "version": "1.2.3",
  "identifier": "com.example.secure",
  "build": { "frontendDist": "../dist" },
  "app": {
    "windows": [
      {
        "label": "main",
        "title": "Main",
        "width": 1000,
        "height": 700
      },
      {
        "label": "external_login",
        "title": "Sign In",
        "width": 500,
        "height": 640,
        "userAgent": "Mozilla/5.0 CustomAuth/1.0",
        "disableIpc": true,
        "url": "https://auth.example.com/login"
      }
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "tauri.conf.json"), []byte(confJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, _, err := TranslateConfigWithJSON(dir)
	if err != nil {
		t.Fatalf("TranslateConfigWithJSON failed: %v", err)
	}
	if len(cfg.App.Windows) != 2 {
		t.Fatalf("len(Windows) = %d, want 2", len(cfg.App.Windows))
	}
	ext := cfg.App.Windows[1]
	if ext.UserAgent != "Mozilla/5.0 CustomAuth/1.0" {
		t.Fatalf("UserAgent = %q, want %q", ext.UserAgent, "Mozilla/5.0 CustomAuth/1.0")
	}
	if !ext.DisableIPC {
		t.Fatalf("DisableIPC = false, want true")
	}
}
