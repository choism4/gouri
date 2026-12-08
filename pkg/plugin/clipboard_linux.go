//go:build linux

package plugin

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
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
	// clearArg empties the clipboard; nil means the tool cannot, and clear
	// writes empty text instead.
	clearArg []string
	// secretArg writes text with the x-kde-passwordManagerHint target that
	// arboard adds for exclude_from_history; nil means the tool offers a
	// single target only.
	secretArg []string
}

func resolveLinuxClipboardTools() []linuxClipboardTool {
	wayland := []linuxClipboardTool{
		{
			writeCmd:  "wl-copy",
			readCmd:   "wl-paste",
			readArg:   []string{"--no-newline"},
			clearArg:  []string{"--clear"},
			secretArg: []string{"--sensitive"},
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
			clearArg: []string{"--clipboard", "--clear"},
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
		return runLinuxClipboardWrite(ctx, bin, tool, text)
	}
	return codedErr(ErrCodeUnsupported, "clipboard requires wl-copy, xclip, or xsel installed on linux")
}

// Clear empties the clipboard with the first tool that can (wl-copy
// --clear, xsel --clear); xclip can only own the selection, so it is left
// holding empty text.
func (b *linuxClipboardBackend) Clear(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var fallback *linuxClipboardTool
	var fallbackBin string
	for _, tool := range resolveLinuxClipboardTools() {
		bin, err := exec.LookPath(tool.writeCmd)
		if err != nil {
			continue
		}
		if tool.clearArg != nil {
			t := tool
			t.writeArg = tool.clearArg
			return runLinuxClipboardWrite(ctx, bin, t, "")
		}
		if fallback == nil {
			t := tool
			fallback, fallbackBin = &t, bin
		}
	}
	if fallback != nil {
		return runLinuxClipboardWrite(ctx, fallbackBin, *fallback, "")
	}
	return codedErr(ErrCodeUnsupported, "clipboard requires wl-copy, xclip, or xsel installed on linux")
}

// WriteSecret writes text marked for clipboard managers to skip. wl-copy
// --sensitive offers the x-kde-passwordManagerHint target like arboard. The
// X11 tools offer one target only, so there the text is written without
// the hint, and a wl-copy without --sensitive retries without it.
func (b *linuxClipboardBackend) WriteSecret(ctx context.Context, text string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tool := range resolveLinuxClipboardTools() {
		bin, err := exec.LookPath(tool.writeCmd)
		if err != nil {
			continue
		}
		if tool.secretArg != nil {
			t := tool
			t.writeArg = append(append([]string{}, tool.writeArg...), tool.secretArg...)
			if err := runLinuxClipboardWrite(ctx, bin, t, text); err == nil {
				return nil
			}
		}
		return runLinuxClipboardWrite(ctx, bin, tool, text)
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

// runLinuxClipboardWrite runs a clipboard writer. xclip and wl-copy fork a
// child that keeps owning the selection (and inherits stdout/stderr) after the
// parent exits, so output must not go through pipes: Wait would block until
// another client takes the clipboard over. Stderr goes to a regular file
// instead, which the child may keep open without blocking anything.
func runLinuxClipboardWrite(ctx context.Context, bin string, tool linuxClipboardTool, text string) error {
	errFile, err := os.CreateTemp("", "clipboard-stderr-*")
	if err != nil {
		return codedErrf(ErrCodeInternal, "clipboard %s: create stderr file: %v", tool.writeCmd, err)
	}
	defer func() {
		_ = errFile.Close()
		_ = os.Remove(errFile.Name())
	}()
	cmd := exec.CommandContext(ctx, bin, tool.writeArg...)
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout = nil
	cmd.Stderr = errFile
	// Stdin is copied by a goroutine; bound the wait for it if the context ends.
	cmd.WaitDelay = 2 * time.Second
	if runErr := cmd.Run(); runErr != nil {
		msg, _ := os.ReadFile(errFile.Name())
		return codedErrf(ErrCodeInternal, "clipboard %s: %v (%s)", tool.writeCmd, runErr, strings.TrimSpace(string(msg)))
	}
	return nil
}
