// Command dragsource is a tiny native window that starts a genuine OS file
// drag when the mouse is pressed on it. The Gate 4 driver presses the mouse on
// it (with real OS input), drags onto the Gouri window under test and releases,
// exercising the runtime's native file-drop path end to end.
//
// It prints one JSON line {"x":..,"y":..} with the press point in OS input
// coordinates once its window is on screen, and {"ended":true,...} when the
// drag session finishes.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var outMu sync.Mutex

func emit(v any) {
	b, _ := json.Marshal(v)
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Fprintln(os.Stdout, string(b))
}

func main() {
	file := flag.String("file", "", "absolute path of the file to drag (required)")
	flag.Parse()
	if *file == "" {
		fmt.Fprintln(os.Stderr, "dragsource: -file is required")
		os.Exit(2)
	}
	abs, err := filepath.Abs(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dragsource:", err)
		os.Exit(2)
	}
	if _, err := os.Stat(abs); err != nil {
		fmt.Fprintln(os.Stderr, "dragsource:", err)
		os.Exit(2)
	}
	if err := run(abs); err != nil {
		fmt.Fprintln(os.Stderr, "dragsource:", err)
		os.Exit(1)
	}
}
