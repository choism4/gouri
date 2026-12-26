package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type mockDialogBackend struct {
	lastOpenOpts    plugin.OpenDialogOptions
	lastSaveOpts    plugin.SaveDialogOptions
	lastAskOpts     plugin.AskDialogOptions
	lastMessageOpts plugin.MessageDialogOptions
	openPaths       []string
	openOK          bool
	openErr         error
	savePath        string
	saveOK          bool
	saveErr         error
	askResult       bool
	askErr          error
	messageErr      error
}

func (m *mockDialogBackend) Open(_ context.Context, opts plugin.OpenDialogOptions) ([]string, bool, error) {
	m.lastOpenOpts = opts
	return m.openPaths, m.openOK, m.openErr
}

func (m *mockDialogBackend) Save(_ context.Context, opts plugin.SaveDialogOptions) (string, bool, error) {
	m.lastSaveOpts = opts
	return m.savePath, m.saveOK, m.saveErr
}

func (m *mockDialogBackend) Ask(_ context.Context, opts plugin.AskDialogOptions) (bool, error) {
	m.lastAskOpts = opts
	return m.askResult, m.askErr
}

func (m *mockDialogBackend) Message(_ context.Context, opts plugin.MessageDialogOptions) error {
	m.lastMessageOpts = opts
	return m.messageErr
}

type legacyDialogBackend struct{}

func (legacyDialogBackend) Open(_ context.Context, _ plugin.OpenDialogOptions) ([]string, bool, error) {
	return []string{"/tmp/legacy.txt"}, true, nil
}

func (legacyDialogBackend) Save(_ context.Context, _ plugin.SaveDialogOptions) (string, bool, error) {
	return "/tmp/legacy-save.txt", true, nil
}

type mockShellBackend struct {
	lastPath     string
	lastOpenWith string
	calls        int
	err          error
}

func (m *mockShellBackend) Open(_ context.Context, path, openWith string) error {
	m.calls++
	m.lastPath = path
	m.lastOpenWith = openWith
	return m.err
}

type mockProcessBackend struct {
	exitCalls     int
	lastExitCode  int
	relaunchCalls int
	err           error
}

func (m *mockProcessBackend) Exit(_ context.Context, code int) error {
	m.exitCalls++
	m.lastExitCode = code
	return m.err
}

func (m *mockProcessBackend) Relaunch(_ context.Context) error {
	m.relaunchCalls++
	return m.err
}

type mockWindowController struct {
	windows map[string]struct {
		title   string
		visible bool
		url     string
	}
	order          []string
	dragCalls      []string
	toggleMaxCalls []string
	focusCalls     []string
	emitCalls      []struct {
		label   string
		event   string
		payload any
	}
	destroyCalls       []string
	closeListenerState map[string]bool
}

func newMockWindowController(labels ...string) *mockWindowController {
	m := &mockWindowController{
		windows: make(map[string]struct {
			title   string
			visible bool
			url     string
		}),
	}
	for _, l := range labels {
		m.windows[l] = struct {
			title   string
			visible bool
			url     string
		}{title: l, visible: false}
		m.order = append(m.order, l)
	}
	return m
}

func (m *mockWindowController) WindowExists(label string) bool {
	_, ok := m.windows[label]
	return ok
}

func (m *mockWindowController) ListWindows() []string {
	out := make([]string, 0, len(m.order))
	for _, l := range m.order {
		if _, ok := m.windows[l]; ok {
			out = append(out, l)
		}
	}
	return out
}

func (m *mockWindowController) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	if _, ok := m.windows[opts.Label]; ok {
		return nil, errors.New("window already exists")
	}
	m.windows[opts.Label] = struct {
		title   string
		visible bool
		url     string
	}{title: opts.Title, visible: opts.IsVisible(), url: opts.URL}
	m.order = append(m.order, opts.Label)
	return nil, nil
}

func (m *mockWindowController) SetWindowTitle(label, title string) error {
	w, ok := m.windows[label]
	if !ok {
		return errors.New("window not found")
	}
	w.title = title
	m.windows[label] = w
	return nil
}

func (m *mockWindowController) ShowWindow(label string) error {
	w, ok := m.windows[label]
	if !ok {
		return errors.New("window not found")
	}
	w.visible = true
	m.windows[label] = w
	return nil
}

func (m *mockWindowController) HideWindow(label string) error {
	w, ok := m.windows[label]
	if !ok {
		return errors.New("window not found")
	}
	w.visible = false
	m.windows[label] = w
	return nil
}

func (m *mockWindowController) FocusWindow(label string) error {
	w, ok := m.windows[label]
	if !ok {
		return errors.New("window not found")
	}
	w.visible = true
	m.windows[label] = w
	m.focusCalls = append(m.focusCalls, label)
	return nil
}

func (m *mockWindowController) IsWindowVisible(label string) (bool, error) {
	w, ok := m.windows[label]
	if !ok {
		return false, errors.New("window not found")
	}
	return w.visible, nil
}

func (m *mockWindowController) CloseWindow(label string) error {
	if _, ok := m.windows[label]; !ok {
		return errors.New("window not found")
	}
	delete(m.windows, label)
	return nil
}

func (m *mockWindowController) DestroyWindow(label string) error {
	if _, ok := m.windows[label]; !ok {
		return errors.New("window not found")
	}
	m.destroyCalls = append(m.destroyCalls, label)
	delete(m.windows, label)
	return nil
}

func (m *mockWindowController) SetCloseRequestedListener(label string, active bool) error {
	if _, ok := m.windows[label]; !ok {
		return errors.New("window not found")
	}
	if m.closeListenerState == nil {
		m.closeListenerState = make(map[string]bool)
	}
	m.closeListenerState[label] = active
	return nil
}

func (m *mockWindowController) StartDragging(label string) error {
	if _, ok := m.windows[label]; !ok {
		return errors.New("window not found")
	}
	m.dragCalls = append(m.dragCalls, label)
	return nil
}

func (m *mockWindowController) ToggleMaximize(label string) error {
	if _, ok := m.windows[label]; !ok {
		return errors.New("window not found")
	}
	m.toggleMaxCalls = append(m.toggleMaxCalls, label)
	return nil
}

func (m *mockWindowController) EmitTo(label, event string, payload any) error {
	if label != "" && label != "*" {
		if _, ok := m.windows[label]; !ok {
			return errors.New("window not found")
		}
	}
	m.emitCalls = append(m.emitCalls, struct {
		label   string
		event   string
		payload any
	}{label: label, event: event, payload: payload})
	return nil
}

type mockClipboardBackend struct {
	text string
	err  error
}

func (m *mockClipboardBackend) WriteText(_ context.Context, text string) error {
	if m.err != nil {
		return m.err
	}
	m.text = text
	return nil
}

func (m *mockClipboardBackend) ReadText(_ context.Context) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	return m.text, nil
}

type mockApp struct {
	handlers map[string]core.InvokeHandler
}

func newMockApp() *mockApp {
	return &mockApp{handlers: make(map[string]core.InvokeHandler)}
}

func (a *mockApp) Configure(core.Config) error                          { return nil }
func (a *mockApp) Bind(cmd string, h core.InvokeHandler)                { a.handlers[cmd] = h }
func (a *mockApp) BindStruct(any) error                                 { return nil }
func (a *mockApp) Emit(string, any) error                               { return nil }
func (a *mockApp) CreateWindow(core.WindowOptions) (core.Window, error) { return nil, nil }
func (a *mockApp) Run() error                                           { return nil }
func (a *mockApp) Quit()                                                {}

