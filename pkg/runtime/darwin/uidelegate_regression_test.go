//go:build darwin

package darwin

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	registerNativeScenario("file_input", scenarioFileInput)
}

const fileInputPage = `<!doctype html><html><body>
<input id="f" type="file" multiple>
<script>
const input = document.getElementById("f");
input.addEventListener("change", async function() {
  const names = [];
  let text = "";
  for (const file of input.files) { names.push(file.name); }
  if (input.files.length > 0) { text = await input.files[0].text(); }
  window.__GOURI_INTERNALS__.invoke("fileInputResult", { names: names, text: text });
});
window.__GOURI_INTERNALS__.invoke("fileInputReady", {});
</script></body></html>`

// <input type="file"> must open a file chooser and deliver the chosen files to
// the page. The modal NSOpenPanel is replaced by a function returning real file
// URLs; WebKit's file input path, the delegate and the completion block are real.
func scenarioFileInput(app *App, _ *slog.Logger) error {
	dir, err := os.MkdirTemp("", "gouri-file-input")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	pathA := filepath.Join(dir, "alpha.txt")
	pathB := filepath.Join(dir, "beta.txt")
	if err := os.WriteFile(pathA, []byte("alpha-content"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(pathB, []byte("beta"), 0o644); err != nil {
		return err
	}

	var gotReq openPanelRequest
	panelCalled := make(chan struct{}, 1)
	runOpenPanelOnMain = func(req openPanelRequest) pureobjc.ID {
		gotReq = req
		panelCalled <- struct{}{}
		fileURL := func(p string) pureobjc.ID {
			return pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString(p))
		}
		return objc.NSArray(fileURL(pathA), fileURL(pathB))
	}

	ready := make(chan struct{}, 1)
	result := make(chan struct {
		Names []string `json:"names"`
		Text  string   `json:"text"`
	}, 1)
	app.Bind("fileInputReady", func(context.Context, json.RawMessage) (any, error) {
		ready <- struct{}{}
		return nil, nil
	})
	app.Bind("fileInputResult", func(_ context.Context, raw json.RawMessage) (any, error) {
		var r struct {
			Names []string `json:"names"`
			Text  string   `json:"text"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		result <- r
		return nil, nil
	})

	wc, err := app.CreateWindow(core.WindowOptions{Label: "file-input", Width: 320, Height: 240})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	if err := w.LoadHTML(fileInputPage, "https://localhost/"); err != nil {
		return err
	}
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		return scenarioErrorf("page never loaded")
	}
	// evaluateJavaScript runs with a user gesture, so click() opens the chooser
	// exactly as a real click would.
	if err := w.Eval(`document.getElementById("f").click()`); err != nil {
		return err
	}
	select {
	case <-panelCalled:
	case <-time.After(5 * time.Second):
		return scenarioErrorf("clicking <input type=file> never asked the UI delegate for an open panel")
	}
	if !gotReq.AllowsMultipleSelection {
		return scenarioErrorf("open panel request lost the input's multiple attribute: %+v", gotReq)
	}
	if gotReq.ParentWindow == 0 {
		return scenarioErrorf("open panel request has no parent window")
	}
	select {
	case r := <-result:
		if len(r.Names) != 2 || r.Names[0] != "alpha.txt" || r.Names[1] != "beta.txt" || r.Text != "alpha-content" {
			return scenarioErrorf("page received files %v with first text %q", r.Names, r.Text)
		}
	case <-time.After(5 * time.Second):
		return scenarioErrorf("page never received a change event with the chosen files")
	}
	return w.Close()
}

func TestDarwinFileInputOpensPanelAndDeliversFiles(t *testing.T) {
	runNativeScenario(t, "file_input")
}
