// Command app is the Gate 4 real-OS-input harness target: a plain Gouri app
// whose page records every DOM and runtime event it observes and reports it
// over IPC. The Gate 4 driver (e2e/gate4) launches it, steers it through a
// JSON-lines control protocol on stdin, and reads observations from stdout.
//
// Stdout protocol (one JSON object per line):
//
//	{"kind":"obs","label":"main","event":"dnd.drop","data":{...}}   page observation
//	{"kind":"reply","id":7,"ok":true,"data":{...}}                  reply to a stdin command
//	{"kind":"native","event":"menu","data":{...}}                   runtime hook observation
//
// Stdin protocol: {"id":7,"op":"locate","label":"main","args":{"selector":"#x"}}.
// Ops are documented in handleCommand.
package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

//go:embed all:dist
var embeddedDist embed.FS

//go:embed gouri.conf.json
var embeddedConfig []byte

// MenuAccelID is the custom menu item the driver triggers through its accelerator.
const MenuAccelID = "gate4-accel"

// SampleSeconds is the duration of the generated PCM sample served over the custom scheme.
const SampleSeconds = 60

type harness struct {
	app    core.App
	logger *slog.Logger

	outMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[int64]chan json.RawMessage

	plugins pluginFixtures
}

func (h *harness) write(v any) {
	if m, ok := v.(map[string]any); ok {
		if _, has := m["ts"]; !has {
			m["ts"] = time.Now().Format("15:04:05.000")
		}
	}
	line, err := json.Marshal(v)
	if err != nil {
		h.logger.Error("marshal_output_failed", "error", err.Error())
		return
	}
	h.outMu.Lock()
	defer h.outMu.Unlock()
	_, _ = os.Stdout.Write(append(line, '\n'))
}

func (h *harness) native(event string, data any) {
	h.write(map[string]any{"kind": "native", "event": event, "data": data})
}

type command struct {
	ID    int64           `json:"id"`
	Op    string          `json:"op"`
	Label string          `json:"label"`
	Args  json.RawMessage `json:"args"`
}

type metrics interface {
	WindowInnerPosition(label string) (int, int, error)
	WindowInnerSize(label string) (int, int, error)
	WindowOuterPosition(label string) (int, int, error)
	WindowOuterSize(label string) (int, int, error)
	WindowScaleFactor(label string) (float64, error)
}

type stateCtl interface {
	MinimizeWindow(label string) error
	UnminimizeWindow(label string) error
	IsWindowMinimized(label string) (bool, error)
	IsWindowFullscreen(label string) (bool, error)
	SetWindowFullscreen(label string, fullscreen bool) error
	IsWindowFocused(label string) (bool, error)
	IsWindowMaximized(label string) (bool, error)
	FocusWindow(label string) error
	ListWindows() []string
}

type emitter interface {
	EmitTo(label string, event string, payload any) error
}

// pageCall forwards op to the page in window label and waits for its reply.
func (h *harness) pageCall(id int64, label, op string, args json.RawMessage) (json.RawMessage, error) {
	em, ok := h.app.(emitter)
	if !ok {
		return nil, errors.New("runtime does not implement EmitTo")
	}
	ch := make(chan json.RawMessage, 1)
	h.pendingMu.Lock()
	h.pending[id] = ch
	h.pendingMu.Unlock()
	defer func() {
		h.pendingMu.Lock()
		delete(h.pending, id)
		h.pendingMu.Unlock()
	}()
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if err := em.EmitTo(label, "gate4:cmd", map[string]any{"id": id, "op": op, "args": args}); err != nil {
		return nil, fmt.Errorf("emit gate4:cmd to %q: %w", label, err)
	}
	select {
	case data := <-ch:
		return data, nil
	case <-time.After(10 * time.Second):
		return nil, fmt.Errorf("page %q did not answer op %q within 10s", label, op)
	}
}

