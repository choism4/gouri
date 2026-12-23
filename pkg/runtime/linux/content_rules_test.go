package linux

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/transporttest"
	"github.com/choism4/gouri/pkg/ipc"
)

// windowSchemeTask is a request of a window that shows page.
type windowSchemeTask struct {
	mockSchemeTask
	page  string
	noIPC bool
}

func (w *windowSchemeTask) windowContext(ctx context.Context) context.Context {
	var shown *ipc.PageCall
	if w.page != "" {
		shown = &ipc.PageCall{Window: "main", Origin: ipc.OriginFromURL(w.page), PageURL: w.page}
	}
	return ipc.WithSchemeWindow(ipc.RuntimeGuard{Origins: []string{transporttest.DevPage}}.SchemeContext(ctx), shown, w.noIPC)
}

func TestOnlyOwnPagesReadContent(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "x.txt")
	if err := os.WriteFile(file, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	ran := 0
	binaries := ipc.NewBinaryRegistry()
	binaries.Register("data", func(context.Context, map[string]string) ([]byte, string, error) {
		ran++
		return []byte("binary"), "text/plain", nil
	})
	h := &assetProviderSchemeHandler{
		provider:   &fsAssetProvider{fsys: fstest.MapFS{"index.html": {Data: []byte("page")}}},
		binaries:   binaries,
		localRoots: makeLocalFileRoots([]string{root}),
	}
	send := func(r transporttest.Request, page string, noIPC bool) transporttest.Answer {
		task := &windowSchemeTask{mockSchemeTask{url: r.URL, method: r.Method, headers: r.Headers, windowLabel: "main"}, page, noIPC}
		h.StartURLSchemeTask(task)
		return transporttest.Answer{Status: task.statusCode, Headers: task.respHeaders, Body: string(task.respBody)}
	}
	count := func() int { n := ran; ran = 0; return n }
	for _, u := range []string{"gouri://localhost/binary/data?x=1", "gouri://binary/data"} {
		transporttest.CheckContent(t, transporttest.Content{Name: u, URL: u, Body: "binary", Binary: true, Ran: count, Send: send})
	}
	transporttest.CheckContent(t, transporttest.Content{Name: "local file", URL: "gouri://localhost" + file, Body: "file", Send: send})
	transporttest.CheckContent(t, transporttest.Content{Name: "bundled file", URL: "gouri://localhost/index.html", Body: "page", Open: true, Send: send})
}
