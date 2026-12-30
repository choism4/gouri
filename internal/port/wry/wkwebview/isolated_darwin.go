//go:build darwin && !ios

package wkwebview

import (
	"errors"
	"math"
	"net/url"
	"strings"
	"sync"

	cocoaobjc "github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego/objc"
)

// IsolatedWebviewID identifies one child within an ephemeral profile.
type IsolatedWebviewID struct{ Profile, ID string }

// IsolatedWebviews owns a group of child views for external websites in one window.
// The zero value is ready. Only the current child is visible. Views share ephemeral
// storage only within a profile. No app scripts, IPC handlers or schemes are installed.
// Use on the AppKit main thread only. Call Reset before disposing of the parent.
type IsolatedWebviews struct {
	views    map[IsolatedWebviewID]objc.ID
	stores   map[string]objc.ID
	delegate objc.ID
}

// WebviewPlacement locates a child in top-left CSS pixels. Set ViewportWidth
// to the parent's CSS width, or leave it zero for points. DesktopWidth optionally
// fits a wider page into this frame with a zoom from 25 to 100 percent.
type WebviewPlacement struct{ X, Y, Width, Height, ViewportWidth, DesktopWidth float64 }

// Resolve returns the child frame in parent points and its page zoom.
func (r WebviewPlacement) Resolve(width, height float64, flipped bool) (x, y, w, h, zoom float64, err error) {
	scale := 1.0
	if r.ViewportWidth > 0 {
		scale = width / r.ViewportWidth
	}
	x, y, w, h = r.X*scale, r.Y*scale, r.Width*scale, r.Height*scale
	if !(x >= 0 && y >= 0 && w >= 1 && h >= 1 && x+w <= width+2 && y+h <= height+2) {
		return 0, 0, 0, 0, 0, errors.New("child frame outside window")
	}
	w, h = math.Min(w, width-x), math.Min(h, height-y)
	if w < 1 || h < 1 {
		return 0, 0, 0, 0, 0, errors.New("empty child frame")
	}
	if !flipped {
		y = height - y - h
	}
	zoom = 1
	if r.DesktopWidth > 0 {
		zoom = min(1, max(.25, w/r.DesktopWidth))
	}
	return
}

// AllowedWebAddress accepts absolute HTTP(S) URLs without embedded credentials.
func AllowedWebAddress(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil && !strings.ContainsAny(raw, "\x00\r\n\\")
}

var isolatedNavigationClass = sync.OnceValues(func() (objc.Class, error) {
	return objc.RegisterClass("GouriIsolatedBrowserNavigation", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: objc.RegisterName("webView:decidePolicyForNavigationAction:decisionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, action objc.ID, decide objc.Block) {
			var policy uintptr
			request := send(ID(action), "request")
			target := send(ID(request), "URL")
			if AllowedWebAddress(cocoaobjc.GoString(send(ID(target), "absoluteString"))) {
				policy = 1
			}
			callBlock(ID(decide), policy)
		}},
	})
})

// Reset releases every view and the ephemeral profile stores.
func (t *IsolatedWebviews) Reset() {
	for key := range t.views {
		t.Close(key)
	}
	for _, store := range t.stores {
		store.Send(objc.RegisterName("release"))
	}
	if t.delegate != 0 {
		t.delegate.Send(objc.RegisterName("release"))
	}
	*t = IsolatedWebviews{}
}

// Close releases one view, retaining its profile until Reset.
func (t *IsolatedWebviews) Close(key IsolatedWebviewID) {
	view := t.views[key]
	if view == 0 {
		return
	}
	delete(t.views, key)
	view.Send(objc.RegisterName("stopLoading"))
	view.Send(objc.RegisterName("removeFromSuperview"))
	view.Send(objc.RegisterName("setNavigationDelegate:"), objc.ID(0))
	view.Send(objc.RegisterName("release"))
}

func (t *IsolatedWebviews) create(key IsolatedWebviewID, frame cocoaobjc.NSRect) (objc.ID, error) {
	store := t.stores[key.Profile]
	if store == 0 {
		store = objc.ID(objc.GetClass("WKWebsiteDataStore")).Send(objc.RegisterName("nonPersistentDataStore"))
		if store == 0 {
			return 0, errors.New("missing isolated browser store")
		}
		t.stores[key.Profile] = store.Send(objc.RegisterName("retain"))
	}
	cfg := objc.ID(objc.GetClass("WKWebViewConfiguration")).Send(objc.RegisterName("new"))
	if cfg == 0 {
		return 0, errors.New("cannot configure native browser")
	}
	defer cfg.Send(objc.RegisterName("release"))
	cfg.Send(objc.RegisterName("setWebsiteDataStore:"), store)
	view := objc.ID(objc.GetClass("WKWebView")).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithFrame:configuration:"), frame, cfg)
	if view == 0 {
		return 0, errors.New("cannot create native browser")
	}
	view.Send(objc.RegisterName("setNavigationDelegate:"), t.delegate)
	view.Send(objc.RegisterName("setAllowsBackForwardNavigationGestures:"), true)
	t.views[key] = view
	return view, nil
}

