//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

// Cookie represents a native webview cookie. Optional fields distinguish
// omitted values from an explicit false or zero.
type Cookie = rt.Cookie
type CookieDuration = wry.CookieDuration
type SameSite = wry.SameSite

const (
	SameSiteStrict = wry.SameSiteStrict
	SameSiteLax    = wry.SameSiteLax
	SameSiteNone   = wry.SameSiteNone
)

// WebviewCookies uses the browser profile of the selected webview. On
// Windows, read cookies in an asynchronous command or a worker goroutine.
// Waiting on the UI thread can prevent WebView2 from completing the read.
type WebviewCookies interface {
	Cookies() ([]Cookie, error)
	CookiesForURL(raw string) ([]Cookie, error)
	SetCookie(Cookie) error
	DeleteCookie(Cookie) error
}

func (v commandWebview) CookiesForURL(raw string) ([]Cookie, error) {
	return desktopadapter.WebviewCookiesForURL(v.Webview, raw)
}
