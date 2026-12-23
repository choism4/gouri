// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/io.rs.

package tauriutils

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"syscall"
)

// ReadLine reads all bytes until '\n' or '\r' is reached, appending them to buf,
// matching tauri_utils::io::read_line. It fills the buffer first so '\n' is
// searched across the entire available chunk before '\r'.
// Returns the total bytes appended.
func ReadLine(r *bufio.Reader, buf *[]byte) (int, error) {
	read := 0
	for {
		if r.Buffered() == 0 {
			// Fill the buffer without consuming the first byte so '\n' is checked
			// across the whole available chunk before '\r' (matching io.rs:22-37).
			if _, perr := r.Peek(1); perr != nil {
				if errors.Is(perr, syscall.EINTR) {
					continue
				}
				if errors.Is(perr, io.EOF) {
					return read, nil
				}
				return read, perr
			}
		}
		available, err := r.Peek(r.Buffered())
		if len(available) == 0 {
			if err != nil && !errors.Is(err, io.EOF) {
				if errors.Is(err, syscall.EINTR) {
					continue
				}
				return read, err
			}
			return read, nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return read, err
		}
		if i := bytes.IndexByte(available, '\n'); i >= 0 {
			end := i + 1
			*buf = append(*buf, available[:end]...)
			_, _ = r.Discard(end)
			read += end
			return read, nil
		}
		if i := bytes.IndexByte(available, '\r'); i >= 0 {
			end := i + 1
			*buf = append(*buf, available[:end]...)
			_, _ = r.Discard(end)
			read += end
			return read, nil
		}
		*buf = append(*buf, available...)
		_, _ = r.Discard(len(available))
		read += len(available)
	}
}