func TestRegisterAllAndRegisterAllOnRouter(t *testing.T) {
	app := newMockApp()
	if err := plugin.RegisterAll(app); err != nil {
		t.Fatalf("RegisterAll(app) error: %v", err)
	}
	wantCmds := []string{
		plugin.CmdDialogOpen,
		plugin.CmdDialogSave,
		plugin.CmdDialogAsk,
		plugin.CmdDialogConfirm,
		plugin.CmdDialogMessage,
		plugin.CmdClipboardWriteText,
		plugin.CmdClipboardReadText,
		plugin.CmdFSReadTextFile,
		plugin.CmdFSWriteTextFile,
		plugin.CmdFSExists,
		plugin.CmdShellOpen,
		plugin.CmdOpenerOpenURL,
		plugin.CmdOpenerOpenPath,
		plugin.CmdOpenerRevealItemInDir,
		plugin.CmdProcessExit,
		plugin.CmdProcessRelaunch,
		plugin.CmdAppVersion,
		plugin.CmdAppName,
		plugin.CmdPathHomeDir,
		plugin.CmdPathTempDir,
		plugin.CmdPathVideoDir,
		plugin.CmdPathAppDataDir,
		plugin.CmdPathAppConfigDir,
		plugin.CmdPathAppCacheDir,
		plugin.CmdPathResolveResource,
		plugin.CmdWindowExists,
		plugin.CmdWindowList,
		plugin.CmdWindowGetAllWindows,
		plugin.CmdWindowCreate,
		plugin.CmdWindowSetTitle,
		plugin.CmdWindowShow,
		plugin.CmdWindowHide,
		plugin.CmdWindowSetFocus,
		plugin.CmdWindowIsVisible,
		plugin.CmdWindowClose,
		plugin.CmdWindowDestroy,
		plugin.CmdWindowSetCloseListener,
		plugin.CmdWindowStartDragging,
		plugin.CmdWindowToggleMaximize,
		plugin.CmdWindowInternalToggleMaximize,
		plugin.CmdWindowEmitTo,
		plugin.CmdEventEmit,
		plugin.CmdEventEmitTo,
	}
	for _, cmd := range wantCmds {
		if app.handlers[cmd] == nil {
			t.Fatalf("expected command %q to be registered on App", cmd)
		}
	}

	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r); err != nil {
		t.Fatalf("RegisterAllOnRouter(r) error: %v", err)
	}
	for _, cmd := range wantCmds {
		if !r.Has(cmd) {
			t.Fatalf("expected command %q to be registered on Router", cmd)
		}
	}

	if err := plugin.RegisterAll(nil); err == nil {
		t.Fatal("expected error for RegisterAll(nil)")
	}
	if err := plugin.RegisterAllOnRouter(nil); err == nil {
		t.Fatal("expected error for RegisterAllOnRouter(nil)")
	}
}

func TestFSPluginOperationsAndScope(t *testing.T) {
	allowedRoot := t.TempDir()
	outsideRoot := t.TempDir()
	siblingRoot := allowedRoot + "-sibling"
	if err := os.MkdirAll(siblingRoot, 0o755); err != nil {
		t.Fatalf("mkdir siblingRoot: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(siblingRoot) })

	r := ipc.NewRouter()
	fsPlugin := plugin.NewFSPlugin(
		plugin.WithFSAllowedDirs(allowedRoot),
		plugin.WithFSBaseDirResolver(func(dir plugin.BaseDirectory) (string, error) {
			if dir == plugin.BaseDirAppData {
				return allowedRoot, nil
			}
			return "", errors.New("unknown baseDir")
		}),
	)
	if err := plugin.RegisterOnRouter(r, fsPlugin); err != nil {
		t.Fatalf("RegisterOnRouter(fsPlugin) error: %v", err)
	}

	targetFile := filepath.Join(allowedRoot, "notes.txt")

	t.Run("exists returns false before creation", func(t *testing.T) {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "fs_1",
			Cmd:  plugin.CmdFSExists,
			Args: mustJSON(t, map[string]any{"path": targetFile}),
		})
		if !resp.OK || resp.Data != false {
			t.Fatalf("exists = %+v, want OK=true Data=false", resp)
		}
	})

	t.Run("writeTextFile and readTextFile roundtrip", func(t *testing.T) {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "fs_2",
			Cmd:  plugin.CmdFSWriteTextFile,
			Args: mustJSON(t, map[string]any{"path": targetFile, "contents": "hello Gouri 🌍\n"}),
		})
		if !resp.OK {
			t.Fatalf("writeTextFile failed: %+v", resp)
		}

		respExists := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "fs_3",
			Cmd:  plugin.CmdFSExists,
			Args: mustJSON(t, map[string]any{"path": targetFile}),
		})
		if !respExists.OK || respExists.Data != true {
			t.Fatalf("exists after write = %+v, want true", respExists)
		}

		respRead := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "fs_4",
			Cmd:  plugin.CmdFSReadTextFile,
			Args: mustJSON(t, map[string]any{"path": targetFile}),
		})
		if !respRead.OK || respRead.Data != "hello Gouri 🌍\n" {
			t.Fatalf("readTextFile = %+v", respRead)
		}

		// Raw string payload variant for readTextFile.
		respRawRead := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "fs_4b",
			Cmd:  plugin.CmdFSReadTextFile,
			Args: mustJSON(t, targetFile),
		})
		if !respRawRead.OK || respRawRead.Data != "hello Gouri 🌍\n" {
			t.Fatalf("readTextFile raw string = %+v", respRawRead)
		}
	})

	t.Run("writeTextFile append and baseDir support", func(t *testing.T) {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:  "fs_5",
			Cmd: plugin.CmdFSWriteTextFile,
			Args: mustJSON(t, map[string]any{
				"path":     "notes.txt",
				"contents": "line2",
				"baseDir":  plugin.BaseDirAppData,
				"append":   true,
			}),
		})
		if !resp.OK {
			t.Fatalf("append writeTextFile failed: %+v", resp)
		}

		respRead := r.Handle(context.Background(), core.InvokeRequest{
			ID:  "fs_6",
			Cmd: plugin.CmdFSReadTextFile,
			Args: mustJSON(t, map[string]any{
				"path":    "notes.txt",
				"baseDir": plugin.BaseDirAppData,
			}),
		})
		if !respRead.OK || respRead.Data != "hello Gouri 🌍\nline2" {
			t.Fatalf("readTextFile after append = %+v", respRead)
		}
	})

	t.Run("missing file returns ERR_NOT_FOUND", func(t *testing.T) {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "fs_7",
			Cmd:  plugin.CmdFSReadTextFile,
			Args: mustJSON(t, map[string]any{"path": filepath.Join(allowedRoot, "missing.txt")}),
		})
		if resp.OK || !strings.HasPrefix(resp.Error, plugin.ErrCodeNotFound+":") {
			t.Fatalf("expected ERR_NOT_FOUND, got %+v", resp)
		}
	})

	t.Run("scope blocks parent traversal, sibling prefix, outside path, and symlink escape", func(t *testing.T) {
		outsideFile := filepath.Join(outsideRoot, "secret.txt")
		if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o644); err != nil {
			t.Fatalf("write outsideFile: %v", err)
		}
		siblingFile := filepath.Join(siblingRoot, "sibling.txt")
		if err := os.WriteFile(siblingFile, []byte("sibling"), 0o644); err != nil {
			t.Fatalf("write siblingFile: %v", err)
		}

		traversalPath := filepath.Join(allowedRoot, "..", filepath.Base(outsideRoot), "secret.txt")
		symlinkEscape := filepath.Join(allowedRoot, "escape-link")
		if err := os.Symlink(outsideRoot, symlinkEscape); err != nil {
			t.Fatalf("symlink: %v", err)
		}

		blockedPaths := []string{
			outsideFile,
			siblingFile,
			traversalPath,
			filepath.Join(symlinkEscape, "secret.txt"),
		}
		for _, p := range blockedPaths {
			for _, cmd := range []string{plugin.CmdFSReadTextFile, plugin.CmdFSExists} {
				resp := r.Handle(context.Background(), core.InvokeRequest{
					ID:   "fs_block",
					Cmd:  cmd,
					Args: mustJSON(t, map[string]any{"path": p}),
				})
				if resp.OK || !strings.HasPrefix(resp.Error, plugin.ErrCodePermissionDenied+":") {
					t.Fatalf("%s(%q) expected ERR_PERMISSION_DENIED, got %+v", cmd, p, resp)
				}
			}

			respW := r.Handle(context.Background(), core.InvokeRequest{
				ID:   "fs_block_w",
				Cmd:  plugin.CmdFSWriteTextFile,
				Args: mustJSON(t, map[string]any{"path": p, "contents": "evil"}),
			})
			if respW.OK || !strings.HasPrefix(respW.Error, plugin.ErrCodePermissionDenied+":") {
				t.Fatalf("writeTextFile(%q) expected ERR_PERMISSION_DENIED, got %+v", p, respW)
			}
		}
	})

	t.Run("invalid arguments return ERR_INVALID_ARGS", func(t *testing.T) {
		badRequests := []core.InvokeRequest{
			{ID: "bad1", Cmd: plugin.CmdFSReadTextFile, Args: json.RawMessage(`{}`)},
			{ID: "bad2", Cmd: plugin.CmdFSWriteTextFile, Args: json.RawMessage(`{"path":"a.txt"}`)},
			{ID: "bad3", Cmd: plugin.CmdFSExists, Args: json.RawMessage(`null`)},
		}
		for _, req := range badRequests {
			resp := r.Handle(context.Background(), req)
			if resp.OK || !strings.HasPrefix(resp.Error, plugin.ErrCodeInvalidArgs+":") {
				t.Fatalf("req %s expected ERR_INVALID_ARGS, got %+v", req.ID, resp)
			}
		}
	})
}

