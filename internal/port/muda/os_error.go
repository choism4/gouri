// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in muda. BadIcon::OsError prints a std::io::Error with {:?}. OsError prints the same text. The
// names of the kinds are copied from the Rust 1.98.1 standard library (Copyright The Rust Project
// Developers, MIT OR Apache-2.0), library/std/src/sys/io/error/windows.rs, decode_error_kind. Only
// Windows makes such an error (src/platform_impl/windows/icon.rs), so there is no table for others.

package muda

import "fmt"

// OsError is what std::io::Error::last_os_error returns: the code and the message of the system.
type OsError struct {
	// Code is the value of GetLastError.
	Code int32
	// Message is the text of FormatMessageW in the language of the user, without the line break at the
	// end. It is not syscall.Errno.Error, which asks for English first.
	Message string
	// Kind is the name of the io::ErrorKind.
	Kind string
}

// NewWindowsOsError returns the error for a Windows error code and its message.
func NewWindowsOsError(code int32, message string) OsError {
	kind, ok := windowsErrorKinds[code]
	if !ok {
		kind = "Uncategorized"
	}
	return OsError{Code: code, Message: message, Kind: kind}
}

// Error is the Display text of the io::Error.
func (e OsError) Error() string {
	return fmt.Sprintf("%s (os error %d)", e.Message, e.Code)
}

// debug is the {:?} text of the io::Error.
func (e OsError) debug() string {
	return fmt.Sprintf("Os { code: %d, kind: %s, message: %s }", e.Code, e.Kind, rustDebugString(e.Message))
}

var windowsErrorKinds = map[int32]string{
	5:     "PermissionDenied",   // ERROR_ACCESS_DENIED
	183:   "AlreadyExists",      // ERROR_ALREADY_EXISTS
	80:    "AlreadyExists",      // ERROR_FILE_EXISTS
	109:   "BrokenPipe",         // ERROR_BROKEN_PIPE
	2:     "NotFound",           // ERROR_FILE_NOT_FOUND
	3:     "NotFound",           // ERROR_PATH_NOT_FOUND
	15:    "NotFound",           // ERROR_INVALID_DRIVE
	53:    "NotFound",           // ERROR_BAD_NETPATH
	67:    "NotFound",           // ERROR_BAD_NET_NAME
	232:   "BrokenPipe",         // ERROR_NO_DATA
	123:   "InvalidFilename",    // ERROR_INVALID_NAME
	161:   "InvalidFilename",    // ERROR_BAD_PATHNAME
	87:    "InvalidInput",       // ERROR_INVALID_PARAMETER
	8:     "OutOfMemory",        // ERROR_NOT_ENOUGH_MEMORY
	14:    "OutOfMemory",        // ERROR_OUTOFMEMORY
	121:   "TimedOut",           // ERROR_SEM_TIMEOUT
	258:   "TimedOut",           // WAIT_TIMEOUT
	594:   "TimedOut",           // ERROR_DRIVER_CANCEL_TIMEOUT
	995:   "TimedOut",           // ERROR_OPERATION_ABORTED
	1053:  "TimedOut",           // ERROR_SERVICE_REQUEST_TIMEOUT
	1121:  "TimedOut",           // ERROR_COUNTER_TIMEOUT
	1460:  "TimedOut",           // ERROR_TIMEOUT
	5910:  "TimedOut",           // ERROR_RESOURCE_CALL_TIMED_OUT
	7012:  "TimedOut",           // ERROR_CTX_MODEM_RESPONSE_TIMEOUT
	7040:  "TimedOut",           // ERROR_CTX_CLIENT_QUERY_TIMEOUT
	8014:  "TimedOut",           // FRS_ERR_SYSVOL_POPULATE_TIMEOUT
	8226:  "TimedOut",           // ERROR_DS_TIMELIMIT_EXCEEDED
	9705:  "TimedOut",           // DNS_ERROR_RECORD_TIMED_OUT
	13805: "TimedOut",           // ERROR_IPSEC_IKE_TIMED_OUT
	15402: "TimedOut",           // ERROR_RUNLEVEL_SWITCH_TIMEOUT
	15403: "TimedOut",           // ERROR_RUNLEVEL_SWITCH_AGENT_TIMEOUT
	120:   "Unsupported",        // ERROR_CALL_NOT_IMPLEMENTED
	1232:  "HostUnreachable",    // ERROR_HOST_UNREACHABLE
	1231:  "NetworkUnreachable", // ERROR_NETWORK_UNREACHABLE
	267:   "NotADirectory",      // ERROR_DIRECTORY
	336:   "IsADirectory",       // ERROR_DIRECTORY_NOT_SUPPORTED
	145:   "DirectoryNotEmpty",  // ERROR_DIR_NOT_EMPTY
	19:    "ReadOnlyFilesystem", // ERROR_WRITE_PROTECT
	112:   "StorageFull",        // ERROR_DISK_FULL
	39:    "StorageFull",        // ERROR_HANDLE_DISK_FULL
	132:   "NotSeekable",        // ERROR_SEEK_ON_DEVICE
	1295:  "QuotaExceeded",      // ERROR_DISK_QUOTA_EXCEEDED
	223:   "FileTooLarge",       // ERROR_FILE_TOO_LARGE
	170:   "ResourceBusy",       // ERROR_BUSY
	1131:  "Deadlock",           // ERROR_POSSIBLE_DEADLOCK
	17:    "CrossesDevices",     // ERROR_NOT_SAME_DEVICE
	1142:  "TooManyLinks",       // ERROR_TOO_MANY_LINKS
	4:     "TooManyOpenFiles",   // ERROR_TOO_MANY_OPEN_FILES
	206:   "InvalidFilename",    // ERROR_FILENAME_EXCED_RANGE
	1921:  "FilesystemLoop",     // ERROR_CANT_RESOLVE_FILENAME
	10013: "PermissionDenied",   // WSAEACCES
	10048: "AddrInUse",          // WSAEADDRINUSE
	10049: "AddrNotAvailable",   // WSAEADDRNOTAVAIL
	10053: "ConnectionAborted",  // WSAECONNABORTED
	10061: "ConnectionRefused",  // WSAECONNREFUSED
	10054: "ConnectionReset",    // WSAECONNRESET
	10022: "InvalidInput",       // WSAEINVAL
	10057: "NotConnected",       // WSAENOTCONN
	10035: "WouldBlock",         // WSAEWOULDBLOCK
	10060: "TimedOut",           // WSAETIMEDOUT
	10065: "HostUnreachable",    // WSAEHOSTUNREACH
	10050: "NetworkDown",        // WSAENETDOWN
	10051: "NetworkUnreachable", // WSAENETUNREACH
	10069: "QuotaExceeded",      // WSAEDQUOT
	10024: "TooManyOpenFiles",   // WSAEMFILE
	10058: "BrokenPipe",         // WSAESHUTDOWN
}
