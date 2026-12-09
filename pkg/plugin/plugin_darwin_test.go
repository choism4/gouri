//go:build darwin

package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const darwinChildEnv = "GOURI_PLUGIN_DARWIN_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(darwinChildEnv) == "1" {
		os.Exit(runDarwinPluginChild())
	}
	os.Exit(m.Run())
}

// TestDarwinNativeClipboardAndDialogs runs an isolated accessory-policy NSApplication
// child process so objc.DispatchMainSync executes on the real macOS main thread without
// popping up a UI modal or touching the user's generalPasteboard.
func TestDarwinNativeClipboardAndDialogs(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), darwinChildEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("darwin native plugin verification child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "DARWIN_PLUGIN_VERIFIED") {
		t.Fatalf("expected DARWIN_PLUGIN_VERIFIED marker, got:\n%s", string(out))
	}
	t.Logf("Darwin native plugin verification output:\n%s", strings.TrimSpace(string(out)))
}

func runDarwinPluginChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := objc.LoadFrameworks(); err != nil {
		fmt.Fprintf(os.Stderr, "LoadFrameworks error: %v\n", err)
		return 1
	}

	nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	if nsApp == 0 {
		fmt.Fprintln(os.Stderr, "NSApplication sharedApplication returned nil")
		return 1
	}
	// Accessory policy avoids Dock icon / focus stealing during automated tests.
	nsApp.Send(objc.Sel("setActivationPolicy:"), uintptr(1))

	stopApp := func() {
		objc.DispatchMainAsync(func() {
			nsApp.Send(objc.Sel("stop:"), pureobjc.ID(0))
			event := pureobjc.ID(objc.Class("NSEvent")).Send(
				objc.Sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
				uintptr(15), // NSEventTypeApplicationDefined
				objc.NSMakePoint(0, 0),
				uintptr(0),
				float64(0),
				int(0),
				pureobjc.ID(0),
				int16(0),
				int(0),
				int(0),
			)
			if event != 0 {
				nsApp.Send(objc.Sel("postEvent:atStart:"), event, true)
			}
		})
	}

	watchdog := time.AfterFunc(5*time.Second, func() {
		fmt.Fprintln(os.Stderr, "darwin plugin verification timed out")
		stopApp()
	})
	defer watchdog.Stop()

	resultCh := make(chan error, 1)
	go func() {
		defer stopApp()
		resultCh <- verifyDarwinPluginsFromBackground()
	}()

	nsApp.Send(objc.Sel("run"))

	if err := <-resultCh; err != nil {
		fmt.Fprintf(os.Stderr, "verification error: %v\n", err)
		return 1
	}
	fmt.Println("DARWIN_PLUGIN_VERIFIED")
	return 0
}

