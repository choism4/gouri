//go:build linux

package plugin

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"slices"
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
	// wayland tools need a Wayland session; the others an X11 display.
	wayland bool
}

var (
	wlClipboardTool = linuxClipboardTool{
		writeCmd: "wl-copy",
		readCmd:  "wl-paste",
		readArg:  []string{"--no-newline"},
		clearArg: []string{"--clear"},
		// wl-clipboard 2.3.0 and newer; older ones reject the flag and the
		// text is written without the hint.
		secretArg: []string{"--sensitive"},
		wayland:   true,
	}
	xclipTool = linuxClipboardTool{
		writeCmd: "xclip",
		writeArg: []string{"-selection", "clipboard"},
		readCmd:  "xclip",
		readArg:  []string{"-selection", "clipboard", "-o"},
	}
	xselTool = linuxClipboardTool{
		writeCmd: "xsel",
		writeArg: []string{"--clipboard", "--input"},
		readCmd:  "xsel",
		readArg:  []string{"--clipboard", "--output"},
		clearArg: []string{"--clipboard", "--clear"},
	}
)

// linuxClipboardTools returns the tools that can reach the session's
// clipboard, preferred first: wl-clipboard on Wayland, then the X11 tools
// when XWayland offers a DISPLAY; only the X11 tools on an X11 session,
// where wl-copy cannot connect. Without either variable every tool is tried.
func linuxClipboardTools() []linuxClipboardTool {
	wayland := strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
	x11 := strings.TrimSpace(os.Getenv("DISPLAY")) != ""
	var tools []linuxClipboardTool
	if wayland || !x11 {
		tools = append(tools, wlClipboardTool)
	}
	if x11 || !wayland {
		tools = append(tools, xclipTool, xselTool)
	}
	return tools
}

var errNoLinuxClipboardTool = codedErr(ErrCodeUnsupported, "clipboard requires wl-copy, xclip, or xsel installed on linux")

// eachLinuxClipboardTool calls try with each installed tool of the session
// in order until one succeeds, and returns the last error otherwise.
func eachLinuxClipboardTool(cmd func(linuxClipboardTool) string, keep func(linuxClipboardTool) bool, try func(bin string, tool linuxClipboardTool) error) error {
	err := errNoLinuxClipboardTool
	for _, tool := range linuxClipboardTools() {
		if keep != nil && !keep(tool) {
			continue
		}
		bin, lookErr := exec.LookPath(cmd(tool))
		if lookErr != nil {
			continue
		}
		if err = try(bin, tool); err == nil {
			return nil
		}
	}
	return err
}

func writerOf(t linuxClipboardTool) string { return t.writeCmd }

func (b *linuxClipboardBackend) WriteText(ctx context.Context, text string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return eachLinuxClipboardTool(writerOf, nil, func(bin string, tool linuxClipboardTool) error {
		return runLinuxClipboardWrite(ctx, bin, tool, text)
	})
}

// Clear empties the clipboard with the first tool of the session that can
// (wl-copy --clear, xsel --clear). When none can or all fail, a tool that
// can only own the selection (xclip) is left holding empty text.
func (b *linuxClipboardBackend) Clear(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	err := eachLinuxClipboardTool(writerOf, func(t linuxClipboardTool) bool { return t.clearArg != nil }, func(bin string, tool linuxClipboardTool) error {
		tool.writeArg = tool.clearArg
		return runLinuxClipboardWrite(ctx, bin, tool, "")
	})
	if err == nil {
		return nil
	}
	return b.WriteText(ctx, "")
}

// WriteSecret writes text the way arboard's exclude_from_history does:
// offering the x-kde-passwordManagerHint target beside it, which clipboard
// managers honour as a request not to record it. The hint is advisory, so
// like arboard WriteSecret never fails where the text itself can be
// written. It degrades to plain text where no tool can offer a second
// target: on X11 (xclip and xsel offer a single target) and with
// wl-clipboard older than 2.3.0, which has no --sensitive.
func (b *linuxClipboardBackend) WriteSecret(ctx context.Context, text string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return eachLinuxClipboardTool(writerOf, nil, func(bin string, tool linuxClipboardTool) error {
		if tool.secretArg != nil {
			hinted := tool
			hinted.writeArg = append(append([]string{}, tool.writeArg...), tool.secretArg...)
			if runLinuxClipboardWrite(ctx, bin, hinted, text) == nil {
				return nil
			}
		}
		return runLinuxClipboardWrite(ctx, bin, tool, text)
	})
}

func (b *linuxClipboardBackend) ReadText(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var out string
	err := eachLinuxClipboardTool(func(t linuxClipboardTool) string { return t.readCmd }, nil, func(bin string, tool linuxClipboardTool) error {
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
				out = ""
				return nil
			}
			return codedErrf(ErrCodeInternal, "clipboard %s: %v (%s)", tool.readCmd, runErr, strings.TrimSpace(stderr.String()))
		}
		out = stdout.String()
		return nil
	})
	if err == errNoLinuxClipboardTool {
		return "", codedErr(ErrCodeUnsupported, "clipboard requires wl-paste, xclip, or xsel installed on linux")
	}
	return out, err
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
	// The clear flags end only after the server has the change; a writer that
	// forks may still be on its way to it.
	var watch *x11SelectionWatch
	if !tool.wayland && !slices.Equal(tool.writeArg, tool.clearArg) {
		if watch, err = watchX11Clipboard(); err == nil {
			defer watch.close()
		}
	}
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
	if watch != nil {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := watch.wait(ctx, text == ""); err != nil {
			return codedErrf(ErrCodeInternal, "clipboard %s: the X server did not get the text: %v", tool.writeCmd, err)
		}
	}
	return nil
}