// handleCommand executes one driver command. Ops:
//
//	locate        page rect of args.selector in OS input coordinates
//	content-rect  the part of the window that the page fills, in OS input coordinates
//	view-rect     the content view; on macOS it reaches under the title bar
//	page        forwards args.op/args.args to the page command handler
//	geometry    native inner/outer position and size, scale, window state flags
//	minimize / unminimize / focus / fullscreen(args.on)  native window state control
//	windows     open window labels
//	set-position / set-size  runtime SetWindowPosition / SetWindowSize with args.x,y / args.w,h
//	set-title    runtime SetWindowTitle with args.title (native, not through the page)
//	open-window  a further window on the main page: args.label, args.dragDropEnabled
//	tray-create(args.showMenuOnLeftClick) / tray-rect / tray-set-left-menu(args.on) /
//	tray-prepend(args.id,text) / tray-check-state / shortcut-register / shortcut-unregister(args.shortcut)
//	                                         tray and global-shortcut fixtures (plugins.go)
func (h *harness) handleCommand(cmd command) (any, error) {
	label := cmd.Label
	if label == "" {
		label = "main"
	}
	switch cmd.Op {
	case "locate":
		return h.locate(cmd.ID, label, cmd.Args)
	case "page":
		var a struct {
			Op   string          `json:"op"`
			Args json.RawMessage `json:"args"`
		}
		if err := json.Unmarshal(cmd.Args, &a); err != nil {
			return nil, err
		}
		return h.pageCall(cmd.ID, label, a.Op, a.Args)
	case "geometry":
		return h.geometry(label)
	case "file-chooser-ready":
		return fileChooserReady()
	case "probe-state":
		return probeState()
	case "content-rect":
		return rectReply(h.contentRect(label))
	case "view-rect":
		return rectReply(h.viewRect(label))
	case "close-button":
		x, y, err := h.closeButton(label)
		if err != nil {
			return nil, err
		}
		return map[string]float64{"x": x, "y": y}, nil
	case "minimize":
		return nil, h.state().MinimizeWindow(label)
	case "unminimize":
		return nil, h.state().UnminimizeWindow(label)
	case "focus":
		return nil, h.state().FocusWindow(label)
	case "fullscreen":
		var a struct {
			On bool `json:"on"`
		}
		if err := json.Unmarshal(cmd.Args, &a); err != nil {
			return nil, err
		}
		return nil, h.state().SetWindowFullscreen(label, a.On)
	case "windows":
		return h.state().ListWindows(), nil
	case "set-position", "set-size":
		var a struct {
			X, Y, W, H int
		}
		if err := json.Unmarshal(cmd.Args, &a); err != nil {
			return nil, err
		}
		g, ok := h.app.(interface {
			SetWindowPosition(label string, x, y int) error
			SetWindowSize(label string, w, h int) error
		})
		if !ok {
			return nil, errors.New("runtime does not implement window geometry control")
		}
		if cmd.Op == "set-position" {
			return nil, g.SetWindowPosition(label, a.X, a.Y)
		}
		return nil, g.SetWindowSize(label, a.W, a.H)
	case "set-title":
		var a struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(cmd.Args, &a); err != nil {
			return nil, err
		}
		t, ok := h.app.(interface {
			SetWindowTitle(label, title string) error
		})
		if !ok {
			return nil, errors.New("runtime does not implement SetWindowTitle")
		}
		return nil, t.SetWindowTitle(label, a.Title)
	case "open-window":
		var a struct {
			Label           string `json:"label"`
			DragDropEnabled bool   `json:"dragDropEnabled"`
		}
		if err := json.Unmarshal(cmd.Args, &a); err != nil {
			return nil, err
		}
		if a.Label == "" {
			return nil, errors.New("open-window: label is required")
		}
		opts := core.WindowOptions{
			Label: a.Label, Title: "Gate4 " + a.Label, URL: "index.html",
			Width: 900, Height: 640, Resizable: true,
		}
		if err := setDragDropEnabled(&opts, a.DragDropEnabled); err != nil {
			return nil, err
		}
		_, err := h.app.CreateWindow(opts)
		return nil, err
	case "quit":
		h.native("quit-requested", map[string]any{"ts": time.Now().Format("15:04:05.000")})
		go func() {
			time.Sleep(50 * time.Millisecond)
			h.native("calling-quit", map[string]any{"ts": time.Now().Format("15:04:05.000")})
			h.app.Quit()
		}()
		return nil, nil
	default:
		if out, ok, err := h.pluginOp(cmd.Op, cmd.Args); ok {
			return out, err
		}
		return nil, fmt.Errorf("unknown op %q", cmd.Op)
	}
}

func (h *harness) state() stateCtl {
	s, ok := h.app.(stateCtl)
	if !ok {
		panic("runtime app does not implement window state control")
	}
	return s
}

