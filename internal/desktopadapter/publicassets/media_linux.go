//go:build linux && !android

package publicassets

import (
	"context"
	"maps"
	"sync/atomic"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/medialoopback"
	"github.com/choism4/gouri/pkg/protocol"
)

// playMedia puts a medialoopback.Server before gouri:// and asset://. Its script is for every page.
func playMedia(o *Options, c desktopapp.Content) (script string, err error) {
	type content struct {
		handlers map[string]desktopadapter.AsyncSchemeHandler
		files    func(string) (string, bool, error)
	}
	var current atomic.Pointer[content]
	server := medialoopback.New(medialoopback.Options{
		Logger:   c.Logger,
		Dispatch: c.Dispatch,
		Handler: func(name string) medialoopback.Handler {
			if now := current.Load(); now != nil {
				return now.handlers[name]
			}
			return nil
		},
		Files: func(uri string) (string, bool, error) {
			if now := current.Load(); now != nil && now.files != nil {
				return now.files(uri)
			}
			return "", false, nil
		},
	})
	if script, err = server.Script(); err != nil {
		return "", err
	}
	o.Wrap = func(_ desktopadapter.Application, router *protocol.Router, handlers map[string]desktopadapter.AsyncSchemeHandler) error {
		now := &content{handlers: maps.Clone(handlers)}
		if o.Scheme == "gouri" && !o.answers() {
			now.files = router.LocalFile
		}
		current.Store(now)
		page := handlers["gouri"]
		if page == nil {
			return nil
		}
		handlers["gouri"] = func(ctx context.Context, method, uri string, headers map[string]string, body []byte, respond func(int, map[string]string, []byte)) {
			page(ctx, method, uri, headers, body, func(status int, headers map[string]string, body []byte) {
				headers = maps.Clone(headers)
				server.AllowMedia(uri, headers)
				respond(status, headers, body)
			})
		}
		return nil
	}
	return script, nil
}