func TestClipboardPluginIPC(t *testing.T) {
	backend := &mockClipboardBackend{}
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithClipboardBackend(backend)); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "cb_1",
		Cmd:  plugin.CmdClipboardWriteText,
		Args: json.RawMessage(`{"text":"hello clipboard"}`),
	})
	if !resp.OK || backend.text != "hello clipboard" {
		t.Fatalf("writeText object payload failed: resp=%+v backend=%q", resp, backend.text)
	}

	respRead := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "cb_2",
		Cmd:  plugin.CmdClipboardReadText,
		Args: json.RawMessage(`{}`),
	})
	if !respRead.OK || respRead.Data != "hello clipboard" {
		t.Fatalf("readText failed: %+v", respRead)
	}

	// Raw string payload and empty text.
	respRaw := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "cb_3",
		Cmd:  plugin.CmdClipboardWriteText,
		Args: json.RawMessage(`""`),
	})
	if !respRaw.OK || backend.text != "" {
		t.Fatalf("writeText empty string failed: %+v", respRaw)
	}

	// Missing text field must fail deterministically.
	respBad := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "cb_4",
		Cmd:  plugin.CmdClipboardWriteText,
		Args: json.RawMessage(`{}`),
	})
	if respBad.OK || !strings.HasPrefix(respBad.Error, plugin.ErrCodeInvalidArgs+":") {
		t.Fatalf("expected ERR_INVALID_ARGS, got %+v", respBad)
	}
}

func TestDialogPluginIPC(t *testing.T) {
	backend := &mockDialogBackend{}
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithDialogBackend(backend)); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	t.Run("open single file", func(t *testing.T) {
		backend.openPaths = []string{"/tmp/picked.txt"}
		backend.openOK = true
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_1",
			Cmd:  plugin.CmdDialogOpen,
			Args: json.RawMessage(`{"title":"Pick","multiple":false,"directory":false,"filters":[{"name":"Text","extensions":["txt","md"]}]}`),
		})
		if !resp.OK || resp.Data != "/tmp/picked.txt" {
			t.Fatalf("open single = %+v", resp)
		}
		if backend.lastOpenOpts.Title != "Pick" || backend.lastOpenOpts.Multiple || backend.lastOpenOpts.Directory {
			t.Fatalf("unexpected open opts: %+v", backend.lastOpenOpts)
		}
		if len(backend.lastOpenOpts.Filters) != 1 || len(backend.lastOpenOpts.Filters[0].Extensions) != 2 {
			t.Fatalf("unexpected filters: %+v", backend.lastOpenOpts.Filters)
		}
	})

	t.Run("open multiple files", func(t *testing.T) {
		backend.openPaths = []string{"/tmp/a.txt", "/tmp/b.txt"}
		backend.openOK = true
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_2",
			Cmd:  plugin.CmdDialogOpen,
			Args: json.RawMessage(`{"multiple":true}`),
		})
		if !resp.OK {
			t.Fatalf("open multiple failed: %+v", resp)
		}
		got, ok := resp.Data.([]string)
		if !ok || len(got) != 2 || got[0] != "/tmp/a.txt" || got[1] != "/tmp/b.txt" {
			t.Fatalf("open multiple data = %#v", resp.Data)
		}
	})

	t.Run("open directory mode and cancel", func(t *testing.T) {
		backend.openPaths = []string{"/tmp/folder"}
		backend.openOK = true
		respDir := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_3",
			Cmd:  plugin.CmdDialogOpen,
			Args: json.RawMessage(`{"directory":true}`),
		})
		if !respDir.OK || respDir.Data != "/tmp/folder" || !backend.lastOpenOpts.Directory {
			t.Fatalf("open directory = %+v opts=%+v", respDir, backend.lastOpenOpts)
		}

		backend.openPaths = nil
		backend.openOK = false
		respCancel := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_4",
			Cmd:  plugin.CmdDialogOpen,
			Args: json.RawMessage(`{}`),
		})
		if !respCancel.OK || respCancel.Data != nil {
			t.Fatalf("open cancel = %+v, want OK=true Data=nil", respCancel)
		}
	})

	t.Run("save file and cancel", func(t *testing.T) {
		backend.savePath = "/tmp/saved.txt"
		backend.saveOK = true
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_5",
			Cmd:  plugin.CmdDialogSave,
			Args: json.RawMessage(`{"title":"Save As","defaultPath":"out.txt"}`),
		})
		if !resp.OK || resp.Data != "/tmp/saved.txt" || backend.lastSaveOpts.DefaultPath != "out.txt" {
			t.Fatalf("save = %+v opts=%+v", resp, backend.lastSaveOpts)
		}

		backend.savePath = ""
		backend.saveOK = false
		respCancel := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_6",
			Cmd:  plugin.CmdDialogSave,
			Args: nil,
		})
		if !respCancel.OK || respCancel.Data != nil {
			t.Fatalf("save cancel = %+v, want OK=true Data=nil", respCancel)
		}
	})

	t.Run("ask confirm and message alerts", func(t *testing.T) {
		backend.askResult = true
		respAsk := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_ask",
			Cmd:  plugin.CmdDialogAsk,
			Args: json.RawMessage(`{"message":"Delete project?","title":"Confirm","kind":"warning","okLabel":"Delete","cancelLabel":"Keep"}`),
		})
		if !respAsk.OK || respAsk.Data != true {
			t.Fatalf("ask = %+v, want OK=true Data=true", respAsk)
		}
		if backend.lastAskOpts.Message != "Delete project?" || backend.lastAskOpts.Title != "Confirm" ||
			backend.lastAskOpts.Kind != "warning" || backend.lastAskOpts.OKLabel != "Delete" || backend.lastAskOpts.CancelLabel != "Keep" {
			t.Fatalf("unexpected ask opts: %+v", backend.lastAskOpts)
		}

		backend.askResult = false
		respConfirm := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_confirm",
			Cmd:  plugin.CmdDialogConfirm,
			Args: json.RawMessage(`"Proceed?"`),
		})
		if !respConfirm.OK || respConfirm.Data != false || backend.lastAskOpts.Message != "Proceed?" {
			t.Fatalf("confirm = %+v opts=%+v", respConfirm, backend.lastAskOpts)
		}

		respMsg := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_msg",
			Cmd:  plugin.CmdDialogMessage,
			Args: json.RawMessage(`{"message":"Export complete","title":"AcmeApp","kind":"info","okLabel":"Great"}`),
		})
		if !respMsg.OK || respMsg.Data != nil {
			t.Fatalf("message = %+v, want OK=true Data=nil", respMsg)
		}
		if backend.lastMessageOpts.Message != "Export complete" || backend.lastMessageOpts.Title != "AcmeApp" ||
			backend.lastMessageOpts.Kind != "info" || backend.lastMessageOpts.OKLabel != "Great" {
			t.Fatalf("unexpected message opts: %+v", backend.lastMessageOpts)
		}

		respBad := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "dlg_bad",
			Cmd:  plugin.CmdDialogAsk,
			Args: json.RawMessage(`{invalid`),
		})
		if respBad.OK || !strings.HasPrefix(respBad.Error, plugin.ErrCodeInvalidArgs+":") {
			t.Fatalf("expected ERR_INVALID_ARGS, got %+v", respBad)
		}
	})

	t.Run("legacy DialogBackend without AlertDialogBackend remains compatible", func(t *testing.T) {
		lr := ipc.NewRouter()
		if err := plugin.RegisterAllOnRouter(lr, plugin.WithDialogBackend(legacyDialogBackend{})); err != nil {
			t.Fatalf("RegisterAllOnRouter error: %v", err)
		}
		openResp := lr.Handle(context.Background(), core.InvokeRequest{
			ID:  "leg_1",
			Cmd: plugin.CmdDialogOpen,
		})
		if !openResp.OK || openResp.Data != "/tmp/legacy.txt" {
			t.Fatalf("legacy open = %+v", openResp)
		}
		askResp := lr.Handle(context.Background(), core.InvokeRequest{
			ID:   "leg_2",
			Cmd:  plugin.CmdDialogAsk,
			Args: json.RawMessage(`{"message":"hi"}`),
		})
		if askResp.OK || !strings.HasPrefix(askResp.Error, plugin.ErrCodeUnsupported+":") {
			t.Fatalf("expected ERR_UNSUPPORTED for legacy backend ask, got %+v", askResp)
		}
	})
}

