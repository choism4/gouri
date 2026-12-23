// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/error.rs.
//
// Note: upstream tauri::Error derives Debug and thiserror::Error (not serde::Serialize).
// When returned from commands via InvokeError, it serializes as its Display string
// (Error() here). MarshalJSON emits that Display string for callers that serialize it.

package tauri

import (
	"encoding/json"
	"fmt"
	"strconv"
	"unicode"
)

// SetupError mirrors tauri::SetupError.
type SetupError struct {
	Err error
}

func (e SetupError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e SetupError) Unwrap() error { return e.Err }

// ErrorKind identifies the tauri::Error variant.
type ErrorKind int

const (
	ErrKindRuntime ErrorKind = iota + 1
	ErrKindWindowLabelAlreadyExists
	ErrKindWebviewLabelAlreadyExists
	ErrKindCannotReparentWebviewWindow
	ErrKindAssetNotFound
	ErrKindJson
	ErrKindIo
	ErrKindInvalidIcon
	ErrKindInvalidArgs
	ErrKindSetup
	ErrKindPluginInitialization
	ErrKindInvalidUrl
	ErrKindJoinError
	ErrKindIsolationPattern
	ErrKindInvalidWebviewUrl
	ErrKindGlobPattern
	ErrKindImage
	ErrKindInvalidWindowHandle
	ErrKindJni
	ErrKindFailedToReceiveMessage
	ErrKindMenu
	ErrKindBadMenuIcon
	ErrKindTray
	ErrKindBadTrayIcon
	ErrKindNoParent
	ErrKindNoExtension
	ErrKindNoBasename
	ErrKindNonUtf8Path
	ErrKindCurrentDir
	ErrKindUnknownPath
	ErrKindInvalidAppDirectoriesOverride
	ErrKindPluginInvoke
	ErrKindWindowNotFound
	ErrKindBadResourceId
	ErrKindAnyhow
	ErrKindWebviewNotFound
	ErrKindUnstableFeatureNotSupported
	ErrKindCannotDeserializeScope
	ErrKindRawHandleError
	ErrKindCsprng
	ErrKindInvokeKey
	ErrKindIllegalEventName
	ErrKindTokioOneshotRecv
	ErrKindUnexpectedMenuKind
	ErrKindImageFromResource
)

// Error mirrors tauri::Error with exact upstream Display messages.
type Error struct {
	Kind       ErrorKind
	Arg0       string
	Arg1       string
	ResourceID uint32
	Cause      error
}

func (e *Error) Unwrap() error { return e.Cause }

func (e *Error) Error() string {
	cause := ""
	if e.Cause != nil {
		cause = e.Cause.Error()
	}
	switch e.Kind {
	case ErrKindRuntime:
		return "runtime error: " + cause
	case ErrKindWindowLabelAlreadyExists:
		return fmt.Sprintf("a window with label `%s` already exists", e.Arg0)
	case ErrKindWebviewLabelAlreadyExists:
		return fmt.Sprintf("a webview with label `%s` already exists", e.Arg0)
	case ErrKindCannotReparentWebviewWindow:
		return "cannot reparent when using a WebviewWindow"
	case ErrKindAssetNotFound:
		return "asset not found: " + e.Arg0
	case ErrKindJson:
		return "JSON error: " + cause
	case ErrKindIo:
		return cause
	case ErrKindInvalidIcon:
		return "invalid icon: " + cause
	case ErrKindInvalidArgs:
		return fmt.Sprintf("invalid args `%s` for command `%s`: %s", e.Arg1, e.Arg0, cause)
	case ErrKindSetup:
		return "error encountered during setup hook: " + cause
	case ErrKindPluginInitialization:
		return fmt.Sprintf("failed to initialize plugin `%s`: %s", e.Arg0, e.Arg1)
	case ErrKindInvalidUrl:
		return "invalid url: " + cause
	case ErrKindJoinError:
		return cause
	case ErrKindIsolationPattern:
		return "isolation pattern error: " + cause
	case ErrKindInvalidWebviewUrl:
		return "invalid window url: " + e.Arg0
	case ErrKindGlobPattern:
		return "invalid glob pattern: " + cause
	case ErrKindImage:
		return "failed to process image: " + cause
	case ErrKindInvalidWindowHandle:
		return "Unexpected `raw_window_handle` for the current platform"
	case ErrKindJni:
		return "jni error: " + cause
	case ErrKindFailedToReceiveMessage:
		return "failed to receive message"
	case ErrKindMenu:
		return "menu error: " + cause
	case ErrKindBadMenuIcon:
		return cause
	case ErrKindTray:
		return "tray icon error: " + cause
	case ErrKindBadTrayIcon:
		return cause
	case ErrKindNoParent:
		return "path does not have a parent"
	case ErrKindNoExtension:
		return "path does not have an extension"
	case ErrKindNoBasename:
		return "path does not have a basename"
	case ErrKindNonUtf8Path:
		return "path is not valid UTF-8: " + e.Arg0
	case ErrKindCurrentDir:
		return "failed to read current dir: " + cause
	case ErrKindUnknownPath:
		return "unknown path"
	case ErrKindInvalidAppDirectoriesOverride:
		return fmt.Sprintf("invalid `app > appDirectoriesOverride` path `%s`: %s", e.Arg0, e.Arg1)
	case ErrKindPluginInvoke:
		return cause
	case ErrKindWindowNotFound:
		return "window not found"
	case ErrKindBadResourceId:
		return fmt.Sprintf("The resource id %d is invalid.", e.ResourceID)
	case ErrKindAnyhow:
		return cause
	case ErrKindWebviewNotFound:
		return "webview not found"
	case ErrKindUnstableFeatureNotSupported:
		return "this feature requires the `unstable` flag on Cargo.toml"
	case ErrKindCannotDeserializeScope:
		return "error deserializing scope: " + cause
	case ErrKindRawHandleError:
		return cause
	case ErrKindCsprng:
		return "unable to generate random bytes from the operating system: " + cause
	case ErrKindInvokeKey:
		return "bad __TAURI_INVOKE_KEY__ value received in ipc message"
	case ErrKindIllegalEventName:
		return "only alphanumeric, '-', '/', ':', '_' permitted for event names: " + rustDebugString(e.Arg0)
	case ErrKindTokioOneshotRecv:
		return cause
	case ErrKindUnexpectedMenuKind:
		return "Unexpected menu kind"
	case ErrKindImageFromResource:
		return "Can not load Image from icon resources: " + cause
	default:
		return "unknown tauri error"
	}
}

