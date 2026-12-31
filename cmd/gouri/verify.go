package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// VerifyCLIReport is the structured summary emitted by `gouri verify --json`.
type VerifyCLIReport struct {
	OK            bool     `json:"ok"`
	Dir           string   `json:"dir"`
	BuildMs       int64    `json:"buildMs"`
	RunMs         int64    `json:"runMs"`
	DOMTitle      string   `json:"domTitle,omitempty"`
	URL           string   `json:"url,omitempty"`
	ImagesChecked int      `json:"imagesChecked"`
	MediaChecked  int      `json:"mediaChecked"`
	JSErrors      []string `json:"jsErrors,omitempty"`
	BrokenImages  []string `json:"brokenImages,omitempty"`
	BrokenMedia   []string `json:"brokenMedia,omitempty"`
	Reason        string   `json:"reason,omitempty"`
}

// RunVerify executes `gouri verify`, building the app with CGO_ENABLED=0 and
// running the built-in offscreen WebView DOM/media/IPC self-verification probe.
func RunVerify(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", ".", "Path to the Gouri application directory")
	timeout := fs.Duration("timeout", 10*time.Second, "Timeout for offscreen WebView verification")
	jsonOut := fs.Bool("json", false, "Emit structured JSON verification report to stdout")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri verify [--dir <path>] [--timeout 10s] [--json]")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"dir":     true,
		"timeout": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(fs.Args()) > 0 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(fs.Args(), " "))
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return fmt.Errorf("resolve project dir: %w", err)
	}

	tmpDir, err := os.MkdirTemp("", "gouri-verify-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	binName := "gouri-verify-app"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(tmpDir, binName)

	buildStart := time.Now()
	buildCmd := exec.Command("go", "build", "-trimpath", "-o", binPath, ".")
	buildCmd.Dir = absDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build failed: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	buildMs := time.Since(buildStart).Milliseconds()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout+5*time.Second)
	defer cancel()

	runStart := time.Now()
	runCmd := exec.CommandContext(ctx, binPath)
	runCmd.Dir = absDir
	runCmd.Env = append(os.Environ(),
		"GOURI_VERIFY=1",
		"GOURI_SMOKE_TEST=1",
		"GOURI_SMOKE_TIMEOUT="+timeout.String(),
	)
	var combined bytes.Buffer
	runCmd.Stdout = &combined
	runCmd.Stderr = &combined
	runErr := runCmd.Run()
	runMs := time.Since(runStart).Milliseconds()

	rep := parseVerifyOutput(combined.Bytes(), absDir, buildMs, runMs, runErr)
	if *jsonOut {
		if err := encodeJSON(stdout, rep); err != nil {
			return err
		}
		if !rep.OK {
			return exitCodeError{code: 1, err: errors.New(rep.Reason)}
		}
		return nil
	}

	if rep.OK {
		fmt.Fprintf(stdout, "PASS: %s verified (build %dms, run %dms, title=%q, images=%d, media=%d)\n",
			rep.Dir, rep.BuildMs, rep.RunMs, rep.DOMTitle, rep.ImagesChecked, rep.MediaChecked)
		return nil
	}
	fmt.Fprintf(stderr, "FAIL: %s (%s)\n", rep.Dir, rep.Reason)
	return exitCodeError{code: 1, err: errors.New(rep.Reason)}
}

func parseVerifyOutput(output []byte, dir string, buildMs, runMs int64, runErr error) VerifyCLIReport {
	rep := VerifyCLIReport{
		Dir:     dir,
		BuildMs: buildMs,
		RunMs:   runMs,
	}

	type eventLine struct {
		Event         string   `json:"event"`
		OK            bool     `json:"ok"`
		URL           string   `json:"url"`
		DOMTitle      string   `json:"domTitle"`
		ImagesChecked int      `json:"imagesChecked"`
		MediaChecked  int      `json:"mediaChecked"`
		JSErrors      []string `json:"jsErrors"`
		BrokenImages  []string `json:"brokenImages"`
		BrokenMedia   []string `json:"brokenMedia"`
		Reason        string   `json:"reason"`
	}

	foundEvent := false
	sc := bufio.NewScanner(bytes.NewReader(output))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev eventLine
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev.Event {
		case "verify.pass", "verify.fail", "smoke.pass":
			foundEvent = true
			rep.OK = (ev.Event == "verify.pass" || ev.Event == "smoke.pass") && runErr == nil
			rep.URL = ev.URL
			rep.DOMTitle = ev.DOMTitle
			rep.ImagesChecked = ev.ImagesChecked
			rep.MediaChecked = ev.MediaChecked
			rep.JSErrors = ev.JSErrors
			rep.BrokenImages = ev.BrokenImages
			rep.BrokenMedia = ev.BrokenMedia
			rep.Reason = ev.Reason
		}
	}

	if !foundEvent {
		rep.OK = false
		if runErr != nil {
			rep.Reason = fmt.Sprintf("app exited with error without verify.pass/smoke.pass: %v", runErr)
		} else {
			rep.Reason = "app exited 0 without emitting verify.pass or smoke.pass"
		}
	} else if !rep.OK && rep.Reason == "" && runErr != nil {
		rep.Reason = runErr.Error()
	}
	return rep
}