func (h *harness) geometry(label string) (any, error) {
	m, ok := h.app.(metrics)
	if !ok {
		return nil, errors.New("runtime does not implement window metrics")
	}
	ix, iy, err := m.WindowInnerPosition(label)
	if err != nil {
		return nil, err
	}
	iw, ih, err := m.WindowInnerSize(label)
	if err != nil {
		return nil, err
	}
	ox, oy, err := m.WindowOuterPosition(label)
	if err != nil {
		return nil, err
	}
	ow, oh, err := m.WindowOuterSize(label)
	if err != nil {
		return nil, err
	}
	scale, err := m.WindowScaleFactor(label)
	if err != nil {
		return nil, err
	}
	s := h.state()
	minimized, err := s.IsWindowMinimized(label)
	if err != nil {
		return nil, err
	}
	fullscreen, err := s.IsWindowFullscreen(label)
	if err != nil {
		return nil, err
	}
	focused, err := s.IsWindowFocused(label)
	if err != nil {
		return nil, err
	}
	maximized, err := s.IsWindowMaximized(label)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"innerX": ix, "innerY": iy, "innerW": iw, "innerH": ih,
		"outerX": ox, "outerY": oy, "outerW": ow, "outerH": oh,
		"scale": scale, "minimized": minimized, "fullscreen": fullscreen,
		"focused": focused, "maximized": maximized,
	}, nil
}

// locate converts a page element's viewport rect into the OS input
// coordinate space (macOS: Quartz points; Windows/X11: physical pixels).
func (h *harness) locate(id int64, label string, args json.RawMessage) (any, error) {
	raw, err := h.pageCall(id, label, "rect", args)
	if err != nil {
		return nil, err
	}
	var rect struct {
		Found  bool    `json:"found"`
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		W      float64 `json:"w"`
		H      float64 `json:"h"`
		InnerW float64 `json:"innerW"`
	}
	if err := json.Unmarshal(raw, &rect); err != nil {
		return nil, err
	}
	if !rect.Found {
		return nil, fmt.Errorf("selector not found in %q: %s", label, string(args))
	}
	cx, cy, cw, _, err := h.contentRect(label)
	if err != nil {
		return nil, err
	}
	if rect.InnerW <= 0 || cw <= 0 {
		return nil, fmt.Errorf("degenerate viewport: innerWidth=%v content width=%v", rect.InnerW, cw)
	}
	// CSS px -> input units, including device scale and page zoom.
	f := cw / rect.InnerW
	return map[string]any{
		"css":    map[string]float64{"x": rect.X, "y": rect.Y, "w": rect.W, "h": rect.H},
		"x":      cx + (rect.X+rect.W/2)*f,
		"y":      cy + (rect.Y+rect.H/2)*f,
		"left":   cx + rect.X*f,
		"top":    cy + rect.Y*f,
		"right":  cx + (rect.X+rect.W)*f,
		"bottom": cy + (rect.Y+rect.H)*f,
		"factor": f,
	}, nil
}

func rectReply(x, y, w, hgt float64, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{"x": x, "y": y, "w": w, "h": hgt}, nil
}