// Navigate loads an HTTP(S) address in a child that already exists.
func (t *IsolatedWebviews) Navigate(key IsolatedWebviewID, raw string) error {
	view := t.views[key]
	if view == 0 {
		return errors.New("child view closed")
	}
	if !AllowedWebAddress(raw) {
		return errors.New("invalid browser URL")
	}
	u := cocoaobjc.NSURL(raw)
	if u == 0 {
		return errors.New("invalid browser URL")
	}
	req := objc.ID(objc.GetClass("NSURLRequest")).Send(objc.RegisterName("requestWithURL:"), u)
	if req == 0 || view.Send(objc.RegisterName("loadRequest:"), req) == 0 {
		return errors.New("browser navigation failed")
	}
	return nil
}

// Show places the child above the parent WKWebView. initialURL is used only
// when creating a new view. The host must be the live WindowWKWebView handle.
func (t *IsolatedWebviews) Show(host uintptr, key IsolatedWebviewID, initialURL string, r WebviewPlacement) error {
	return t.place(host, key, initialURL, r, true)
}

// Preload starts loading a new child in the background without changing
// which child is visible. An existing child keeps its page and visibility.
func (t *IsolatedWebviews) Preload(host uintptr, key IsolatedWebviewID, initialURL string, r WebviewPlacement) error {
	return t.place(host, key, initialURL, r, false)
}

func (t *IsolatedWebviews) place(host uintptr, key IsolatedWebviewID, initialURL string, r WebviewPlacement, foreground bool) error {
	owner := objc.ID(host)
	if owner == 0 || key.ID == "" {
		return errors.New("missing child or owner")
	}
	bounds := cocoaobjc.SendRect(owner, cocoaobjc.Sel("bounds"))
	x, y, w, h, zoom, err := r.Resolve(bounds.Size.Width, bounds.Size.Height, owner.Send(objc.RegisterName("isFlipped")) != 0)
	if err != nil {
		return err
	}
	frame := cocoaobjc.NSMakeRect(x+bounds.Origin.X, y+bounds.Origin.Y, w, h)
	if t.delegate == 0 {
		cls, err := isolatedNavigationClass()
		if err != nil {
			return err
		}
		delegate := objc.ID(cls).Send(objc.RegisterName("new"))
		if delegate == 0 {
			return errors.New("missing navigation delegate")
		}
		*t = IsolatedWebviews{views: map[IsolatedWebviewID]objc.ID{}, stores: map[string]objc.ID{}, delegate: delegate}
	}
	view := t.views[key]
	if view == 0 {
		if !AllowedWebAddress(initialURL) {
			return errors.New("missing initial browser URL")
		}
		view, err = t.create(key, frame)
		if err != nil {
			return err
		}
		if err = t.Navigate(key, initialURL); err != nil {
			t.Close(key)
			return err
		}
	} else if !foreground {
		return nil
	}
	if foreground {
		for k, other := range t.views {
			if k != key {
				other.Send(objc.RegisterName("setHidden:"), true)
			}
		}
	} else {
		view.Send(objc.RegisterName("setHidden:"), true)
	}
	view.Send(objc.RegisterName("setFrame:"), frame)
	if objc.Send[float64](view, objc.RegisterName("pageZoom")) != zoom {
		view.Send(objc.RegisterName("setPageZoom:"), zoom)
	}
	if view.Send(objc.RegisterName("superview")) != owner {
		owner.Send(objc.RegisterName("addSubview:positioned:relativeTo:"), view, int(1), objc.ID(0))
	}
	if foreground {
		view.Send(objc.RegisterName("setHidden:"), false)
	}
	return nil
}

// Handle returns a borrowed WKWebView handle or zero if the tab is closed.
func (t *IsolatedWebviews) Handle(key IsolatedWebviewID) uintptr { return uintptr(t.views[key]) }

// Hide hides a child without discarding its current document.
func (t *IsolatedWebviews) Hide(key IsolatedWebviewID) {
	if view := t.views[key]; view != 0 {
		view.Send(objc.RegisterName("setHidden:"), true)
	}
}

func (t *IsolatedWebviews) history(key IsolatedWebviewID, action string) error {
	view := t.views[key]
	if view == 0 {
		return errors.New("child view closed")
	}
	view.Send(objc.RegisterName(action))
	return nil
}

// Back goes to the previous history entry.
func (t *IsolatedWebviews) Back(key IsolatedWebviewID) error { return t.history(key, "goBack") }

// Forward goes to the next history entry.
func (t *IsolatedWebviews) Forward(key IsolatedWebviewID) error { return t.history(key, "goForward") }

// Reload reloads the current page.
func (t *IsolatedWebviews) Reload(key IsolatedWebviewID) error { return t.history(key, "reload") }

// Status returns the current address and document title. Both are untrusted content.
func (t *IsolatedWebviews) Status(key IsolatedWebviewID) (address, title string, err error) {
	view := t.views[key]
	if view == 0 {
		return "", "", errors.New("child view closed")
	}
	u := view.Send(objc.RegisterName("URL"))
	if u != 0 {
		address = cocoaobjc.GoString(u.Send(objc.RegisterName("absoluteString")))
	}
	return address, cocoaobjc.GoString(view.Send(objc.RegisterName("title"))), nil
}
