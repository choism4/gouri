//go:build darwin && !ios

package darwin_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/choism4/gouri/internal/desktopapp/scenes"
	"github.com/choism4/gouri/pkg/runtime/darwin"
	"github.com/ebitengine/purego/objc"
)

func isolatedChild() error {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/one" {
			http.SetCookie(w, &http.Cookie{Name: "group", Value: "one", Path: "/"})
		}
		fmt.Fprint(w, "<script>document.title=typeof window.__GOURI_INVOKE__+':'+typeof window.__TAURI_INTERNALS__+':'+document.cookie</script>")
	}))
	defer server.Close()
	return scenes.Play(nil, func(app *darwin.App) error {
		var tabs darwin.IsolatedWebviews
		defer app.DispatchMainSync(tabs.Reset)
		var err error
		front := darwin.IsolatedWebviewID{Profile: "one", ID: "tab"}
		place := darwin.WebviewPlacement{X: 10, Y: 10, Width: 140, Height: 60}
		hidden := func(id darwin.IsolatedWebviewID) bool {
			return objc.ID(tabs.Handle(id)).Send(objc.RegisterName("isHidden")) != 0
		}
		for _, profile := range []string{"one", "two"} {
			id := darwin.IsolatedWebviewID{Profile: profile, ID: "tab"}
			address := server.URL + "/" + profile
			app.DispatchMainSync(func() {
				host := app.WindowWKWebView("keep")
				if id == front {
					err = tabs.Show(host, id, address, place)
				} else {
					err = tabs.Preload(host, id, address, place)
				}
			})
			if err != nil {
				return err
			}
			want := "undefined:undefined:"
			if profile == "one" {
				want += "group=one"
			}
			for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
				var raw, title string
				app.DispatchMainSync(func() { raw, title, err = tabs.Status(id) })
				if err != nil {
					return err
				}
				if raw == address && title == want {
					break
				}
				if time.Since(start) > 6*time.Second {
					return fmt.Errorf("child reported %q %q, want %q %q", raw, title, address, want)
				}
			}
			app.DispatchMainSync(func() {
				if id == front {
					return
				}
				child := tabs.Handle(id)
				if !hidden(id) || hidden(front) {
					err = errors.New("preloading changed the foreground view")
					return
				}
				host := app.WindowWKWebView("keep")
				if err = tabs.Show(host, id, "", place); err != nil {
					return
				}
				if err = tabs.Preload(host, id, server.URL+"/ignored", place); err != nil {
					return
				}
				if hidden(id) || !hidden(front) || tabs.Handle(id) != child {
					err = errors.New("did not reuse the loaded child")
					return
				}
				tabs.Hide(id)
				tabs.Close(id)
				tabs.Close(front)
				if tabs.Handle(id) != 0 {
					err = errors.New("closed view still attached")
				}
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}
