// SPDX-License-Identifier: MIT
package softbuffer

import "unsafe"

func pixelSlice(p *uint32, n int) []uint32 { return unsafe.Slice(p, n) }
