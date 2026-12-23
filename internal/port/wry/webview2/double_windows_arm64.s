// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

#include "textflag.h"

// callDouble(object, bits, method) calls method(object, double). syscall.SyscallN does not
// fill the floating point registers on arm64.
TEXT ·callDouble(SB), NOSPLIT|NOFRAME, $0-0
	FMOVD	R1, F0
	B	(R2)

GLOBL	·callDoubleAddress(SB), RODATA|NOPTR, $8
DATA	·callDoubleAddress(SB)/8, $·callDouble(SB)
