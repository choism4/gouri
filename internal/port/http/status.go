// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/status.rs.

package http

import "fmt"

// InvalidStatusCode matches http::status::InvalidStatusCode (src/status.rs:536).
type InvalidStatusCode struct{}

func (InvalidStatusCode) Error() string { return "invalid status code" }

// ErrInvalidStatusCode is the sentinel value for InvalidStatusCode.
var ErrInvalidStatusCode error = InvalidStatusCode{}

// StatusCode represents an HTTP status code in the range 100..=999 (http::StatusCode).
type StatusCode struct {
	code uint16
}

// Standard HTTP status code constants matching http 1.5.0 src/status.rs:321-517.
var (
	StatusContinue                      = StatusCode{100}
	StatusSwitchingProtocols            = StatusCode{101}
	StatusProcessing                    = StatusCode{102}
	StatusEarlyHints                    = StatusCode{103}
	StatusOK                            = StatusCode{200}
	StatusCreated                       = StatusCode{201}
	StatusAccepted                      = StatusCode{202}
	StatusNonAuthoritativeInformation   = StatusCode{203}
	StatusNoContent                     = StatusCode{204}
	StatusResetContent                  = StatusCode{205}
	StatusPartialContent                = StatusCode{206}
	StatusMultiStatus                   = StatusCode{207}
	StatusAlreadyReported               = StatusCode{208}
	StatusIMUsed                        = StatusCode{226}
	StatusMultipleChoices               = StatusCode{300}
	StatusMovedPermanently              = StatusCode{301}
	StatusFound                         = StatusCode{302}
	StatusSeeOther                      = StatusCode{303}
	StatusNotModified                   = StatusCode{304}
	StatusUseProxy                      = StatusCode{305}
	StatusTemporaryRedirect             = StatusCode{307}
	StatusPermanentRedirect             = StatusCode{308}
	StatusBadRequest                    = StatusCode{400}
	StatusUnauthorized                  = StatusCode{401}
	StatusPaymentRequired               = StatusCode{402}
	StatusForbidden                     = StatusCode{403}
	StatusNotFound                      = StatusCode{404}
	StatusMethodNotAllowed              = StatusCode{405}
	StatusNotAcceptable                 = StatusCode{406}
	StatusProxyAuthenticationRequired   = StatusCode{407}
	StatusRequestTimeout                = StatusCode{408}
	StatusConflict                      = StatusCode{409}
	StatusGone                          = StatusCode{410}
	StatusLengthRequired                = StatusCode{411}
	StatusPreconditionFailed            = StatusCode{412}
	StatusPayloadTooLarge               = StatusCode{413}
	StatusURITooLong                    = StatusCode{414}
	StatusUnsupportedMediaType          = StatusCode{415}
	StatusRangeNotSatisfiable           = StatusCode{416}
	StatusExpectationFailed             = StatusCode{417}
	StatusImATeapot                     = StatusCode{418}
	StatusMisdirectedRequest            = StatusCode{421}
	StatusUnprocessableEntity           = StatusCode{422}
	StatusLocked                        = StatusCode{423}
	StatusFailedDependency              = StatusCode{424}
	StatusTooEarly                      = StatusCode{425}
	StatusUpgradeRequired               = StatusCode{426}
	StatusPreconditionRequired          = StatusCode{428}
	StatusTooManyRequests               = StatusCode{429}
	StatusRequestHeaderFieldsTooLarge   = StatusCode{431}
	StatusUnavailableForLegalReasons    = StatusCode{451}
	StatusInternalServerError           = StatusCode{500}
	StatusNotImplemented                = StatusCode{501}
	StatusBadGateway                    = StatusCode{502}
	StatusServiceUnavailable            = StatusCode{503}
	StatusGatewayTimeout                = StatusCode{504}
	StatusHTTPVersionNotSupported       = StatusCode{505}
	StatusVariantAlsoNegotiates         = StatusCode{506}
	StatusInsufficientStorage           = StatusCode{507}
	StatusLoopDetected                  = StatusCode{508}
	StatusNotExtended                   = StatusCode{510}
	StatusNetworkAuthenticationRequired = StatusCode{511}
)

// DefaultStatusCode returns StatusCode::default() (200 OK).
func DefaultStatusCode() StatusCode { return StatusOK }

// StatusCodeFromUint16 validates src is in 100..=999 (src/status.rs:73-80).
func StatusCodeFromUint16(src uint16) (StatusCode, error) {
	if src >= 100 && src <= 999 {
		return StatusCode{code: src}, nil
	}
	return StatusCode{}, InvalidStatusCode{}
}

// StatusCodeFromBytes parses exactly 3 ASCII digits in 100..=999 (src/status.rs:83-101).
func StatusCodeFromBytes(src []byte) (StatusCode, error) {
	if len(src) != 3 {
		return StatusCode{}, InvalidStatusCode{}
	}
	a := src[0] - '0'
	b := src[1] - '0'
	c := src[2] - '0'
	if a == 0 || a > 9 || b > 9 || c > 9 {
		return StatusCode{}, InvalidStatusCode{}
	}
	return StatusCode{code: uint16(a)*100 + uint16(b)*10 + uint16(c)}, nil
}

