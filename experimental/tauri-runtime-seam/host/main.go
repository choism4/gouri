//go:build darwin || windows

// Command host is the Go side of the tauri-runtime seam experiment. It owns the
// application object, the event loop and every window, loads a Rust library that
// contains an ordinary Tauri app, and lets that app drive the Go windows.
//
//	host [-verify] [-stock] <library>
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
)

func init() {
	// AppKit and Win32 both tie windows to one OS thread: keep main() on it.
	runtime.LockOSThread()
}

func main() {
	verify := flag.Bool("verify", false, "drive the sample app and check every claim")
	stock := flag.Bool("stock", false, "negative control: run a library built with the stock runtime")
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *verify, *stock); err != nil {
		fmt.Fprintln(os.Stderr, "host:", err)
		os.Exit(1)
	}
}

func run(path string, verify, stock bool) error {
	lib, err := openLibrary(path)
	if err != nil {
		return fmt.Errorf("load %s: %w", path, err)
	}
	entry, err := lib.symbol("app_main")
	if err != nil {
		return err
	}
	attach, attachErr := lib.symbol("gouri_runtime_attach")
	if stock {
		if attachErr == nil {
			return fmt.Errorf("%s contains the Go-hosted runtime; -stock needs a stock build", path)
		}
		go checkStock()
		callC(entry)
		return nil
	}
	if attachErr != nil {
		return attachErr
	}

	h := &host{schemes: map[string]bool{}, tasks: map[uintptr]schemeTask{}, mainTID: currentThreadID()}
	if h.app, err = newApp(h); err != nil {
		return err
	}
	if err := h.attach(attach); err != nil {
		return err
	}
	if verify {
		h.reports = make(chan report, 64)
		go newVerifier(h).run()
	}
	// The app's own run(): it builds Tauri, enters h.runLoop through the ABI and
	// ends the process itself, exactly as a standalone Tauri binary does.
	callC(entry)
	return fmt.Errorf("app_main returned; Tauri's run() should end the process")
}

// isForeign reports whether a native class name belongs to a second runtime.
func isForeign(class string) bool {
	class = strings.ToLower(class)
	for _, s := range []string{"tao", "tauri", "wry", "winit"} {
		if strings.Contains(class, s) {
			return true
		}
	}
	return false
}
