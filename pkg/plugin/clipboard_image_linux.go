//go:build linux

package plugin

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
)

const linuxImageMIME = "image/png"

// linuxImageTool lists the targets on offer, reads one and writes one.
// arboard's X11 and Wayland backends exchange images as image/png; xsel
// has no MIME targets and cannot carry an image.
type linuxImageTool struct {
	cmd       string
	listArgs  []string
	readArgs  []string
	writeArgs []string
}

func resolveLinuxImageTools() []linuxImageTool {
	var out []linuxImageTool
	for _, t := range resolveLinuxClipboardTools() {
		switch t.readCmd {
		case "wl-paste":
			out = append(out, linuxImageTool{
				cmd:       "wl-paste",
				listArgs:  []string{"--list-types"},
				readArgs:  []string{"--no-newline", "--type", linuxImageMIME},
				writeArgs: []string{"--type", linuxImageMIME},
			})
		case "xclip":
			out = append(out, linuxImageTool{
				cmd:       "xclip",
				listArgs:  []string{"-selection", "clipboard", "-t", "TARGETS", "-o"},
				readArgs:  []string{"-selection", "clipboard", "-t", linuxImageMIME, "-o"},
				writeArgs: []string{"-selection", "clipboard", "-t", linuxImageMIME, "-i"},
			})
		}
	}
	return out
}

func linuxImageWriter(t linuxImageTool) string {
	if t.cmd == "wl-paste" {
		return "wl-copy"
	}
	return t.cmd
}

func (b *linuxClipboardBackend) ReadImage(ctx context.Context) (*Image, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tool := range resolveLinuxImageTools() {
		bin, err := exec.LookPath(tool.cmd)
		if err != nil {
			continue
		}
		var types, stderr bytes.Buffer
		list := exec.CommandContext(ctx, bin, tool.listArgs...)
		list.Stdout, list.Stderr = &types, &stderr
		// An empty clipboard makes both tools exit non-zero.
		if list.Run() != nil || !linuxOffersType(types.String(), linuxImageMIME) {
			return nil, errClipboardContentNotAvailable()
		}
		var data bytes.Buffer
		stderr.Reset()
		read := exec.CommandContext(ctx, bin, tool.readArgs...)
		read.Stdout, read.Stderr = &data, &stderr
		if err := read.Run(); err != nil {
			return nil, codedErrf(ErrCodeInternal, "clipboard %s: %v (%s)", tool.cmd, err, strings.TrimSpace(stderr.String()))
		}
		img, err := DecodeImage(data.Bytes())
		if err != nil {
			return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
		}
		return img, nil
	}
	return nil, codedErr(ErrCodeUnsupported, "clipboard images require wl-paste or xclip installed on linux")
}

func (b *linuxClipboardBackend) WriteImage(ctx context.Context, img *Image) error {
	if ctx == nil {
		ctx = context.Background()
	}
	png, err := encodeImagePNG(img)
	if err != nil {
		return codedErrf(ErrCodeInvalidArgs, "clipboard image: %v", err)
	}
	for _, tool := range resolveLinuxImageTools() {
		name := linuxImageWriter(tool)
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		return runLinuxClipboardWrite(ctx, bin, linuxClipboardTool{writeCmd: name, writeArg: tool.writeArgs}, string(png))
	}
	return codedErr(ErrCodeUnsupported, "clipboard images require wl-copy or xclip installed on linux")
}

func linuxOffersType(list, mime string) bool {
	for _, line := range strings.Split(list, "\n") {
		if strings.TrimSpace(line) == mime {
			return true
		}
	}
	return false
}