func TestShellPluginIPC(t *testing.T) {
	backend := &mockShellBackend{}
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithShellBackend(backend)); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	validCases := []struct {
		id       string
		args     json.RawMessage
		wantPath string
		wantWith string
	}{
		{id: "sh_1", args: json.RawMessage(`{"path":"https://example.com/docs"}`), wantPath: "https://example.com/docs"},
		{id: "sh_2", args: json.RawMessage(`{"path":"/tmp/video.mp4","openWith":"QuickTime Player"}`), wantPath: "/tmp/video.mp4", wantWith: "QuickTime Player"},
		{id: "sh_3", args: json.RawMessage(`{"path":"mailto:team@example.com"}`), wantPath: "mailto:team@example.com"},
		{id: "sh_4", args: json.RawMessage(`{"path":"tel:+15551234567"}`), wantPath: "tel:+15551234567"},
	}
	for _, tc := range validCases {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   tc.id,
			Cmd:  plugin.CmdShellOpen,
			Args: tc.args,
		})
		if !resp.OK || resp.Data != nil {
			t.Fatalf("%s failed: %+v", tc.id, resp)
		}
		if backend.lastPath != tc.wantPath || backend.lastOpenWith != tc.wantWith {
			t.Fatalf("%s got (%q, %q), want (%q, %q)", tc.id, backend.lastPath, backend.lastOpenWith, tc.wantPath, tc.wantWith)
		}
	}

	badPayloads := []string{
		``,
		`null`,
		`{}`,
		`{"path":"   "}`,
		`{"path":"-a"}`,
		`{"path":"https://example.com","openWith":"-e"}`,
		`{"path":"https://example.com\nopen"}`,
		`{"path":"javascript:alert(1)"}`,
		`{"path":"data:text/html,<h1>x</h1>"}`,
		`{"path":"vbscript:msgbox(1)"}`,
		`{"path":"https://"}`,
		`{"path":"mailto:"}`,
		`"file:///tmp/notes.txt"`,
	}
	for i, raw := range badPayloads {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "sh_bad",
			Cmd:  plugin.CmdShellOpen,
			Args: json.RawMessage(raw),
		})
		if resp.OK || !strings.HasPrefix(resp.Error, plugin.ErrCodeInvalidArgs+":") {
			t.Fatalf("case %d (%s) expected ERR_INVALID_ARGS, got %+v", i, raw, resp)
		}
	}
}

func TestProcessPluginIPC(t *testing.T) {
	backend := &mockProcessBackend{}
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithProcessBackend(backend)); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	respExitDefault := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "proc_1",
		Cmd:  plugin.CmdProcessExit,
		Args: json.RawMessage(`{}`),
	})
	if !respExitDefault.OK || backend.exitCalls != 1 || backend.lastExitCode != 0 {
		t.Fatalf("default exit failed: %+v backend=%+v", respExitDefault, backend)
	}

	respExitCode := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "proc_2",
		Cmd:  plugin.CmdProcessExit,
		Args: json.RawMessage(`{"code":42}`),
	})
	if !respExitCode.OK || backend.exitCalls != 2 || backend.lastExitCode != 42 {
		t.Fatalf("exit(42) failed: %+v backend=%+v", respExitCode, backend)
	}

	respRelaunch := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "proc_3",
		Cmd:  plugin.CmdProcessRelaunch,
		Args: json.RawMessage(`{}`),
	})
	if !respRelaunch.OK || backend.relaunchCalls != 1 {
		t.Fatalf("relaunch failed: %+v backend=%+v", respRelaunch, backend)
	}

	respBad := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "proc_bad",
		Cmd:  plugin.CmdProcessExit,
		Args: json.RawMessage(`"not-an-object"`),
	})
	if respBad.OK || !strings.HasPrefix(respBad.Error, plugin.ErrCodeInvalidArgs+":") {
		t.Fatalf("expected ERR_INVALID_ARGS, got %+v", respBad)
	}
}

func TestAppPluginIPC(t *testing.T) {
	t.Run("default fallbacks", func(t *testing.T) {
		r := ipc.NewRouter()
		if err := plugin.RegisterAllOnRouter(r); err != nil {
			t.Fatalf("RegisterAllOnRouter error: %v", err)
		}
		vResp := r.Handle(context.Background(), core.InvokeRequest{ID: "app_1", Cmd: plugin.CmdAppVersion})
		if !vResp.OK || vResp.Data != core.DefaultVersion {
			t.Fatalf("default version = %+v, want %q", vResp, core.DefaultVersion)
		}
		nResp := r.Handle(context.Background(), core.InvokeRequest{ID: "app_2", Cmd: plugin.CmdAppName})
		if !nResp.OK || nResp.Data != "Gouri" {
			t.Fatalf("default name = %+v, want Gouri", nResp)
		}
	})

	t.Run("configured app metadata", func(t *testing.T) {
		r := ipc.NewRouter()
		cfg := core.Config{
			ProductName: "AcmeApp",
			Version:     "0.109.0",
			Identifier:  "com.example.acme",
		}
		if err := plugin.RegisterAllOnRouter(r, plugin.WithAppConfig(cfg)); err != nil {
			t.Fatalf("RegisterAllOnRouter error: %v", err)
		}
		vResp := r.Handle(context.Background(), core.InvokeRequest{ID: "app_3", Cmd: plugin.CmdAppVersion})
		if !vResp.OK || vResp.Data != "0.109.0" {
			t.Fatalf("version = %+v, want 0.109.0", vResp)
		}
		nResp := r.Handle(context.Background(), core.InvokeRequest{ID: "app_4", Cmd: plugin.CmdAppName})
		if !nResp.OK || nResp.Data != "AcmeApp" {
			t.Fatalf("name = %+v, want AcmeApp", nResp)
		}
	})
}

