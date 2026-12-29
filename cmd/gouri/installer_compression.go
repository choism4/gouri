package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"

	"github.com/choism4/gouri/pkg/core"
)

// Tauri uses the same codecs and ranges in the two Linux installers.
func linuxCompression(c *core.RpmCompression) (string, int, error) {
	if c == nil {
		return core.RpmCompressionGzip, 6, nil
	}
	var lo, hi, def int
	switch c.Type {
	case core.RpmCompressionNone:
		return core.RpmCompressionNone, 0, nil
	case core.RpmCompressionGzip, core.RpmCompressionXz:
		lo, hi, def = 0, 9, 9
	case core.RpmCompressionBzip2:
		lo, hi, def = 1, 9, 9
	case core.RpmCompressionZstd:
		lo, hi, def = -131072, 22, 19
	default:
		return "", 0, fmt.Errorf("bundle.linux.rpm.compression.type %q is invalid (gzip, zstd, xz, bzip2 or none)", c.Type)
	}
	level := def
	if c.Level != nil {
		// tauri-utils converts the unsigned levels to i32 before clamping.
		level = min(max(int(int32(*c.Level)), lo), hi)
	}
	return c.Type, level, nil
}

func debCompression(c *core.DebCompression) (kind string, level int, ext string, err error) {
	if c != nil {
		if err := c.Validate(); err != nil {
			return "", 0, "", err
		}
	}
	kind, level, err = linuxCompression((*core.RpmCompression)(c))
	if err != nil {
		return "", 0, "", err
	}
	switch kind {
	case core.RpmCompressionGzip:
		ext = ".gz"
	case core.RpmCompressionXz:
		ext = ".xz"
	case core.RpmCompressionBzip2:
		ext = ".bz2"
	case core.RpmCompressionZstd:
		ext = ".zst"
	}
	return kind, level, ext, nil
}

// Stream tar members directly into the compressor. An external compressor
// must be waited for even if building the archive fails part way through.
func writeCompressedArchive(dst io.Writer, format, kind string, level int, write func(io.Writer) error) error {
	switch kind {
	case core.RpmCompressionNone:
		return write(dst)
	case core.RpmCompressionGzip:
		gz, err := gzip.NewWriterLevel(dst, level)
		if err != nil {
			return err
		}
		return errors.Join(write(gz), gz.Close())
	}
	tool := map[string]string{core.RpmCompressionZstd: "zstd", core.RpmCompressionXz: "xz", core.RpmCompressionBzip2: "bzip2"}[kind]
	bin, err := exec.LookPath(tool)
	if err != nil {
		return fmt.Errorf("bundle.linux.%s.compression %q needs the %s command on PATH", format, kind, tool)
	}
	args := []string{"-c", "-" + strconv.Itoa(level)}
	switch kind {
	case core.RpmCompressionZstd:
		args = []string{"-q", "-c", "--no-progress", "-T0"}
		switch {
		case level > 19:
			args = append(args, "--ultra", "-"+strconv.Itoa(level))
		case level == 0 && format == "deb":
			// libzstd treats zero as its default compression level.
			args = append(args, "-3")
		case level < 1:
			args = append(args, "--fast="+strconv.Itoa(max(-level, 1)))
		default:
			args = append(args, "-"+strconv.Itoa(level))
		}
	case core.RpmCompressionXz:
		if format == "rpm" {
			args = append(args, "--check=crc32")
		} else {
			args = append(args, "--check=crc64")
		}
	}
	cmd := exec.Command(bin, args...)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = dst, &stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		return err
	}
	err = errors.Join(write(input), input.Close())
	if waitErr := cmd.Wait(); waitErr != nil {
		return errors.Join(err, fmt.Errorf("%s: %w\n%s", tool, waitErr, stderr.String()))
	}
	return err
}