func verifyDarwinPluginsFromBackground() error {
	// 1. Verify NSPasteboard roundtrip using an isolated pasteboardWithUniqueName.
	pbBackend, cleanup, err := newUniquePasteboardBackend()
	if err != nil {
		return fmt.Errorf("newUniquePasteboardBackend: %w", err)
	}
	defer cleanup()

	r := ipc.NewRouter()
	if err := RegisterAllOnRouter(r, WithClipboardBackend(pbBackend)); err != nil {
		return fmt.Errorf("RegisterAllOnRouter: %w", err)
	}

	samples := []string{
		"hello gouri pasteboard",
		"한국어 UTF-8 🚀 café\nline2",
		"",
	}
	for i, want := range samples {
		writeResp := r.HandleRaw(context.Background(), []byte(fmt.Sprintf(
			`{"id":"w_%d","cmd":"plugin:clipboard|writeText","args":{"text":%q}}`, i, want,
		)))
		if !writeResp.OK {
			return fmt.Errorf("writeText(%q) failed: %s", want, writeResp.Error)
		}

		readResp := r.HandleRaw(context.Background(), []byte(fmt.Sprintf(
			`{"id":"r_%d","cmd":"plugin:clipboard|readText","args":{}}`, i,
		)))
		if !readResp.OK {
			return fmt.Errorf("readText failed: %s", readResp.Error)
		}
		got, _ := readResp.Data.(string)
		if got != want {
			return fmt.Errorf("pasteboard roundtrip = %q, want %q", got, want)
		}
	}

	// 1a. Images: writeImage puts an NSImage on the pasteboard, readImage
	// returns an Image rid whose rgba() is the same pixels (alpha kept, not
	// premultiplied); a PNG-only pasteboard is read too, and a pasteboard
	// without an image rejects like arboard's ContentNotAvailable.
	if err := verifyDarwinClipboardImages(r, pbBackend); err != nil {
		return err
	}

	// 1b. An empty pasteboard, or one holding only non-text data, must make readText
	// reject with arboard's ContentNotAvailable message like
	// tauri-plugin-clipboard-manager, instead of resolving "".
	for _, kind := range []string{"empty", "html-only"} {
		objc.DispatchMainSync(func() {
			pbBackend.pasteboardID.Send(objc.Sel("clearContents"))
			if kind == "html-only" {
				pbBackend.pasteboardID.Send(objc.Sel("setString:forType:"), objc.NSString("<b>x</b>"), objc.NSString(nsPasteboardTypeHTML))
			}
		})
		resp := r.HandleRaw(context.Background(), []byte(`{"id":"r_none","cmd":"plugin:clipboard|readText","args":{}}`))
		if resp.OK {
			return fmt.Errorf("readText on %s pasteboard resolved %v, want a rejection", kind, resp.Data)
		}
		if !strings.Contains(resp.Error, ClipboardContentNotAvailableMessage) {
			return fmt.Errorf("readText on %s pasteboard error = %q, want %q", kind, resp.Error, ClipboardContentNotAvailableMessage)
		}
	}

	// 1c. writeSecret marks the item with org.nspasteboard.ConcealedType like
	// arboard's exclude_from_history, and clear empties the pasteboard.
	if resp := r.HandleRaw(context.Background(), []byte(`{"id":"s","cmd":"plugin:clipboard-manager|write_secret","args":{"text":"hunter2"}}`)); !resp.OK {
		return fmt.Errorf("writeSecret failed: %s", resp.Error)
	}
	if resp := r.HandleRaw(context.Background(), []byte(`{"id":"r_s","cmd":"plugin:clipboard|readText","args":{}}`)); !resp.OK || resp.Data != "hunter2" {
		return fmt.Errorf("readText after writeSecret = %+v", resp)
	}
	concealed := false
	objc.DispatchMainSync(func() {
		types := pbBackend.pasteboardID.Send(objc.Sel("types"))
		concealed = types != 0 && uint8(types.Send(objc.Sel("containsObject:"), objc.NSString(nsPasteboardTypeConcealed))) != 0
	})
	if !concealed {
		return fmt.Errorf("writeSecret did not add %s", nsPasteboardTypeConcealed)
	}
	if resp := r.HandleRaw(context.Background(), []byte(`{"id":"c","cmd":"plugin:clipboard-manager|clear","args":{}}`)); !resp.OK {
		return fmt.Errorf("clear failed: %s", resp.Error)
	}
	var count uintptr
	objc.DispatchMainSync(func() {
		if items := pbBackend.pasteboardID.Send(objc.Sel("pasteboardItems")); items != 0 {
			count = objc.SendUintptr(items, objc.Sel("count"))
		}
	})
	if count != 0 {
		return fmt.Errorf("pasteboard has %d items after clear", count)
	}

	// 2. Verify NSOpenPanel and NSSavePanel Objective-C classes, selectors, and instantiation
	// on the main thread via DispatchMainSync without blocking on runModal.
	var panelErr error
	objc.DispatchMainSync(func() {
		openCls := objc.Class("NSOpenPanel")
		if openCls == 0 {
			panelErr = fmt.Errorf("NSOpenPanel class not found")
			return
		}
		openPanel := pureobjc.ID(openCls).Send(objc.Sel("openPanel"))
		if openPanel == 0 {
			panelErr = fmt.Errorf("[NSOpenPanel openPanel] returned nil")
			return
		}
		for _, selName := range []string{
			"setCanChooseFiles:",
			"setCanChooseDirectories:",
			"setAllowsMultipleSelection:",
			"setTitle:",
			"setDirectoryURL:",
			"runModal",
			"URLs",
		} {
			if !objc.RespondsToSelector(openPanel, objc.Sel(selName)) {
				panelErr = fmt.Errorf("NSOpenPanel does not respond to %s", selName)
				return
			}
		}
		openPanel.Send(objc.Sel("setCanChooseFiles:"), true)
		openPanel.Send(objc.Sel("setCanChooseDirectories:"), false)
		openPanel.Send(objc.Sel("setAllowsMultipleSelection:"), true)
		canCreate := true
		configureSavePanel(openPanel, "Open Test", "/tmp", &canCreate, []FileFilter{
			{Name: "Text", Extensions: []string{"txt", ".md"}},
		}, false)

		saveCls := objc.Class("NSSavePanel")
		if saveCls == 0 {
			panelErr = fmt.Errorf("NSSavePanel class not found")
			return
		}
		savePanel := pureobjc.ID(saveCls).Send(objc.Sel("savePanel"))
		if savePanel == 0 {
			panelErr = fmt.Errorf("[NSSavePanel savePanel] returned nil")
			return
		}
		for _, selName := range []string{
			"setTitle:",
			"setDirectoryURL:",
			"setNameFieldStringValue:",
			"setCanCreateDirectories:",
			"runModal",
			"URL",
		} {
			if !objc.RespondsToSelector(savePanel, objc.Sel(selName)) {
				panelErr = fmt.Errorf("NSSavePanel does not respond to %s", selName)
				return
			}
		}
		configureSavePanel(savePanel, "Save Test", "/tmp/out.txt", &canCreate, []FileFilter{
			{Name: "JSON", Extensions: []string{"json"}},
		}, true)

		// 3. Verify NSAlert class, selectors, and configuration for ask/message dialogs
		// on the main thread without blocking on runModal.
		alertCls := objc.Class("NSAlert")
		if alertCls == 0 {
			panelErr = fmt.Errorf("NSAlert class not found")
			return
		}
		alert := pureobjc.ID(alertCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if alert == 0 {
			panelErr = fmt.Errorf("[NSAlert alloc init] returned nil")
			return
		}
		defer objc.Release(alert)
		for _, selName := range []string{
			"setAlertStyle:",
			"setMessageText:",
			"setInformativeText:",
			"addButtonWithTitle:",
			"runModal",
		} {
			if !objc.RespondsToSelector(alert, objc.Sel(selName)) {
				panelErr = fmt.Errorf("NSAlert does not respond to %s", selName)
				return
			}
		}
		configureNSAlert(alert, "Confirm Action", "Proceed with render?", "warning", "Proceed", "Cancel")
	})
	if panelErr != nil {
		return panelErr
	}

	return nil
}

func verifyDarwinClipboardImages(r *ipc.Router, pb *darwinClipboardBackend) error {
	call := func(cmd, args string) core.InvokeResponse {
		return r.HandleRaw(context.Background(), []byte(`{"id":"img","cmd":"`+cmd+`","args":`+args+`}`))
	}
	rgbaOfRID := func(rid any) ([]byte, error) {
		resp := call("plugin:image|rgba", fmt.Sprintf(`{"rid":%v}`, rid))
		if !resp.OK {
			return nil, fmt.Errorf("image rgba: %s", resp.Error)
		}
		m, ok := resp.Data.(map[string]string)
		if !ok {
			return nil, fmt.Errorf("image rgba returned %T", resp.Data)
		}
		return base64.StdEncoding.DecodeString(m[ipc.BinaryResponseKey])
	}
	want := []byte{255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 128, 10, 20, 30, 255}
	if resp := call(CmdClipboardWriteImage, `{"image":{"rgba":[255,0,0,255,0,255,0,255,0,0,255,128,10,20,30,255],"width":2,"height":2}}`); !resp.OK {
		return fmt.Errorf("writeImage: %s", resp.Error)
	}
	resp := call(CmdClipboardReadImage, `{}`)
	if !resp.OK {
		return fmt.Errorf("readImage after writeImage: %s", resp.Error)
	}
	got, err := rgbaOfRID(resp.Data)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("pasteboard image round trip = %v, want %v", got, want)
	}

	pngData, err := encodeImagePNG(&Image{RGBA: want, Width: 2, Height: 2})
	if err != nil {
		return err
	}
	objc.DispatchMainSync(func() {
		pb.pasteboardID.Send(objc.Sel("clearContents"))
		pb.pasteboardID.Send(objc.Sel("setData:forType:"), objc.NSData(pngData), objc.NSString(nsPasteboardTypePNG))
	})
	if resp = call(CmdClipboardReadImage, `{}`); !resp.OK {
		return fmt.Errorf("readImage of a PNG-only pasteboard: %s", resp.Error)
	}
	if got, err = rgbaOfRID(resp.Data); err != nil || !bytes.Equal(got, want) {
		return fmt.Errorf("PNG-only pasteboard image = %v (%v), want %v", got, err, want)
	}

	objc.DispatchMainSync(func() {
		pb.pasteboardID.Send(objc.Sel("clearContents"))
		pb.pasteboardID.Send(objc.Sel("setString:forType:"), objc.NSString("text"), objc.NSString(nsPasteboardTypeString))
	})
	if resp = call(CmdClipboardReadImage, `{}`); resp.OK || !strings.Contains(resp.Error, ClipboardContentNotAvailableMessage) {
		return fmt.Errorf("readImage of a text pasteboard = %+v, want %q", resp, ClipboardContentNotAvailableMessage)
	}
	return nil
}