func TestPathPluginIPC(t *testing.T) {
	resDir := t.TempDir()
	r := ipc.NewRouter()
	cfg := core.Config{
		ProductName: "AcmeApp",
		Version:     "0.109.0",
		Identifier:  "com.example.acme",
	}
	if err := plugin.RegisterAllOnRouter(r,
		plugin.WithAppConfig(cfg),
		plugin.WithResourceDir(resDir),
	); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	homeResp := r.Handle(context.Background(), core.InvokeRequest{ID: "p_home", Cmd: plugin.CmdPathHomeDir})
	wantHome, _ := os.UserHomeDir()
	if !homeResp.OK || homeResp.Data != wantHome {
		t.Fatalf("home_dir = %+v, want %q", homeResp, wantHome)
	}

	tempResp := r.Handle(context.Background(), core.InvokeRequest{ID: "p_temp", Cmd: plugin.CmdPathTempDir})
	if !tempResp.OK || tempResp.Data != os.TempDir() {
		t.Fatalf("temp_dir = %+v, want %q", tempResp, os.TempDir())
	}

	videoResp := r.Handle(context.Background(), core.InvokeRequest{ID: "p_video", Cmd: plugin.CmdPathVideoDir})
	wantVideoSub := "Videos"
	if runtime.GOOS == "darwin" {
		wantVideoSub = "Movies"
	}
	wantVideo := filepath.Join(wantHome, wantVideoSub)
	if !videoResp.OK || videoResp.Data != wantVideo {
		t.Fatalf("video_dir = %+v, want %q", videoResp, wantVideo)
	}

	wantConfigBase, _ := os.UserConfigDir()
	wantCacheBase, _ := os.UserCacheDir()
	appDataResp := r.Handle(context.Background(), core.InvokeRequest{ID: "p_data", Cmd: plugin.CmdPathAppDataDir})
	if !appDataResp.OK || appDataResp.Data != filepath.Join(wantConfigBase, "com.example.acme") {
		t.Fatalf("app_data_dir = %+v", appDataResp)
	}
	appCfgResp := r.Handle(context.Background(), core.InvokeRequest{ID: "p_cfg", Cmd: plugin.CmdPathAppConfigDir})
	if !appCfgResp.OK || appCfgResp.Data != filepath.Join(wantConfigBase, "com.example.acme") {
		t.Fatalf("app_config_dir = %+v", appCfgResp)
	}
	appCacheResp := r.Handle(context.Background(), core.InvokeRequest{ID: "p_cache", Cmd: plugin.CmdPathAppCacheDir})
	if !appCacheResp.OK || appCacheResp.Data != filepath.Join(wantCacheBase, "com.example.acme") {
		t.Fatalf("app_cache_dir = %+v", appCacheResp)
	}

	resResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "p_res",
		Cmd:  plugin.CmdPathResolveResource,
		Args: json.RawMessage(`{"path":"shaders/blit.wgsl"}`),
	})
	if !resResp.OK || resResp.Data != filepath.Join(resDir, "shaders", "blit.wgsl") {
		t.Fatalf("resolve_resource = %+v", resResp)
	}

	resTraversal := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "p_res_bad",
		Cmd:  plugin.CmdPathResolveResource,
		Args: json.RawMessage(`{"path":"../../etc/passwd"}`),
	})
	if resTraversal.OK || !strings.HasPrefix(resTraversal.Error, plugin.ErrCodePermissionDenied+":") {
		t.Fatalf("expected ERR_PERMISSION_DENIED for traversal, got %+v", resTraversal)
	}

	// Verify default macOS bundle Contents/Resources fallback when WithResourceDir is omitted.
	bundleRouter := ipc.NewRouter()
	bundlePathPlugin := plugin.NewPathPlugin(plugin.WithPathGOOS("darwin"), plugin.WithPathExecutableResolver(func() (string, error) {
		return filepath.FromSlash("/Applications/AcmeApp.app/Contents/MacOS/AcmeApp"), nil
	}))
	if err := plugin.RegisterOnRouter(bundleRouter, bundlePathPlugin); err != nil {
		t.Fatalf("RegisterOnRouter(bundlePathPlugin) error: %v", err)
	}
	bundleRes := bundleRouter.Handle(context.Background(), core.InvokeRequest{
		ID:   "p_bundle",
		Cmd:  plugin.CmdPathResolveResource,
		Args: json.RawMessage(`"models/whisper.onnx"`),
	})
	wantBundleRes := filepath.FromSlash("/Applications/AcmeApp.app/Contents/Resources/models/whisper.onnx")
	if !bundleRes.OK || bundleRes.Data != wantBundleRes {
		t.Fatalf("bundle resolve_resource = %+v, want %q", bundleRes, wantBundleRes)
	}

	// On Windows and Linux `gouri build` bundles resources next to the executable (Tauri's
	// Windows resource_dir), so resolve_resource must look there. The same holds on macOS
	// for an executable outside a .app (gouri dev copies resources next to its binary).
	for _, goos := range []string{"windows", "linux", "darwin"} {
		exeRouter := ipc.NewRouter()
		exePathPlugin := plugin.NewPathPlugin(plugin.WithPathGOOS(goos), plugin.WithPathExecutableResolver(func() (string, error) {
			return filepath.FromSlash("/opt/AcmeApp/AcmeApp"), nil
		}))
		if err := plugin.RegisterOnRouter(exeRouter, exePathPlugin); err != nil {
			t.Fatalf("RegisterOnRouter(%s) error: %v", goos, err)
		}
		exeRes := exeRouter.Handle(context.Background(), core.InvokeRequest{
			ID:   "p_exe_" + goos,
			Cmd:  plugin.CmdPathResolveResource,
			Args: json.RawMessage(`"assets/data.json"`),
		})
		wantExeRes := filepath.FromSlash("/opt/AcmeApp/assets/data.json")
		if !exeRes.OK || exeRes.Data != wantExeRes {
			t.Fatalf("%s resolve_resource = %+v, want %q", goos, exeRes, wantExeRes)
		}
	}
}

// An installed .deb or AppImage keeps the executable in <prefix>/bin and the resources in
// <prefix>/lib/<productName>, and Tauri's resource_dir resolves there on Linux. The portable
// folder layout (no such directory) keeps resolving next to the executable.
func TestResolveResourceInstalledLinuxLayout(t *testing.T) {
	prefix := t.TempDir()
	exe := filepath.Join(prefix, "usr", "bin", "acme-app")
	resDir := filepath.Join(prefix, "usr", "lib", "Acme App")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	resolve := func(product string) core.InvokeResponse {
		r := ipc.NewRouter()
		p := plugin.NewPathPlugin(plugin.WithPathGOOS("linux"), plugin.WithPathProductName(product),
			plugin.WithPathExecutableResolver(func() (string, error) { return exe, nil }))
		if err := plugin.RegisterOnRouter(r, p); err != nil {
			t.Fatal(err)
		}
		return r.Handle(context.Background(), core.InvokeRequest{ID: "r", Cmd: plugin.CmdPathResolveResource, Args: json.RawMessage(`"data/a.txt"`)})
	}
	if got := resolve("Acme App"); !got.OK || got.Data != filepath.Join(resDir, "data", "a.txt") {
		t.Fatalf("installed layout resolve_resource = %+v", got)
	}
	if got := resolve("Other App"); !got.OK || got.Data != filepath.Join(prefix, "usr", "bin", "data", "a.txt") {
		t.Fatalf("portable layout resolve_resource = %+v", got)
	}
}

