//go:build linux && !android

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The table of keycode_to_x11_keysym in global-hotkey 0.8.0, src/platform_impl/x11/mod.rs, with the numbers of xkeysym 0.2.1.

package globalhotkey

import kt "github.com/choism4/gouri/internal/port/keyboardtypes"

var keysyms = map[kt.Code]uint32{
	kt.CodeKeyA:               0x41,       // A
	kt.CodeKeyB:               0x42,       // B
	kt.CodeKeyC:               0x43,       // C
	kt.CodeKeyD:               0x44,       // D
	kt.CodeKeyE:               0x45,       // E
	kt.CodeKeyF:               0x46,       // F
	kt.CodeKeyG:               0x47,       // G
	kt.CodeKeyH:               0x48,       // H
	kt.CodeKeyI:               0x49,       // I
	kt.CodeKeyJ:               0x4a,       // J
	kt.CodeKeyK:               0x4b,       // K
	kt.CodeKeyL:               0x4c,       // L
	kt.CodeKeyM:               0x4d,       // M
	kt.CodeKeyN:               0x4e,       // N
	kt.CodeKeyO:               0x4f,       // O
	kt.CodeKeyP:               0x50,       // P
	kt.CodeKeyQ:               0x51,       // Q
	kt.CodeKeyR:               0x52,       // R
	kt.CodeKeyS:               0x53,       // S
	kt.CodeKeyT:               0x54,       // T
	kt.CodeKeyU:               0x55,       // U
	kt.CodeKeyV:               0x56,       // V
	kt.CodeKeyW:               0x57,       // W
	kt.CodeKeyX:               0x58,       // X
	kt.CodeKeyY:               0x59,       // Y
	kt.CodeKeyZ:               0x5a,       // Z
	kt.CodeBackslash:          0x5c,       // backslash
	kt.CodeBracketLeft:        0x5b,       // bracketleft
	kt.CodeBracketRight:       0x5d,       // bracketright
	kt.CodeBackquote:          0x60,       // quoteleft
	kt.CodeComma:              0x2c,       // comma
	kt.CodeDigit0:             0x30,       // _0
	kt.CodeDigit1:             0x31,       // _1
	kt.CodeDigit2:             0x32,       // _2
	kt.CodeDigit3:             0x33,       // _3
	kt.CodeDigit4:             0x34,       // _4
	kt.CodeDigit5:             0x35,       // _5
	kt.CodeDigit6:             0x36,       // _6
	kt.CodeDigit7:             0x37,       // _7
	kt.CodeDigit8:             0x38,       // _8
	kt.CodeDigit9:             0x39,       // _9
	kt.CodeEqual:              0x3d,       // equal
	kt.CodeMinus:              0x2d,       // minus
	kt.CodePeriod:             0x2e,       // period
	kt.CodeQuote:              0xad0,      // leftsinglequotemark
	kt.CodeSemicolon:          0x3b,       // semicolon
	kt.CodeSlash:              0x2f,       // slash
	kt.CodeBackspace:          0xff08,     // BackSpace
	kt.CodeCapsLock:           0xffe5,     // Caps_Lock
	kt.CodeEnter:              0xff0d,     // Return
	kt.CodeSpace:              0x20,       // space
	kt.CodeTab:                0xff09,     // Tab
	kt.CodeDelete:             0xffff,     // Delete
	kt.CodeEnd:                0xff57,     // End
	kt.CodeHome:               0xff50,     // Home
	kt.CodeInsert:             0xff63,     // Insert
	kt.CodePageDown:           0xff56,     // Page_Down
	kt.CodePageUp:             0xff55,     // Page_Up
	kt.CodeArrowDown:          0xff54,     // Down
	kt.CodeArrowLeft:          0xff51,     // Left
	kt.CodeArrowRight:         0xff53,     // Right
	kt.CodeArrowUp:            0xff52,     // Up
	kt.CodeNumpad0:            0xffb0,     // KP_0
	kt.CodeNumpad1:            0xffb1,     // KP_1
	kt.CodeNumpad2:            0xffb2,     // KP_2
	kt.CodeNumpad3:            0xffb3,     // KP_3
	kt.CodeNumpad4:            0xffb4,     // KP_4
	kt.CodeNumpad5:            0xffb5,     // KP_5
	kt.CodeNumpad6:            0xffb6,     // KP_6
	kt.CodeNumpad7:            0xffb7,     // KP_7
	kt.CodeNumpad8:            0xffb8,     // KP_8
	kt.CodeNumpad9:            0xffb9,     // KP_9
	kt.CodeNumpadAdd:          0xffab,     // KP_Add
	kt.CodeNumpadDecimal:      0xffae,     // KP_Decimal
	kt.CodeNumpadDivide:       0xffaf,     // KP_Divide
	kt.CodeNumpadMultiply:     0xffaa,     // KP_Multiply
	kt.CodeNumpadSubtract:     0xffad,     // KP_Subtract
	kt.CodeEscape:             0xff1b,     // Escape
	kt.CodePrintScreen:        0xff61,     // Print
	kt.CodeScrollLock:         0xff14,     // Scroll_Lock
	kt.CodeNumLock:            0xffbe,     // F1
	kt.CodeF1:                 0xffbe,     // F1
	kt.CodeF2:                 0xffbf,     // F2
	kt.CodeF3:                 0xffc0,     // F3
	kt.CodeF4:                 0xffc1,     // F4
	kt.CodeF5:                 0xffc2,     // F5
	kt.CodeF6:                 0xffc3,     // F6
	kt.CodeF7:                 0xffc4,     // F7
	kt.CodeF8:                 0xffc5,     // F8
	kt.CodeF9:                 0xffc6,     // F9
	kt.CodeF10:                0xffc7,     // F10
	kt.CodeF11:                0xffc8,     // F11
	kt.CodeF12:                0xffc9,     // F12
	kt.CodeF13:                0xffca,     // F13
	kt.CodeF14:                0xffcb,     // F14
	kt.CodeF15:                0xffcc,     // F15
	kt.CodeF16:                0xffcd,     // F16
	kt.CodeF17:                0xffce,     // F17
	kt.CodeF18:                0xffcf,     // F18
	kt.CodeF19:                0xffd0,     // F19
	kt.CodeF20:                0xffd1,     // F20
	kt.CodeF21:                0xffd2,     // F21
	kt.CodeF22:                0xffd3,     // F22
	kt.CodeF23:                0xffd4,     // F23
	kt.CodeF24:                0xffd5,     // F24
	kt.CodeAudioVolumeDown:    0x1008ff11, // XF86_AudioLowerVolume
	kt.CodeAudioVolumeMute:    0x1008ff12, // XF86_AudioMute
	kt.CodeAudioVolumeUp:      0x1008ff13, // XF86_AudioRaiseVolume
	kt.CodeMediaPlay:          0x1008ff14, // XF86_AudioPlay
	kt.CodeMediaPause:         0x1008ff31, // XF86_AudioPause
	kt.CodeMediaStop:          0x1008ff15, // XF86_AudioStop
	kt.CodeMediaTrackNext:     0x1008ff17, // XF86_AudioNext
	kt.CodeMediaTrackPrevious: 0x1008ff16, // XF86_AudioPrev
	kt.CodePause:              0xff13,     // Pause
}
