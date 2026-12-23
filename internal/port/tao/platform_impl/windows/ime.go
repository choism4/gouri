// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/ime.rs.
//
// Ownership: ImeContext is a scoped guard around one HIMC obtained from
// ImmGetContext(hwnd). Call Close() via defer on the owning thread; plain
// copies share the heap-allocated released flag so ImmReleaseContext runs
// exactly once (per port/ARCHITECTURE.md).

package windows

import (
	"encoding/binary"
	"sync/atomic"
	"unicode/utf16"
)

// ImeContext wraps an HIMC obtained via ImmGetContext(hwnd).
type ImeContext struct {
	hwnd     HWND
	himc     HIMC
	released *atomic.Bool
}

// CurrentImeContext acquires the window's IME context (ImeContext::current).
func CurrentImeContext(hwnd HWND) ImeContext {
	himc := kbdSys.ImmGetContext(hwnd)
	return ImeContext{
		hwnd:     hwnd,
		himc:     himc,
		released: &atomic.Bool{},
	}
}

// Close releases the IME context (Drop for ImeContext). Safe to call multiple
// times and on plain copies; calls ImmReleaseContext at most once.
func (c *ImeContext) Close() {
	if c == nil || c.released == nil || c.released.Swap(true) {
		return
	}
	kbdSys.ImmReleaseContext(c.hwnd, c.himc)
}

// GetComposedText returns the committed IME composition string
// (GCS_RESULTSTR), or ("", false) when unavailable or invalid UTF-16.
func (c *ImeContext) GetComposedText() (string, bool) {
	return c.getCompositionString(GCS_RESULTSTR)
}

func (c *ImeContext) getCompositionString(gcsMode uint32) (string, bool) {
	if c == nil || c.released == nil || c.released.Load() {
		return "", false
	}
	data, ok := c.getCompositionData(gcsMode)
	if !ok {
		return "", false
	}
	if len(data)%2 != 0 {
		return "", false
	}
	shorts := make([]uint16, len(data)/2)
	for i := range shorts {
		shorts[i] = binary.LittleEndian.Uint16(data[2*i : 2*i+2])
	}
	// Match Rust OsString::from_wide(...).into_string().ok(): reject lone surrogates.
	for i := 0; i < len(shorts); i++ {
		u := shorts[i]
		if u >= 0xD800 && u <= 0xDBFF {
			if i+1 >= len(shorts) || shorts[i+1] < 0xDC00 || shorts[i+1] > 0xDFFF {
				return "", false
			}
			i++
		} else if u >= 0xDC00 && u <= 0xDFFF {
			return "", false
		}
	}
	return string(utf16.Decode(shorts)), true
}

func (c *ImeContext) getCompositionData(gcsMode uint32) ([]byte, bool) {
	size := kbdSys.ImmGetCompositionString(c.himc, gcsMode, nil)
	if size == 0 {
		return []byte{}, true
	}
	if size < 0 {
		return nil, false
	}
	buf := make([]byte, int(size))
	got := kbdSys.ImmGetCompositionString(c.himc, gcsMode, buf)
	if got < 0 {
		return nil, false
	}
	if int(got) > len(buf) {
		got = int32(len(buf))
	}
	return buf[:int(got)], true
}