// resolve_directory(Resource) is what @tauri-apps/api's resourceDir() and
// resolveResource(), and the fs and opener Resource base, go through. With the app
// config from RegisterAllOnRouter it must find the installed Linux layout too, using
// the running executable like a packaged app does.
func TestResolveDirectoryResourceInstalledLinuxLayout(t *testing.T) {
	// The resolver looks next to the running executable. The test only needs that
	// path to create <exe>/../lib/<productName>; it never runs the binary, so it takes
	// it from os.Args[0] (the absolute test binary path under go test).
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	exeDir := filepath.Dir(exe)
	if runtime.GOOS == "darwin" && filepath.Base(exeDir) == "MacOS" {
		t.Fatalf("test binary %s is inside a .app; this test needs a plain executable", exe)
	}
	product := "Gouri Resource Layout " + strings.ReplaceAll(filepath.Base(t.TempDir()), string(filepath.Separator), "")
	installed := filepath.Join(filepath.Dir(exeDir), "lib", product)
	if err := os.MkdirAll(installed, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(installed) })

	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithAppConfig(core.Config{ProductName: product, Identifier: "com.example.acme"})); err != nil {
		t.Fatal(err)
	}
	want := exeDir
	if runtime.GOOS == "linux" {
		want = installed // other OSes keep their own layout
	}
	dir := r.Handle(context.Background(), core.InvokeRequest{ID: "d", Cmd: plugin.CmdPathResolveDirectory, Args: json.RawMessage(`{"directory":11,"path":"data/a.txt"}`)})
	if !dir.OK || dir.Data != filepath.Join(want, "data", "a.txt") {
		t.Fatalf("resolve_directory(Resource) = %+v, want %s", dir, filepath.Join(want, "data", "a.txt"))
	}
	res := r.Handle(context.Background(), core.InvokeRequest{ID: "r", Cmd: plugin.CmdPathResolveResource, Args: json.RawMessage(`"data/a.txt"`)})
	if !res.OK || res.Data != dir.Data {
		t.Fatalf("resolve_resource = %+v, resolve_directory(Resource) = %+v; they must agree", res, dir)
	}
}

func TestWindowPluginIPC(t *testing.T) {
	ctrl := newMockWindowController("main", "project-manager")
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithWindowController(ctrl)); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	existsMain := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_1",
		Cmd:  plugin.CmdWindowExists,
		Args: json.RawMessage(`{"label":"main"}`),
	})
	if !existsMain.OK || existsMain.Data != true {
		t.Fatalf("exists(main) = %+v", existsMain)
	}

	existsMissing := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_2",
		Cmd:  plugin.CmdWindowExists,
		Args: json.RawMessage(`{"label":"missing"}`),
	})
	if !existsMissing.OK || existsMissing.Data != false {
		t.Fatalf("exists(missing) = %+v", existsMissing)
	}

	setTitle := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_3",
		Cmd:  plugin.CmdWindowSetTitle,
		Args: json.RawMessage(`{"label":"project-manager","title":"Acme Projects"}`),
	})
	if !setTitle.OK || ctrl.windows["project-manager"].title != "Acme Projects" {
		t.Fatalf("set_title = %+v state=%+v", setTitle, ctrl.windows["project-manager"])
	}

	showResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_4",
		Cmd:  plugin.CmdWindowShow,
		Args: json.RawMessage(`{"label":"project-manager"}`),
	})
	if !showResp.OK || !ctrl.windows["project-manager"].visible {
		t.Fatalf("show = %+v state=%+v", showResp, ctrl.windows["project-manager"])
	}

	hideResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_5",
		Cmd:  plugin.CmdWindowHide,
		Args: json.RawMessage(`{"label":"project-manager"}`),
	})
	if !hideResp.OK || ctrl.windows["project-manager"].visible {
		t.Fatalf("hide = %+v state=%+v", hideResp, ctrl.windows["project-manager"])
	}

	closeResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_6",
		Cmd:  plugin.CmdWindowClose,
		Args: json.RawMessage(`{"label":"project-manager"}`),
	})
	if !closeResp.OK || ctrl.WindowExists("project-manager") {
		t.Fatalf("close = %+v exists=%v", closeResp, ctrl.WindowExists("project-manager"))
	}

	missingResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_7",
		Cmd:  plugin.CmdWindowShow,
		Args: json.RawMessage(`{"label":"project-manager"}`),
	})
	if missingResp.OK || !strings.HasPrefix(missingResp.Error, plugin.ErrCodeNotFound+":") {
		t.Fatalf("expected ERR_NOT_FOUND after close, got %+v", missingResp)
	}

	badTitle := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_8",
		Cmd:  plugin.CmdWindowSetTitle,
		Args: json.RawMessage(`{"label":"main"}`),
	})
	if badTitle.OK || !strings.HasPrefix(badTitle.Error, plugin.ErrCodeInvalidArgs+":") {
		t.Fatalf("expected ERR_INVALID_ARGS for missing title, got %+v", badTitle)
	}

	// Unconfigured controller degrades gracefully on exists and returns ERR_UNSUPPORTED on actions.
	noCtrlRouter := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(noCtrlRouter); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}
	noCtrlExists := noCtrlRouter.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_9",
		Cmd:  plugin.CmdWindowExists,
		Args: json.RawMessage(`{"label":"main"}`),
	})
	if !noCtrlExists.OK || noCtrlExists.Data != false {
		t.Fatalf("unconfigured exists = %+v, want false", noCtrlExists)
	}
	noCtrlShow := noCtrlRouter.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_10",
		Cmd:  plugin.CmdWindowShow,
		Args: json.RawMessage(`{"label":"main"}`),
	})
	if noCtrlShow.OK || !strings.HasPrefix(noCtrlShow.Error, plugin.ErrCodeUnsupported+":") {
		t.Fatalf("unconfigured show expected ERR_UNSUPPORTED, got %+v", noCtrlShow)
	}

	dragResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_11",
		Cmd:  plugin.CmdWindowStartDragging,
		Args: json.RawMessage(`{"label":"main"}`),
	})
	if !dragResp.OK || len(ctrl.dragCalls) != 1 || ctrl.dragCalls[0] != "main" {
		t.Fatalf("start_dragging = %+v calls=%v", dragResp, ctrl.dragCalls)
	}

	toggleResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_12",
		Cmd:  plugin.CmdWindowToggleMaximize,
		Args: json.RawMessage(`{}`),
	})
	if !toggleResp.OK || len(ctrl.toggleMaxCalls) != 1 || ctrl.toggleMaxCalls[0] != "main" {
		t.Fatalf("toggle_maximize = %+v calls=%v", toggleResp, ctrl.toggleMaxCalls)
	}

	// list / get_all_windows
	listResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_13",
		Cmd:  plugin.CmdWindowList,
		Args: json.RawMessage(`{}`),
	})
	gotLabels, ok := listResp.Data.([]string)
	if !listResp.OK || !ok || len(gotLabels) != 1 || gotLabels[0] != "main" {
		t.Fatalf("list = %+v", listResp)
	}

	// create
	createResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:  "w_14",
		Cmd: plugin.CmdWindowCreate,
		Args: json.RawMessage(`{
			"label": "settings",
			"title": "Settings",
			"url": "/settings",
			"width": 600,
			"height": 400,
			"visible": false,
			"resizable": true,
			"titleBarStyle": "Overlay",
			"hiddenTitle": true,
			"transparent": true
		}`),
	})
	if !createResp.OK {
		t.Fatalf("create = %+v", createResp)
	}
	createdMap, ok := createResp.Data.(map[string]string)
	if !ok || createdMap["label"] != "settings" {
		t.Fatalf("create data = %#v", createResp.Data)
	}
	if !ctrl.WindowExists("settings") || ctrl.windows["settings"].url != "/settings" || ctrl.windows["settings"].visible {
		t.Fatalf("created window state unexpected: %+v", ctrl.windows["settings"])
	}

	// duplicate create rejected
	dupCreate := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_15",
		Cmd:  plugin.CmdWindowCreate,
		Args: json.RawMessage(`{"label":"settings"}`),
	})
	if dupCreate.OK || !strings.HasPrefix(dupCreate.Error, plugin.ErrCodeInvalidArgs+":") {
		t.Fatalf("duplicate create expected ERR_INVALID_ARGS, got %+v", dupCreate)
	}

	// is_visible before and after set_focus
	visBefore := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_16",
		Cmd:  plugin.CmdWindowIsVisible,
		Args: json.RawMessage(`{"label":"settings"}`),
	})
	if !visBefore.OK || visBefore.Data != false {
		t.Fatalf("is_visible(settings) before focus = %+v, want false", visBefore)
	}

	focusResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_17",
		Cmd:  plugin.CmdWindowSetFocus,
		Args: json.RawMessage(`{"label":"settings"}`),
	})
	if !focusResp.OK || len(ctrl.focusCalls) != 1 || ctrl.focusCalls[0] != "settings" {
		t.Fatalf("set_focus = %+v calls=%v", focusResp, ctrl.focusCalls)
	}

	visAfter := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_18",
		Cmd:  plugin.CmdWindowIsVisible,
		Args: json.RawMessage(`{"label":"settings"}`),
	})
	if !visAfter.OK || visAfter.Data != true {
		t.Fatalf("is_visible(settings) after focus = %+v, want true", visAfter)
	}

	// emit_to targeted window and broadcast
	emitResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_19",
		Cmd:  plugin.CmdWindowEmitTo,
		Args: json.RawMessage(`{"target":"settings","event":"sync-theme","payload":{"dark":true}}`),
	})
	if !emitResp.OK || len(ctrl.emitCalls) != 1 || ctrl.emitCalls[0].label != "settings" || ctrl.emitCalls[0].event != "sync-theme" {
		t.Fatalf("emit_to = %+v calls=%+v", emitResp, ctrl.emitCalls)
	}

	emitMissingWin := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_20",
		Cmd:  plugin.CmdWindowEmitTo,
		Args: json.RawMessage(`{"label":"ghost","event":"ping"}`),
	})
	if emitMissingWin.OK || !strings.HasPrefix(emitMissingWin.Error, plugin.ErrCodeNotFound+":") {
		t.Fatalf("emit_to missing window expected ERR_NOT_FOUND, got %+v", emitMissingWin)
	}

	emitBadEvent := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "w_21",
		Cmd:  plugin.CmdWindowEmitTo,
		Args: json.RawMessage(`{"target":"main"}`),
	})
	if emitBadEvent.OK || !strings.HasPrefix(emitBadEvent.Error, plugin.ErrCodeInvalidArgs+":") {
		t.Fatalf("emit_to empty event expected ERR_INVALID_ARGS, got %+v", emitBadEvent)
	}
}

