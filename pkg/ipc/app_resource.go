package ipc

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// CheckBinaryRequest decides whether a page may call a binary handler: the rule
// of CheckAppResource, and the window may use IPC.
func CheckBinaryRequest(ctx context.Context, reqHeaders map[string]string) error {
	rc := runtimeCallFrom(ctx)
	if window := WindowLabelFromContext(ctx); rc.ipcDisabled || (rc.policy != nil && window != "" && !rc.policy.ShouldInjectBridgeForWebview(window, rc.webview)) {
		return fmt.Errorf("%s: ipc is disabled for window %q", ErrCodePermissionDenied, window)
	}
	return CheckAppResource(ctx, reqHeaders)
}

// CheckAppResource decides whether a page may ask for content the application
// serves through its own protocol besides the bundled files: binary handlers and
// local files. Only the application's own pages may. It must run before a
// handler is called or a file is opened.
//
// A page names itself in the Origin header. Images, media and requests within
// one origin have none; then the Referer header and the page the window shows
// decide. ctx comes from the runtime's SchemeTaskContext. Such a request can
// still come from a frame of another site inside an own page; it cannot read the
// answer, but a binary handler runs, so binary handlers must only read.
func CheckAppResource(ctx context.Context, reqHeaders map[string]string) error {
	rc := runtimeCallFrom(ctx)
	for _, name := range []string{"Origin", "Referer"} {
		from := strings.TrimSpace(lookupHeaderCI(reqHeaders, name))
		if from == "" {
			continue
		}
		if !IsAppOrigin(ctx, OriginFromURL(from)) {
			return fmt.Errorf("%s: %q is not a page of the application", ErrCodePermissionDenied, from)
		}
		return nil
	}
	if rc.page != nil && !(RuntimeGuard{Policy: rc.policy, Origins: rc.origins}).isOwn(*rc.page) {
		return errors.New(ErrCodePermissionDenied + ": the window shows a page that is not the application's")
	}
	return nil
}

// AllowAppReader lets the page that sent a request read the response if it is
// the application's own. It replaces an Access-Control-Allow-Origin header that
// is already there and returns headers.
func AllowAppReader(ctx context.Context, reqHeaders, headers map[string]string) map[string]string {
	if headers == nil {
		headers = make(map[string]string, 2)
	}
	for name := range headers {
		if strings.EqualFold(name, "Access-Control-Allow-Origin") {
			delete(headers, name)
		}
	}
	return allowReader(appReader(ctx, reqHeaders), headers)
}

func appReader(ctx context.Context, reqHeaders map[string]string) string {
	if origin := OriginFromURL(lookupHeaderCI(reqHeaders, "Origin")); IsAppOrigin(ctx, origin) {
		return origin
	}
	if rc := runtimeCallFrom(ctx); len(reqHeaders) == 0 && rc.page != nil {
		// Older WebKitGTK versions do not hand over request headers. The answer
		// then names the page of the window, never the one that asked.
		if origin := OriginFromURL(rc.page.PageURL); IsAppOrigin(ctx, origin) {
			return origin
		}
	}
	return ""
}