// ParseStatusCode parses a 3-digit ASCII status code string.
func ParseStatusCode(s string) (StatusCode, error) {
	return StatusCodeFromBytes([]byte(s))
}

// Uint16 returns the numeric code (StatusCode::as_u16).
func (s StatusCode) Uint16() uint16 { return s.code }

// IsValid reports whether s holds a code in 100..=999.
func (s StatusCode) IsValid() bool { return s.code >= 100 && s.code <= 999 }

// CodeString returns the 3-digit decimal code string (StatusCode::as_str).
func (s StatusCode) CodeString() string {
	if !s.IsValid() {
		return ""
	}
	b := [3]byte{
		'0' + byte(s.code/100),
		'0' + byte((s.code/10)%10),
		'0' + byte(s.code%10),
	}
	return string(b[:])
}

// CanonicalReason returns the standardized reason phrase and true, or ("", false)
// if the code has none (src/status.rs:321-517). Note that 203 is literally
// "Non Authoritative Information" without a hyphen.
func (s StatusCode) CanonicalReason() (string, bool) {
	switch s.code {
	case 100:
		return "Continue", true
	case 101:
		return "Switching Protocols", true
	case 102:
		return "Processing", true
	case 103:
		return "Early Hints", true
	case 200:
		return "OK", true
	case 201:
		return "Created", true
	case 202:
		return "Accepted", true
	case 203:
		return "Non Authoritative Information", true
	case 204:
		return "No Content", true
	case 205:
		return "Reset Content", true
	case 206:
		return "Partial Content", true
	case 207:
		return "Multi-Status", true
	case 208:
		return "Already Reported", true
	case 226:
		return "IM Used", true
	case 300:
		return "Multiple Choices", true
	case 301:
		return "Moved Permanently", true
	case 302:
		return "Found", true
	case 303:
		return "See Other", true
	case 304:
		return "Not Modified", true
	case 305:
		return "Use Proxy", true
	case 307:
		return "Temporary Redirect", true
	case 308:
		return "Permanent Redirect", true
	case 400:
		return "Bad Request", true
	case 401:
		return "Unauthorized", true
	case 402:
		return "Payment Required", true
	case 403:
		return "Forbidden", true
	case 404:
		return "Not Found", true
	case 405:
		return "Method Not Allowed", true
	case 406:
		return "Not Acceptable", true
	case 407:
		return "Proxy Authentication Required", true
	case 408:
		return "Request Timeout", true
	case 409:
		return "Conflict", true
	case 410:
		return "Gone", true
	case 411:
		return "Length Required", true
	case 412:
		return "Precondition Failed", true
	case 413:
		return "Payload Too Large", true
	case 414:
		return "URI Too Long", true
	case 415:
		return "Unsupported Media Type", true
	case 416:
		return "Range Not Satisfiable", true
	case 417:
		return "Expectation Failed", true
	case 418:
		return "I'm a teapot", true
	case 421:
		return "Misdirected Request", true
	case 422:
		return "Unprocessable Entity", true
	case 423:
		return "Locked", true
	case 424:
		return "Failed Dependency", true
	case 425:
		return "Too Early", true
	case 426:
		return "Upgrade Required", true
	case 428:
		return "Precondition Required", true
	case 429:
		return "Too Many Requests", true
	case 431:
		return "Request Header Fields Too Large", true
	case 451:
		return "Unavailable For Legal Reasons", true
	case 500:
		return "Internal Server Error", true
	case 501:
		return "Not Implemented", true
	case 502:
		return "Bad Gateway", true
	case 503:
		return "Service Unavailable", true
	case 504:
		return "Gateway Timeout", true
	case 505:
		return "HTTP Version Not Supported", true
	case 506:
		return "Variant Also Negotiates", true
	case 507:
		return "Insufficient Storage", true
	case 508:
		return "Loop Detected", true
	case 510:
		return "Not Extended", true
	case 511:
		return "Network Authentication Required", true
	default:
		return "", false
	}
}

// String formats s matching StatusCode's Display impl (src/status.rs:219-227).
func (s StatusCode) String() string {
	reason, ok := s.CanonicalReason()
	if !ok {
		reason = "<unknown status code>"
	}
	return fmt.Sprintf("%d %s", s.code, reason)
}

// IsInformational reports whether s is in 100..=199.
func (s StatusCode) IsInformational() bool { return s.code >= 100 && s.code < 200 }

// IsSuccess reports whether s is in 200..=299.
func (s StatusCode) IsSuccess() bool { return s.code >= 200 && s.code < 300 }

// IsRedirection reports whether s is in 300..=399.
func (s StatusCode) IsRedirection() bool { return s.code >= 300 && s.code < 400 }

// IsClientError reports whether s is in 400..=499.
func (s StatusCode) IsClientError() bool { return s.code >= 400 && s.code < 500 }

// IsServerError reports whether s is in 500..=599.
func (s StatusCode) IsServerError() bool { return s.code >= 500 && s.code < 600 }
