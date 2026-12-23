//go:build darwin && !ios

package wkwebview

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/choism4/gouri/internal/port/wry"
)

func init() { children["blob"] = func() error { return runApplication(blobChild) } }

// blobChild shows the page that scratch/blob/tauri shows.
func blobChild(*session) error {
	page, err := os.ReadFile(os.Getenv("BLOB_PAGE"))
	if err != nil {
		return err
	}
	done := make(chan string, 1)
	o := attributes(func(o *options) {
		o.ID, o.URL, o.Incognito = ptr("blob"), ptr("blobtest://localhost/"), true
		o.CustomProtocols["blobtest"] = func(_ string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
			query, _ := r.URI.Query()
			body, mime := string(page), "text/html"
			switch r.URI.Path() {
			case "/":
			case "/echo":
				fmt.Printf("RESULT %s %d bytes\n", query, len(r.Body))
				body, mime = strconv.Itoa(len(r.Body)), "text/plain"
			default:
				done <- query
			}
			response := wry.DefaultResponse([]byte(body))
			response.Headers.Insert(wry.MustParseHeaderName("content-type"), wry.MustHeaderValue(mime))
			responder.Respond(response)
		}
	})
	onMain(func() { _, err = New(plainDelegates{}, newNativeWindow(), &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes) })
	if err != nil {
		return err
	}
	select {
	case q := <-done:
		q, _ = url.QueryUnescape(q)
		fmt.Println("PAGE", q)
		return nil
	case <-time.After(60 * time.Second):
		return errors.New("the page has not finished")
	}
}