func (h *harness) commandLoop() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var cmd command
		if err := json.Unmarshal([]byte(line), &cmd); err != nil {
			h.write(map[string]any{"kind": "reply", "id": -1, "ok": false, "error": "decode: " + err.Error()})
			continue
		}
		go func(cmd command) {
			var (
				data any
				err  error
			)
			func() {
				defer func() {
					if r := recover(); r != nil {
						err = fmt.Errorf("panic: %v", r)
					}
				}()
				data, err = h.handleCommand(cmd)
			}()
			if err != nil {
				h.write(map[string]any{"kind": "reply", "id": cmd.ID, "ok": false, "error": err.Error()})
				return
			}
			h.write(map[string]any{"kind": "reply", "id": cmd.ID, "ok": true, "data": data})
		}(cmd)
	}
	// Driver closed stdin: it is gone, so leave instead of lingering.
	h.app.Quit()
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	workDir := flag.String("workdir", "", "scratch directory for downloads and served files (required)")
	dragDropDisabled := flag.Bool("drag-drop-disabled", false, "open the main window with dragDropEnabled: false")
	withGlobalTauri := flag.Bool("with-global-tauri", false, "set app.withGlobalTauri (window.__TAURI__)")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if *workDir == "" {
		logger.Error("missing_workdir")
		os.Exit(2)
	}
	if err := run(*workDir, *dragDropDisabled, *withGlobalTauri, logger); err != nil {
		logger.Error("gate4_app_failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(workDir string, dragDropDisabled, withGlobalTauri bool, logger *slog.Logger) error {
	workDir, err := filepath.Abs(workDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(workDir, "downloads"), 0o755); err != nil {
		return err
	}
	samplePath := filepath.Join(workDir, "sample.wav")
	sampleRate, sampleChannels := sampleFormat()
	if err := os.WriteFile(samplePath, generateWAV(SampleSeconds, sampleRate, sampleChannels), 0o644); err != nil {
		return err
	}

	rawConfig := embeddedConfig
	if dragDropDisabled {
		// Set dragDropEnabled through the JSON config, not the Go field, so the
		// app still builds against older pkg/ trees (the v0.4.0 crash check).
		if rawConfig, err = withDragDropDisabled(rawConfig); err != nil {
			return err
		}
	}
	if withGlobalTauri {
		// Through the JSON config, like dragDropEnabled, so the harness still
		// builds against older pkg/ trees.
		if rawConfig, err = withAppKey(rawConfig, "withGlobalTauri", true); err != nil {
			return err
		}
	}
	cfg, err := core.ParseConfig(rawConfig)
	if err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	distFS, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return err
	}
	cfg.Assets = distFS

	h := &harness{logger: logger, pending: make(map[int64]chan json.RawMessage)}

	router := ipc.NewRouter()
	protoRouter, err := protocol.NewFromConfig(cfg, false, ipc.NewBinaryRegistry(), protocol.WithLocalFileRoot(workDir))
	if err != nil {
		return fmt.Errorf("protocol router: %w", err)
	}

	menu := core.DefaultMenu(cfg.ProductName)
	menu = append(menu, core.MenuItem{
		Label: "Harness",
		Submenu: []core.MenuItem{
			{ID: MenuAccelID, Label: "Harness Action", Accelerator: "CmdOrCtrl+Shift+K"},
		},
	})

	opts := []gourirt.AppOption{
		gourirt.WithLogger(logger),
		// The harness calls window commands of every kind. Written with fields
		// that older pkg/ trees know, for the v0.4.0 crash check.
		gourirt.WithIPCPolicy(&ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{
			ID:              "harness",
			Windows:         []string{"*"},
			AllowedOrigins:  []string{"gouri://localhost", "http://gouri.localhost", "https://gouri.localhost"},
			AllowedCommands: []string{"*"},
		}}}),
		gourirt.WithInitScript(ipc.BridgeScript()),
		gourirt.WithMenu(menu),
		gourirt.WithMenuHandler(func(id string) {
			h.native("menu", map[string]any{"id": id})
			if em, ok := h.app.(emitter); ok {
				_ = em.EmitTo("main", "gate4:menu", map[string]any{"id": id})
			}
		}),
		gourirt.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			return ipc.FormatResolveJS(router.HandleRaw(ctx, raw))
		}),
		gourirt.WithProtocolHandler("gouri", func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte) {
			resp := protoRouter.Handle(ctx, method, rawURL, headers, body)
			if strings.Contains(rawURL, "/asset/") {
				rangeHdr := ""
				for k, v := range headers {
					if strings.EqualFold(k, "Range") {
						rangeHdr = v
					}
				}
				h.native("scheme", map[string]any{
					"method": method, "url": rawURL, "range": rangeHdr,
					"status": resp.StatusCode, "bytes": len(resp.Data),
					"contentRange": resp.Headers["Content-Range"],
				})
			}
			return resp.StatusCode, resp.Headers, resp.Data
		}),
		gourirt.WithOnNavigation(func(req core.NavigationRequest) bool {
			h.native("navigation", req)
			// Tauri v2 denies window.open / target=_blank by default (OnNewWindow::Deny).
			return !req.IsNewWindow
		}),
		gourirt.WithOnDownload(func(ev core.DownloadEvent) core.DownloadDecision {
			h.native("download", ev)
			if ev.Kind == core.DownloadRequested {
				name := filepath.Base(ev.SuggestedFilename)
				if name == "" || name == "." || name == string(filepath.Separator) {
					name = "download.bin"
				}
				return core.DownloadDecision{DestinationPath: filepath.Join(workDir, "downloads", name)}
			}
			return core.DownloadDecision{}
		}),
		gourirt.WithOnWindowFocusChanged(func(label string, focused bool) {
			h.native("focus", map[string]any{"label": label, "focused": focused})
		}),
		gourirt.WithOnWebContentProcessTerminate(func(label string) {
			h.native("content-process-terminated", map[string]any{"label": label})
		}),
	}

	app, err := gourirt.NewApp(opts...)
	if err != nil {
		return fmt.Errorf("new app: %w", err)
	}
	h.app = app
	if err := app.Configure(cfg); err != nil {
		return fmt.Errorf("configure: %w", err)
	}

	windowController, _ := app.(plugin.WindowController)
	eventEmitter, _ := app.(plugin.EventEmitter)
	if err := plugin.RegisterAllOnRouter(router,
		plugin.WithAppConfig(cfg),
		plugin.WithWindowController(windowController),
		plugin.WithEventEmitter(eventEmitter),
		plugin.WithAllowedDirs(workDir),
	); err != nil {
		return fmt.Errorf("register plugins: %w", err)
	}

	router.Bind("gate4_obs", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var obs struct {
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &obs); err != nil {
			return nil, err
		}
		h.write(map[string]any{"kind": "obs", "label": ipc.WindowLabelFromContext(ctx), "event": obs.Event, "data": obs.Data})
		return true, nil
	})
	router.Bind("gate4_reply", func(_ context.Context, raw json.RawMessage) (any, error) {
		var rep struct {
			ID   int64           `json:"id"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &rep); err != nil {
			return nil, err
		}
		h.pendingMu.Lock()
		ch := h.pending[rep.ID]
		h.pendingMu.Unlock()
		if ch == nil {
			return nil, fmt.Errorf("no pending command %d", rep.ID)
		}
		ch <- rep.Data
		return true, nil
	})
	router.Bind("gate4_sample_info", func(context.Context, json.RawMessage) (any, error) {
		st, err := os.Stat(samplePath)
		if err != nil {
			return nil, err
		}
		return map[string]any{"bytes": st.Size(), "seconds": SampleSeconds}, nil
	})

	go h.commandLoop()
	h.native("started", map[string]any{"pid": os.Getpid(), "goos": runtime.GOOS})
	if err := app.Run(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	h.native("exited", map[string]any{"clean": true})
	return nil
}

// sampleFormat returns the PCM sample rate and channel count of the generated
// sample. On Linux it is large (192 kHz stereo, about 46 MB for 60 s):
// WebKitGTK's GStreamer source downloads the file progressively and serves a
// seek from that buffer, so only a file much larger than what arrives before
// the seek makes it send a Range request. Other engines probe with Range on
// any size.
func sampleFormat() (rate, channels int) {
	if runtime.GOOS == "linux" {
		return 192000, 2
	}
	return 8000, 1
}

// generateWAV returns a 16-bit PCM WAV of the given duration, rate and channel
// count (a quiet sine sweep, the same on every channel).
func generateWAV(seconds, rate, channels int) []byte {
	frames := rate * seconds
	frameBytes := 2 * channels
	dataLen := frames * frameBytes
	buf := make([]byte, 44+dataLen)
	copy(buf[0:], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:], uint32(36+dataLen))
	copy(buf[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(buf[16:], 16)
	binary.LittleEndian.PutUint16(buf[20:], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:], uint32(rate*frameBytes))
	binary.LittleEndian.PutUint16(buf[32:], uint16(frameBytes))
	binary.LittleEndian.PutUint16(buf[34:], 16)
	copy(buf[36:], "data")
	binary.LittleEndian.PutUint32(buf[40:], uint32(dataLen))
	for i := 0; i < frames; i++ {
		t := float64(i) / float64(rate)
		v := uint16(int16(800 * math.Sin(2*math.Pi*(220+2*t)*t)))
		for c := 0; c < channels; c++ {
			binary.LittleEndian.PutUint16(buf[44+i*frameBytes+2*c:], v)
		}
	}
	return buf
}

// withDragDropDisabled returns config with "dragDropEnabled": false on every
// window in app.windows.
func withDragDropDisabled(config []byte) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(config, &doc); err != nil {
		return nil, fmt.Errorf("parse embedded config: %w", err)
	}
	app, _ := doc["app"].(map[string]any)
	windows, _ := app["windows"].([]any)
	if len(windows) == 0 {
		return nil, fmt.Errorf("embedded config has no app.windows")
	}
	for _, w := range windows {
		if win, ok := w.(map[string]any); ok {
			win["dragDropEnabled"] = false
		}
	}
	return json.Marshal(doc)
}

// withAppKey sets app.<key> in the JSON config.
func withAppKey(config []byte, key string, value any) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(config, &doc); err != nil {
		return nil, fmt.Errorf("parse embedded config: %w", err)
	}
	app, ok := doc["app"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("embedded config has no app object")
	}
	app[key] = value
	return json.Marshal(doc)
}

// setDragDropEnabled sets WindowOptions.DragDropEnabled by name. The v0.4.0
// crash canary builds this harness against v0.4.0's pkg/, which predates the
// field, so a struct literal would stop the harness from compiling there; on such
// sources open-window reports the option as unsupported instead.
func setDragDropEnabled(opts *core.WindowOptions, enabled bool) error {
	f := reflect.ValueOf(opts).Elem().FieldByName("DragDropEnabled")
	if !f.IsValid() || f.Type() != reflect.TypeOf((*bool)(nil)) {
		return errors.New("open-window: this runtime has no WindowOptions.DragDropEnabled")
	}
	f.Set(reflect.ValueOf(&enabled))
	return nil
}