// TestTauriCompatWireEndToEnd verifies the exact JSON request/response wire payloads
// produced by js/@gouri-apps/tauri-compat over ipc.Router.HandleRaw + ipc.FormatResolveJS.
func TestTauriCompatWireEndToEnd(t *testing.T) {
	sandbox := t.TempDir()
	dialogBackend := &mockDialogBackend{
		openPaths: []string{filepath.Join(sandbox, "picked.txt")},
		openOK:    true,
		savePath:  filepath.Join(sandbox, "saved.txt"),
		saveOK:    true,
		askResult: true,
	}
	clipboardBackend := &mockClipboardBackend{}
	shellBackend := &mockShellBackend{}
	processBackend := &mockProcessBackend{}
	windowCtrl := newMockWindowController("main")
	appCfg := core.Config{
		ProductName: "AcmeApp",
		Version:     "0.109.0",
		Identifier:  "com.example.acme",
	}

	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if err := plugin.RegisterAllOnRouter(
		r,
		plugin.WithAllowedDirs(sandbox),
		plugin.WithDialogBackend(dialogBackend),
		plugin.WithClipboardBackend(clipboardBackend),
		plugin.WithShellBackend(shellBackend),
		plugin.WithProcessBackend(processBackend),
		plugin.WithAppConfig(appCfg),
		plugin.WithResourceDir(sandbox),
		plugin.WithWindowController(windowCtrl),
	); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	notePath := filepath.Join(sandbox, "notes.txt")
	wireCalls := []struct {
		rawReq   []byte
		wantData any
	}{
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_1", "cmd": "plugin:dialog|open", "args": map[string]any{"multiple": false, "directory": false}}),
			wantData: filepath.Join(sandbox, "picked.txt"),
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_2", "cmd": "plugin:dialog|save", "args": map[string]any{"defaultPath": "out.txt"}}),
			wantData: filepath.Join(sandbox, "saved.txt"),
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_2b", "cmd": "plugin:dialog|ask", "args": map[string]any{"message": "Save changes?"}}),
			wantData: true,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_2c", "cmd": "plugin:dialog|message", "args": map[string]any{"message": "Done"}}),
			wantData: nil,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_3", "cmd": "plugin:clipboard|writeText", "args": map[string]any{"text": "wire-text"}}),
			wantData: nil,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_4", "cmd": "plugin:clipboard|readText", "args": map[string]any{}}),
			wantData: "wire-text",
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_5", "cmd": "plugin:fs|writeTextFile", "args": map[string]any{"path": notePath, "contents": "wire-content"}}),
			wantData: nil,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_6", "cmd": "plugin:fs|exists", "args": map[string]any{"path": notePath}}),
			wantData: true,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_7", "cmd": "plugin:fs|readTextFile", "args": map[string]any{"path": notePath}}),
			wantData: "wire-content",
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_8", "cmd": "plugin:shell|open", "args": map[string]any{"path": "https://example.com"}}),
			wantData: nil,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_9", "cmd": "plugin:app|version", "args": map[string]any{}}),
			wantData: "0.109.0",
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_10", "cmd": "plugin:app|name", "args": map[string]any{}}),
			wantData: "AcmeApp",
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_11", "cmd": "plugin:path|resolve_resource", "args": map[string]any{"path": "notes.txt"}}),
			wantData: notePath,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_12", "cmd": "plugin:window|exists", "args": map[string]any{"label": "main"}}),
			wantData: true,
		},
		{
			rawReq:   mustJSON(t, map[string]any{"id": "req_13", "cmd": "plugin:process|relaunch", "args": map[string]any{}}),
			wantData: nil,
		},
	}

	for _, tc := range wireCalls {
		resp := r.HandleRaw(context.Background(), tc.rawReq)
		if !resp.OK || resp.Error != "" {
			t.Fatalf("HandleRaw(%s) failed: %+v", string(tc.rawReq), resp)
		}
		if resp.Data != tc.wantData {
			t.Fatalf("HandleRaw(%s) data = %#v, want %#v", string(tc.rawReq), resp.Data, tc.wantData)
		}
		js, err := ipc.FormatResolveJS(resp)
		if err != nil {
			t.Fatalf("FormatResolveJS error: %v", err)
		}
		if !strings.HasPrefix(js, "window.__GOURI_INTERNALS__.resolve(") {
			t.Fatalf("unexpected resolve JS: %s", js)
		}
	}
}

