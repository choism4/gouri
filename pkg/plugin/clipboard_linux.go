//go:build linux

package plugin

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
)

type linuxClipboardBackend struct{}

func newDefaultClipboardBackend() ClipboardBackend {
	return &linuxClipboardBackend{}
}

type linuxClipboardTool struct {
	writeCmd string
	writeArg []string
	readCmd  string
	readArg  []string
}

func resolveLinuxClipboardTools() []linuxClipboardTool {
	wayland := []linuxClipboardTool{
		{
			writeCmd: "wl-copy",
			readCmd:  "wl-paste",
			readArg:  []string{"--no-newline"},
		},
	}
	x11 := []linuxClipboardTool{
		{
			writeCmd: "xclip",
			writeArg: []string{"-selection", "clipboard"},
			readCmd:  "xclip",
			readArg:  []string{"-selection", "clipboard", "-o"},
		},
		{
			writeCmd: "xsel",
			writeArg: []string{"--clipboard", "--input"},
			readCmd:  "xsel",
			readArg:  []string{"--clipboard", "--output"},
		},
	}
	if strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" {
		return append(wayland, x11...)
	}
	return append(x11, wayland...)
}

func (b *linuxClipboardBackend) WriteText(ctx context.Context, text string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tool := range resolveLinuxClipboardTools() {
		bin, err := exec.LookPath(tool.writeCmd)
		if err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, bin, tool.writeArg...)
		cmd.Stdin = strings.NewReader(text)
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			return codedErrf(ErrCodeInternal, "clipboard %s: %v (%s)", tool.writeCmd, runErr, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return codedErr(ErrCodeUnsupported, "clipboard requires wl-copy, xclip, or xsel installed on linux")
}

func (b *linuxClipboardBackend) ReadText(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tool := range resolveLinuxClipboardTools() {
		bin, err := exec.LookPath(tool.readCmd)
		if err != nil {
			continue
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, bin, tool.readArg...)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if runErr := cmd.Run(); runErr != nil {
			errMsg := strings.ToLower(strings.TrimSpace(stderr.String()))
			// wl-paste / xclip exit non-zero when clipboard is empty or has no string target.
			if strings.Contains(errMsg, "nothing is copied") ||
				strings.Contains(errMsg, "clipboard is empty") ||
				strings.Contains(errMsg, "target string not available") {
				return "", nil
			}
			return "", codedErrf(ErrCodeInternal, "clipboard %s: %v (%s)", tool.readCmd, runErr, strings.TrimSpace(stderr.String()))
		}
		return stdout.String(), nil
	}
	return "", codedErr(ErrCodeUnsupported, "clipboard requires wl-paste, xclip, or xsel installed on linux")
}