// MarshalJSON serializes the error as its Display string (matching InvokeError's serialization).
func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.Error())
}

// NewIllegalEventNameError constructs Error::IllegalEventName.
func NewIllegalEventNameError(name string) *Error {
	return &Error{Kind: ErrKindIllegalEventName, Arg0: name}
}

// rustDebugString formats s matching Rust's `Debug` impl for `str` (`{s:?}`).
func rustDebugString(s string) string {
	var b []byte
	b = append(b, '"')
	first := true
	for i := 0; i < len(s); {
		r := rune(s[i])
		if r < 0x80 {
			switch r {
			case 0:
				b = append(b, '\\', '0')
			case '\t':
				b = append(b, '\\', 't')
			case '\r':
				b = append(b, '\\', 'r')
			case '\n':
				b = append(b, '\\', 'n')
			case '\\':
				b = append(b, '\\', '\\')
			case '"':
				b = append(b, '\\', '"')
			case '\'':
				b = append(b, '\'')
			default:
				if r < 0x20 || r == 0x7f {
					b = append(b, '\\', 'u', '{')
					b = strconv.AppendUint(b, uint64(r), 16)
					b = append(b, '}')
				} else {
					b = append(b, byte(r))
				}
			}
			first = false
			i++
			continue
		}
		rr, sz := decodeRuneStrict(s[i:])
		if sz == 1 && rr == 0xFFFD {
			b = append(b, '\\', 'u', '{', 'f', 'f', 'f', 'd', '}')
			first = false
			i++
			continue
		}
		// Rust escapes non-printable chars (control, separators, format, combining mark at start).
		escape := unicode.IsControl(rr) || unicode.Is(unicode.Zs, rr) ||
			unicode.Is(unicode.Zl, rr) || unicode.Is(unicode.Zp, rr) ||
			unicode.Is(unicode.Cf, rr) || (first && unicode.Is(unicode.Mn, rr))
		if escape {
			b = append(b, '\\', 'u', '{')
			b = strconv.AppendUint(b, uint64(rr), 16)
			b = append(b, '}')
		} else {
			b = append(b, s[i:i+sz]...)
		}
		first = false
		i += sz
	}
	b = append(b, '"')
	return string(b)
}

func decodeRuneStrict(s string) (rune, int) {
	if len(s) == 0 {
		return 0, 0
	}
	for _, r := range s {
		sz := 1
		if r >= 0x80 {
			if r <= 0x7ff {
				sz = 2
			} else if r <= 0xffff {
				sz = 3
			} else {
				sz = 4
			}
		}
		return r, sz
	}
	return 0, 0
}