func TestFSMkdirReadDirRemoveAndExtraPaths(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "escape.txt")
	if err := os.WriteFile(outside, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if err := plugin.RegisterAllOnRouter(r,
		plugin.WithAllowedDirs(root),
		plugin.WithAppConfig(core.Config{
			ProductName: "FSPathTest",
			Identifier:  "io.github.choism4.gouri.fspath",
			Version:     "0.1.0",
		}),
	); err != nil {
		t.Fatalf("RegisterAllOnRouter failed: %v", err)
	}

	subDir := filepath.Join(root, "a", "b")
	if resp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id": "m1", "cmd": "plugin:fs|mkdir", "args": map[string]any{"path": subDir, "recursive": true},
	})); !resp.OK {
		t.Fatalf("mkdir failed: %s", resp.Error)
	}

	filePath := filepath.Join(subDir, "item.txt")
	if resp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id": "w1", "cmd": "plugin:fs|write_text_file", "args": map[string]any{"path": filePath, "contents": "hello"},
	})); !resp.OK {
		t.Fatalf("write_text_file failed: %s", resp.Error)
	}

	readResp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id": "r1", "cmd": "plugin:fs|read_text_file", "args": map[string]any{"path": filePath},
	}))
	if !readResp.OK || readResp.Data != "hello" {
		t.Fatalf("read_text_file = %+v", readResp)
	}

	dirResp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id": "d1", "cmd": "plugin:fs|readDir", "args": map[string]any{"path": subDir},
	}))
	if !dirResp.OK {
		t.Fatalf("readDir failed: %s", dirResp.Error)
	}
	entries, ok := dirResp.Data.([]plugin.FSDirEntry)
	if !ok || len(entries) != 1 || entries[0].Name != "item.txt" || !entries[0].IsFile {
		t.Fatalf("unexpected readDir entries: %#v", dirResp.Data)
	}

	if resp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id": "rm1", "cmd": "plugin:fs|remove", "args": map[string]any{"path": filePath},
	})); !resp.OK {
		t.Fatalf("remove file failed: %s", resp.Error)
	}
	if resp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id": "rmRoot", "cmd": "plugin:fs|remove", "args": map[string]any{"path": root, "recursive": true},
	})); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodePermissionDenied) {
		t.Fatalf("expected root removal permission denied, got %+v", resp)
	}
	if resp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id": "out", "cmd": "plugin:fs|mkdir", "args": map[string]any{"path": filepath.Join(filepath.Dir(outside), "nope")},
	})); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodePermissionDenied) {
		t.Fatalf("expected outside mkdir permission denied, got %+v", resp)
	}

	for _, cmd := range []string{
		"plugin:path|app_local_data_dir",
		"plugin:path|desktop_dir",
		"plugin:path|document_dir",
		"plugin:path|download_dir",
	} {
		resp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
			"id": cmd, "cmd": cmd, "args": map[string]any{},
		}))
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
		if s, _ := resp.Data.(string); s == "" {
			t.Fatalf("%s returned empty path", cmd)
		}
	}
}

func TestFSPluginCopyFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	fsPlugin := plugin.NewFSPlugin(plugin.WithFSAllowedDirs(dir))
	if err := fsPlugin.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}
	src := filepath.Join(dir, "source.txt")
	dst := filepath.Join(dir, "nested", "copied.txt")
	if err := os.WriteFile(src, []byte("hello copyFile"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	resp := r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id":   "copy-1",
		"cmd":  plugin.CmdFSCopyFile,
		"args": map[string]any{"fromPath": src, "toPath": dst},
	}))
	if !resp.OK {
		t.Fatalf("copyFile failed: %s", resp.Error)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile(dst): %v", err)
	}
	if string(got) != "hello copyFile" {
		t.Fatalf("copied content = %q, want %q", string(got), "hello copyFile")
	}
	outside := filepath.Join(t.TempDir(), "escape.txt")
	resp = r.HandleRaw(context.Background(), mustJSON(t, map[string]any{
		"id":   "copy-denied",
		"cmd":  plugin.CmdFSCopyFile,
		"args": map[string]any{"fromPath": src, "toPath": outside},
	}))
	if resp.OK || !strings.Contains(resp.Error, plugin.ErrCodePermissionDenied) {
		t.Fatalf("expected permission denied for outside copy, got %+v", resp)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}

func routerWithPermission(t *testing.T, permission string) *ipc.Router {
	t.Helper()
	dir := t.TempDir()
	cap := mustJSON(t, map[string]any{
		"identifier": "main", "windows": []string{"main"}, "permissions": []string{permission},
	})
	if err := os.WriteFile(filepath.Join(dir, "main.json"), cap, 0600); err != nil {
		t.Fatal(err)
	}
	pol, err := ipc.ParseTauriCapabilitiesDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := ipc.NewRouter()
	r.SetPolicy(pol)
	return r
}

func TestShellDefaultRestrictsTargets(t *testing.T) {
	b := &mockShellBackend{}
	r := routerWithPermission(t, "shell:default")
	if err := plugin.RegisterAllOnRouter(r, plugin.WithShellBackend(b)); err != nil {
		t.Fatal(err)
	}
	open := func(raw string) core.InvokeResponse {
		return r.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
			ID: "1", Cmd: plugin.CmdShellOpen, Args: json.RawMessage(raw),
		})
	}
	for _, raw := range []string{
		`{"path":"notes.txt"}`,
		`{"path":"file:///tmp/notes.txt"}`,
		`{"path":"https://example.com","openWith":"unlisted-viewer"}`,
		`{"path":"https://example.com","with":"unlisted-viewer"}`,
	} {
		if got := open(raw); got.OK {
			t.Errorf("unexpected permission for %s", raw)
		}
	}
	if b.calls != 0 {
		t.Errorf("backend called %d times", b.calls)
	}
	if got := open(`{"path":"https://example.com","with":"firefox"}`); !got.OK || b.lastOpenWith != "firefox" {
		t.Errorf("open with firefox: %+v, program %q", got, b.lastOpenWith)
	}
	if got := open(`{"path":"https://한국.example/"}`); !got.OK {
		t.Errorf("a host in another script: %+v", got)
	}

	r = routerWithPermission(t, "shell:default")
	if err := plugin.RegisterAllOnRouter(r, plugin.WithShellBackend(b), plugin.WithShellAllowFileScheme(true)); err != nil {
		t.Fatal(err)
	}
	if got := open(`{"path":"file:///tmp/notes.txt"}`); !got.OK {
		t.Errorf("file URL with opt-in: %+v", got)
	}
	if got := open(`{"path":"file:///tmp/notes.txt","openWith":"unlisted-viewer"}`); got.OK {
		t.Error("file URL opt-in allowed an unknown program")
	}
}

func TestOfficialDialogOptionsEnvelope(t *testing.T) {
	b := &mockDialogBackend{openOK: true, openPaths: []string{"a", "b"}, saveOK: true, savePath: "report.txt"}
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithDialogBackend(b)); err != nil {
		t.Fatal(err)
	}
	got := r.Handle(t.Context(), core.InvokeRequest{
		ID: "1", Cmd: plugin.CmdDialogOpen, Args: json.RawMessage(`{"options":{"directory":true,"multiple":true}}`),
	})
	paths, ok := got.Data.([]string)
	if !got.OK || !ok || len(paths) != 2 || !b.lastOpenOpts.Directory {
		t.Errorf("open: %+v, %+v", got, b.lastOpenOpts)
	}
	got = r.Handle(t.Context(), core.InvokeRequest{
		ID: "2", Cmd: plugin.CmdDialogSave,
		Args: json.RawMessage(`{"options":{"defaultPath":"report.txt","title":"Save report","filters":[{"name":"Text","extensions":["txt"]}]}}`),
	})
	opts := b.lastSaveOpts
	if !got.OK || opts.DefaultPath != "report.txt" || opts.Title != "Save report" || len(opts.Filters) != 1 {
		t.Errorf("save: %+v, %+v", got, opts)
	}
}

func TestOfficialProcessRestart(t *testing.T) {
	b := &mockProcessBackend{}
	r := routerWithPermission(t, "process:allow-restart")
	if err := plugin.RegisterAllOnRouter(r, plugin.WithProcessBackend(b)); err != nil {
		t.Fatal(err)
	}
	got := r.HandleWithOrigin(t.Context(), "main", "gouri://localhost", core.InvokeRequest{
		ID: "1", Cmd: "plugin:process|restart", Args: json.RawMessage(`{}`),
	})
	if !got.OK || b.relaunchCalls != 1 {
		t.Fatalf("restart: %+v, calls=%d", got, b.relaunchCalls)
	}
}
