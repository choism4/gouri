package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// minimalPNG is a valid 16x16 solid PNG encoded at init time for tray-from-file
// and asset-protocol tests so the runner never depends on cwd locating dist/tray.png.
var minimalPNG = mustEncodeMinimalPNG()

func mustEncodeMinimalPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	c := color.RGBA{R: 0x33, G: 0x77, B: 0xcc, A: 0xff}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(fmt.Sprintf("encode minimalPNG: %v", err))
	}
	return buf.Bytes()
}

var singleInstanceCwdRE = regexp.MustCompile(`^(?:/private)?.*?[/\\]storage-[a-z0-9-]+-\d+[/\\]cwd2$`)

func normalizeSingleInstanceData(raw json.RawMessage) json.RawMessage {
	var p struct {
		Args []string `json:"args"`
		Cwd  string   `json:"cwd"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return raw
	}
	changed := false
	if len(p.Args) > 0 && p.Args[0] != "<bin>" {
		p.Args[0] = "<bin>"
		changed = true
	}
	if p.Cwd != "" && singleInstanceCwdRE.MatchString(p.Cwd) {
		p.Cwd = "<cwd2>"
		changed = true
	}
	if !changed {
		return raw
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return raw
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

func corruptMinisignSignature(validB64 string) string {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(validB64))
	if err != nil {
		return validB64
	}
	lines := strings.Split(strings.TrimSpace(string(decoded)), "\n")
	if len(lines) != 4 {
		return validB64
	}
	sigPkt, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil || len(sigPkt) < 12 {
		return validB64
	}
	sigPkt[len(sigPkt)-1] ^= 0xff
	lines[1] = base64.StdEncoding.EncodeToString(sigPkt)
	return base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n") + "\n"))
}

type updaterFixture struct {
	server *httptest.Server
	pubKey string
	priv   ed25519.PrivateKey
	keyID  [8]byte

	mu   sync.Mutex
	mode string // "none", "available", "bad-sig", "error"
}

func newUpdaterFixture() (*updaterFixture, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	var keyID [8]byte
	if _, err := rand.Read(keyID[:]); err != nil {
		return nil, err
	}
	pkt := make([]byte, 0, 42)
	pkt = append(pkt, 'E', 'd')
	pkt = append(pkt, keyID[:]...)
	pkt = append(pkt, pub...)
	pubLine := base64.StdEncoding.EncodeToString(pkt)
	pubText := fmt.Sprintf("untrusted comment: minisign public key: %X\n%s\n", keyID, pubLine)

	f := &updaterFixture{
		pubKey: base64.StdEncoding.EncodeToString([]byte(pubText)),
		priv:   priv,
		keyID:  keyID,
		mode:   "none",
	}
	payload := []byte("parity-update-01")
	validSig := f.sign(payload, "9.9.9")
	badSig := corruptMinisignSignature(validSig)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/artifact.bin" {
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(payload)
			return
		}
		f.mu.Lock()
		mode := f.mode
		f.mu.Unlock()
		switch mode {
		case "none":
			w.WriteHeader(http.StatusNoContent)
		case "error":
			http.Error(w, "simulated updater failure", http.StatusInternalServerError)
		case "available", "bad-sig":
			sig := validSig
			if mode == "bad-sig" {
				sig = badSig
			}
			artURL := srv.URL + "/artifact.bin"
			entry := map[string]any{"url": artURL, "signature": sig}
			body := map[string]any{
				"version":   "9.9.9",
				"notes":     "Parity test release",
				"pub_date":  "2026-12-01T00:00:00Z",
				"url":       artURL,
				"signature": sig,
				"platforms": map[string]any{
					"darwin-x86_64":  entry,
					"darwin-aarch64": entry,
					"windows-x86_64": entry,
					"linux-x86_64":   entry,
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	f.server = srv
	return f, nil
}

func (f *updaterFixture) setMode(m string) {
	f.mu.Lock()
	f.mode = m
	f.mu.Unlock()
}

func (f *updaterFixture) endpoint() string {
	return f.server.URL + "/update.json"
}

func (f *updaterFixture) close() {
	if f != nil && f.server != nil {
		f.server.Close()
	}
}

// sign builds a standard Ed25519 (non-prehashed) minisign signature with version trusted comment.
func (f *updaterFixture) sign(payload []byte, version string) string {
	sigBytes := ed25519.Sign(f.priv, payload)
	sigPkt := make([]byte, 0, 74)
	sigPkt = append(sigPkt, 'E', 'd')
	sigPkt = append(sigPkt, f.keyID[:]...)
	sigPkt = append(sigPkt, sigBytes...)
	trusted := fmt.Sprintf("timestamp:1791649051\tfile:artifact.bin\tversion:%s", version)
	globalMsg := append(append([]byte(nil), sigBytes...), []byte(trusted)...)
	globalSig := ed25519.Sign(f.priv, globalMsg)
	text := fmt.Sprintf("untrusted comment: signature from parity test key\n%s\ntrusted comment: %s\n%s\n",
		base64.StdEncoding.EncodeToString(sigPkt),
		trusted,
		base64.StdEncoding.EncodeToString(globalSig))
	return base64.StdEncoding.EncodeToString([]byte(text))
}

func initStage6(o *options, s scenario, tID string) (stDirs *storageDirs, upd *updaterFixture, marker string, cleanup func(), err error) {
	var cleanups []func()
	cleanup = func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}
	needStorage := s.name == "storage" || s.name == "window-state" || s.name == "single-instance" || s.name == "asset-protocol" || s.name == "files" || s.name == "plugins"
	if needStorage {
		stDirs, err = newStorageDirs(o.scratch, tID)
		if err != nil {
			return nil, nil, "", cleanup, fmt.Errorf("storage dirs: %w", err)
		}
		cleanups = append(cleanups, func() { _ = os.RemoveAll(stDirs.root) })
		o.extraEnv = append(o.extraEnv, stDirs.env()...)
	}
	switch s.name {
	case "files", "plugins":
		if err := os.MkdirAll(filesFolder(stDirs), 0o755); err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		tmp := filepath.Dir(filesFolder(stDirs))
		o.extraEnv = append(o.extraEnv, "PARITY_PLUGINS=1", "TMPDIR="+tmp, "TEMP="+tmp, "TMP="+tmp)
		if s.name == "files" {
			err = keepScope(stDirs)
		} else {
			var port int
			port, err = freePort()
			o.extraEnv = append(o.extraEnv, fmt.Sprintf("PARITY_LOCALHOST=%d", port))
		}
		if err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
	case "file-drop":
		// tauri-plugin-persisted-scope would open the file of the last run. The file itself is not in this folder.
		own, err := newStorageDirs(o.scratch, tID)
		if err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		cleanups = append(cleanups, func() { _ = os.RemoveAll(own.root) })
		o.extraEnv = append(append(o.extraEnv, own.env()...), "PARITY_PLUGINS=1")
	case "window-state":
		o.extraEnv = append(o.extraEnv, "PARITY_WINDOW_STATE=1")
	case "single-instance":
		tmp := filepath.Join(stDirs.root, "tmp")
		_ = os.MkdirAll(tmp, 0o755)
		o.extraEnv = append(o.extraEnv,
			"PARITY_SINGLE_INSTANCE=1",
			"TMPDIR="+tmp,
			"TEMP="+tmp,
			"TMP="+tmp,
		)
	case "asset-protocol":
		// Put allowed assets under $TEMP/parity-assets so Windows uses %TMP%/%TEMP%
		// (matching std::env::temp_dir) instead of $HOME (SHGetKnownFolderPath).
		tmp := filepath.Join(stDirs.root, "tmp")
		assets := filepath.Join(tmp, "parity-assets")
		if err := os.MkdirAll(assets, 0o755); err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		_ = os.MkdirAll(tmp, 0o755)
		if err := os.WriteFile(filepath.Join(assets, "sample.png"), minimalPNG, 0o644); err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		video := make([]byte, 256)
		for i := range video {
			video[i] = byte(i)
		}
		if err := os.WriteFile(filepath.Join(assets, "sample.mp4"), video, 0o644); err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		if err := os.WriteFile(filepath.Join(assets, "hello world café 한글.png"), minimalPNG, 0o644); err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		if err := os.WriteFile(filepath.Join(stDirs.root, "outside-secret.txt"), []byte("outside-secret"), 0o644); err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		o.extraEnv = append(o.extraEnv, "TMPDIR="+tmp, "TEMP="+tmp, "TMP="+tmp)
	case "updater":
		upd, err = newUpdaterFixture()
		if err != nil {
			cleanup()
			return nil, nil, "", nil, err
		}
		cleanups = append(cleanups, upd.close)
		o.extraEnv = append(o.extraEnv,
			"PARITY_UPDATER_ENDPOINT="+upd.endpoint(),
			"PARITY_UPDATER_PUBKEY="+upd.pubKey,
		)
	case "process-relaunch":
		marker = filepath.Join(o.scratch, "relaunch-"+tID+".pids")
		o.extraEnv = append(o.extraEnv, "PARITY_RELAUNCH_MARKER="+marker)
	}
	return stDirs, upd, marker, cleanup, nil
}

func stage6Scenarios() []scenario {
	return []scenario{
		{name: "window-state", title: "Window state save, restore, and cross-runtime handoff", do: windowStateScenario},
		{name: "single-instance", title: "Single-instance callback and second-process exit code", do: singleInstanceScenario},
		{name: "asset-protocol", title: "Asset protocol convertFileSrc, ranges, scope, and Unicode", do: assetProtocolScenario},
		{name: "file-picker", title: "Dismiss the native HTML file chooser with one Escape", do: filePicker},
		{name: "dialog", title: "Native dialogs (message, ask, confirm, open, save)", do: dialogScenario},
		{name: "shell-opener", title: "Shell spawn/kill/scope and opener URL refusal", do: shellOpenerScenario},
		{name: "clipboard", title: "Clipboard text, HTML, secret and images, with other programs", do: clipboardScenario},
		{name: "files", title: "Files, their scope, watching them and what stays open after a restart (tauri-plugin-fs, tauri-plugin-persisted-scope)", do: filesScenario},
		{name: "plugins", title: "Plugins os, store, log, global-shortcut, positioner, autostart, deep-link, upload, websocket, http, cli, sql and localhost", do: pluginsScenario,
			args: []string{"-vv", "--file=a b", "run", "-f", "한국어", "slow"}},
		{name: "process-exit", title: "Process exit code", do: processExitScenario},
		{name: "process-relaunch", title: "Process relaunch", do: processRelaunchScenario},
		{name: "updater", title: "Updater check (none, available, bad signature, server error)", do: updaterScenario},
		{name: "notification", title: "Notification permission and notify call", do: notificationScenario},
		{
			name:    "private-macos-tray-file",
			title:   "Transparent window (macOS private API) and tray icon from file",
			windows: []map[string]any{mainWindow(map[string]any{"transparent": true})},
			do:      privateMacOSTrayFileScenario,
		},
	}
}

func windowStateFiles(d *storageDirs) []string {
	var found []string
	if d == nil {
		return nil
	}
	_ = filepath.WalkDir(d.root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if strings.Contains(strings.ToLower(entry.Name()), "window-state") {
			norm := normalizeStoragePath(path, d.home, d.localAppData, d.appData)
			found = append(found, norm)
		}
		return nil
	})
	return found
}

func windowStateSnapshot(d *storageDirs) map[string]any {
	out := map[string]any{"files": strings.Join(windowStateFiles(d), ", ")}
	if d == nil {
		return out
	}
	_ = filepath.WalkDir(d.root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.Contains(strings.ToLower(entry.Name()), "window-state") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		var doc map[string]any
		if json.Unmarshal(data, &doc) == nil {
			if main, ok := doc["main"].(map[string]any); ok {
				for k, v := range main {
					out["state."+k] = v
				}
			}
		}
		return nil
	})
	return out
}

func windowStateScenario(r *run) {
	r.step("move-resize", func() error {
		if _, err := r.app.ask("main", "win", map[string]any{"method": "setPosition", "args": []any{map[string]any{"logicalPosition": []int{140, 120}}}}, 10*time.Second); err != nil {
			return err
		}
		_, err := r.app.ask("main", "win", map[string]any{"method": "setSize", "args": []any{map[string]any{"logicalSize": []int{760, 520}}}}, 10*time.Second)
		return err
	})
	r.step("save-and-restart", func() error {
		fn, _ := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:window-state|filename"}, 10*time.Second)
		r.putFactMap("ws.filename", r.app.tidy(fn))
		sv, _ := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:window-state|save_window_state", "args": map[string]any{"flags": 63}}, 10*time.Second)
		r.putFactMap("ws.save", r.app.tidy(sv))
		if probs := stopStorageWriter(r.app, 10*time.Second); len(probs) > 0 {
			r.stepProblems = append(r.stepProblems, probs...)
		}
		r.putFactMap("ws.fileAfterSave", windowStateSnapshot(r.storage))
		next, err := startApp(r.opts, r.readerBin, mainWindowJSON(), r.sentinel)
		if err != nil {
			return err
		}
		r.app = next
		if err := next.waitPage("main", "ready", 40*time.Second); err != nil {
			return err
		}
		res, _ := next.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:window-state|restore_state", "args": map[string]any{"label": "main", "flags": 63}}, 10*time.Second)
		r.putFactMap("ws.restore", next.tidy(res))
		return nil
	})
	r.step("maximize-and-restart", func() error {
		_, _ = r.app.ask("main", "win", map[string]any{"method": "maximize"}, 10*time.Second)
		time.Sleep(300 * time.Millisecond)
		_, _ = r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:window-state|save_window_state", "args": map[string]any{"flags": 63}}, 10*time.Second)
		if probs := stopStorageWriter(r.app, 10*time.Second); len(probs) > 0 {
			r.stepProblems = append(r.stepProblems, probs...)
		}
		r.putFactMap("ws.maxFile", windowStateSnapshot(r.storage))
		next, err := startApp(r.opts, r.readerBin, mainWindowJSON(), r.sentinel)
		if err != nil {
			return err
		}
		r.app = next
		if err := next.waitPage("main", "ready", 40*time.Second); err != nil {
			return err
		}
		return nil
	})
	r.step("handoff-from-tauri", func() error {
		return windowStateHandoff(r, r.opts.tauri, r.readerBin, "handoff.fromTauri")
	})
	r.step("handoff-to-tauri", func() error {
		return windowStateHandoff(r, r.readerBin, r.opts.tauri, "handoff.toTauri")
	})
}

func windowStateHandoff(r *run, writerBin, readerBin, prefix string) error {
	dirs, err := newStorageDirs(r.opts.scratch, newID())
	if err != nil {
		return err
	}
	defer os.RemoveAll(dirs.root)
	opts := r.opts
	opts.extraEnv = append([]string{"PARITY_WINDOW_STATE=1"}, dirs.env()...)
	w, err := startApp(opts, writerBin, mainWindowJSON(), r.sentinel)
	if err != nil {
		return err
	}
	if err := w.waitPage("main", "ready", 40*time.Second); err != nil {
		w.stop()
		return err
	}
	_, _ = w.ask("main", "win", map[string]any{"method": "setPosition", "args": []any{map[string]any{"logicalPosition": []int{160, 140}}}}, 10*time.Second)
	_, _ = w.ask("main", "win", map[string]any{"method": "setSize", "args": []any{map[string]any{"logicalSize": []int{740, 500}}}}, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	_, _ = w.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:window-state|save_window_state", "args": map[string]any{"flags": 63}}, 10*time.Second)
	_ = stopStorageWriter(w, 10*time.Second)
	r.putFactMap(prefix+".written", windowStateSnapshot(dirs))

	rd, err := startApp(opts, readerBin, mainWindowJSON(), r.sentinel)
	if err != nil {
		return err
	}
	defer rd.stop()
	if err := rd.waitPage("main", "ready", 40*time.Second); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	before, _ := rd.ask("main", "api", nil, 10*time.Second)
	if bm, ok := before.(map[string]any); ok {
		delete(bm, "observed")
		delete(bm, "cursor")
	}
	r.putFactMap(prefix+".atLaunch", rd.tidy(before))
	res, _ := rd.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:window-state|restore_state", "args": map[string]any{"label": "main", "flags": 63}}, 10*time.Second)
	r.putFactMap(prefix+".restoreCall", rd.tidy(res))
	after, _ := rd.ask("main", "api", nil, 10*time.Second)
	if am, ok := after.(map[string]any); ok {
		delete(am, "observed")
		delete(am, "cursor")
	}
	r.putFactMap(prefix+".afterRestore", rd.tidy(after))
	return nil
}

func singleInstanceScenario(r *run) {
	r.step("second-start", func() error { return r.secondStart("--parity-arg", "hello-instance") })
	// On Windows and Linux the system gives a URL to a new process. The page learns of it from tauri-plugin-deep-link.
	r.step("second-start-url", func() error {
		if err := r.secondStart("parity-app://open/a b?q=é"); err != nil {
			return err
		}
		_, err := r.ask("link", "plugin", map[string]any{"name": "deepLink.getCurrent", "args": []any{}})
		return err
	})
}

// secondStart starts the application again while it runs.
func (r *run) secondStart(args ...string) error {
	r.app.mu.Lock()
	before := len(r.app.messages)
	r.app.mu.Unlock()
	cwd2 := filepath.Join(r.storage.root, "cwd2")
	if err := os.MkdirAll(cwd2, 0o755); err != nil {
		return err
	}
	cmd := exec.Command(r.readerBin, args...)
	cmd.Dir = cwd2
	cmd.Env = append(append(os.Environ(), "PARITY_WINDOWS="+mainWindowJSON()), r.opts.extraEnv...)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	exited := false
	exitCode := -999
	select {
	case <-done:
		exited = true
		if cmd.ProcessState != nil {
			exitCode = cmd.ProcessState.ExitCode()
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	time.Sleep(500 * time.Millisecond)
	r.putFact("second.exited", exited)
	r.putFact("second.exitCode", float64(exitCode))
	// Check whether primary received host("single-instance") message.
	r.app.mu.Lock()
	var gotArgs []string
	var gotCwd string
	gotEvent := false
	for _, m := range r.app.messages[before:] {
		if m.Kind == "host" && m.Event == "single-instance" {
			gotEvent = true
			var p struct {
				Args []string `json:"args"`
				Cwd  string   `json:"cwd"`
			}
			if json.Unmarshal(m.Data, &p) == nil {
				for _, a := range p.Args {
					if a == r.readerBin {
						gotArgs = append(gotArgs, "<bin>")
					} else {
						gotArgs = append(gotArgs, a)
					}
				}
				gotCwd = strings.ReplaceAll(p.Cwd, "\\", "/")
				cwdNorm := strings.ReplaceAll(cwd2, "\\", "/")
				if strings.EqualFold(gotCwd, cwdNorm) {
					gotCwd = "<cwd2>"
				}
			}
		}
	}
	r.app.mu.Unlock()
	r.putFact("primary.gotCallback", gotEvent)
	r.putFact("primary.args", strings.Join(gotArgs, " "))
	r.putFact("primary.cwd", gotCwd)
	return nil
}

func assetProtocolScenario(r *run) {
	cases := []struct {
		step    string
		outside bool
		name    string
		rng     string
	}{
		{"image", false, "sample.png", ""},
		{"video-full", false, "sample.mp4", ""},
		{"video-range-first", false, "sample.mp4", "bytes=0-15"},
		{"video-range-last", false, "sample.mp4", "bytes=-16"},
		{"video-range-seek", false, "sample.mp4", "bytes=10-25"},
		{"video-range-invalid", false, "sample.mp4", "bytes=99999-100000"},
		{"outside-scope", true, "outside-secret.txt", ""},
		{"unicode-spaces", false, "hello world café 한글.png", ""},
	}
	for _, tc := range cases {
		tc := tc
		r.step(tc.step, func() error {
			path := filepath.Join(r.storage.root, "tmp", "parity-assets", tc.name)
			if tc.outside {
				path = filepath.Join(r.storage.root, tc.name)
			}
			args := map[string]any{"path": path}
			if tc.rng != "" {
				args["range"] = tc.rng
			}
			v, err := r.app.ask("main", "assetFetch", args, 15*time.Second)
			if err != nil {
				return err
			}
			r.putFactMap("asset", r.app.tidy(v))
			return nil
		})
	}
}

// alertButton is the left one of the two buttons in the alert that is open on macOS, from the last frame that
// AppKit reported for it. The buttons share the width of an alert between them, and sit at its lower edge.
func alertButton(events []nativeEvent) (point, bool) {
	for i := len(events) - 1; i >= 0; i-- {
		frame, _ := events[i].Data["frame"].([]any)
		if strings.HasSuffix(events[i].Name, "@_NSAlertPanel") && len(frame) == 4 {
			return point{num(frame[0]) + 0.27*num(frame[2]), num(frame[1]) + num(frame[3]) - 30}, true
		}
	}
	return point{}, false
}

// A completed invocation (including an ACL rejection) needs no more input.
// Match this step's tag and leave the event in the trace for the oracle.
func (a *app) waitDialogResult(tag string, timeout time.Duration) map[string]any {
	deadline := time.Now().Add(timeout)
	for {
		a.mu.Lock()
		for i := len(a.messages) - 1; i >= a.cutMessages; i-- {
			m := a.messages[i]
			if m.Kind == "page" && m.Event == "dialog:result" {
				var d map[string]any
				if json.Unmarshal(m.Data, &d) == nil && d["tag"] == tag {
					a.mu.Unlock()
					return d
				}
			}
		}
		a.mu.Unlock()
		if left := time.Until(deadline); left > 0 {
			time.Sleep(min(left, 20*time.Millisecond))
		} else {
			return nil
		}
	}
}

// Match the single-key cancellation in Gate 4 on the same HTML control.
// Keep the chooser, page events, focus and all native observations in the trace.
func filePicker(r *run) {
	r.activate()
	r.step("cancel", func() error {
		if err := r.click("main", "#picker")(); err != nil {
			return err
		}
		if err := r.app.waitPage("main", "picker.click", 5*time.Second); err != nil {
			return err
		}
		if err := r.app.waitForPicker(); err != nil {
			return err
		}
		time.Sleep(700 * time.Millisecond)
		if err := r.in.Press(osinput.KeyEscape, 0); err != nil {
			return err
		}
		if err := r.app.waitPage("main", "picker.cancel", 10*time.Second); err != nil {
			return err
		}
		r.putFact("file.cancel", true)
		return nil
	})
}

func dialogScenario(r *run) {
	// refuse says no to a question. On Windows Escape does. AppKit gives Escape to a button that is called
	// Cancel and to no other, so in an alert with Yes and No it is nothing: Tauri stays in it too, and in every
	// step after it. There a person clicks No.
	refuse := func() error {
		if !mac {
			return r.in.Press(osinput.KeyEscape, 0)
		}
		r.app.mu.Lock()
		p, ok := alertButton(r.app.native[min(r.app.cutNative, len(r.app.native)):])
		r.app.mu.Unlock()
		if !ok {
			return findingf("there is no alert to say no in")
		}
		return r.clickAt(p, 1)
	}
	dialogCall := func(name, cmd string, makeArgs func() map[string]any, key osinput.Key, answers ...func() error) {
		r.step(name, func() error {
			args := makeArgs()
			if _, err := r.app.ask("main", "dialogAsync", map[string]any{"tag": name, "cmd": cmd, "args": args}, 5*time.Second); err != nil {
				return err
			}
			// Still allow the full startup time before sending a key or click.
			res := r.app.waitDialogResult(name, 1200*time.Millisecond)
			if res == nil {
				if len(answers) > 0 {
					if err := answers[0](); err != nil {
						return err
					}
				} else {
					_ = r.in.Press(key, 0)
				}
				res = r.app.waitDialogResult(name, 4*time.Second)
				if res == nil {
					_ = r.in.Press(osinput.KeyEscape, 0)
					res = r.app.waitDialogResult(name, 400*time.Millisecond)
				}
			}
			if res == nil {
				r.putFact("dialog.result", "timeout")
			} else {
				delete(res, "tag")
				r.putFactMap("dialog", r.app.tidy(res))
			}
			return nil
		})
	}
	// Without a click the app is the active one in some runs only. The keys then go elsewhere, and AppKit completes
	// the menu bar (Fill, Center, Move & Resize, Quit and Keep Windows) at another time.
	r.activate()
	dialogCall("message-ok", "plugin:dialog|message", func() map[string]any {
		return map[string]any{"title": "Parity", "message": "Hello", "buttons": "Ok"}
	}, osinput.KeyReturn)
	dialogCall("message-okcancel-accept", "plugin:dialog|message", func() map[string]any {
		return map[string]any{"title": "Parity", "message": "Confirm?", "buttons": "OkCancel"}
	}, osinput.KeyReturn)
	dialogCall("message-okcancel-cancel", "plugin:dialog|message", func() map[string]any {
		return map[string]any{"title": "Parity", "message": "Confirm?", "buttons": "OkCancel"}
	}, osinput.KeyEscape)
	dialogCall("message-yesno-accept", "plugin:dialog|message", func() map[string]any {
		return map[string]any{"title": "Parity", "message": "Ask?", "buttons": "YesNo"}
	}, osinput.KeyReturn)
	dialogCall("message-yesno-cancel", "plugin:dialog|message", func() map[string]any {
		return map[string]any{"title": "Parity", "message": "Ask?", "buttons": "YesNo"}
	}, osinput.KeyEscape, refuse)
	dialogCall("ask-cmd", "plugin:dialog|ask", func() map[string]any {
		return map[string]any{"title": "Parity", "message": "Ask cmd?"}
	}, osinput.KeyEscape)
	dialogCall("confirm-cmd", "plugin:dialog|confirm", func() map[string]any {
		return map[string]any{"title": "Parity", "message": "Confirm cmd?"}
	}, osinput.KeyEscape)
	dialogCall("open-single", "plugin:dialog|open", func() map[string]any {
		return map[string]any{"options": map[string]any{"title": "Open one", "filters": []any{map[string]any{"name": "Text", "extensions": []string{"txt"}}}, "defaultPath": r.app.scratch}}
	}, osinput.KeyEscape)
	dialogCall("open-multi", "plugin:dialog|open", func() map[string]any {
		return map[string]any{"options": map[string]any{"title": "Open many", "multiple": true}}
	}, osinput.KeyEscape)
	dialogCall("open-folder", "plugin:dialog|open", func() map[string]any {
		return map[string]any{"options": map[string]any{"title": "Open folder", "directory": true}}
	}, osinput.KeyEscape)
	dialogCall("save-cancel", "plugin:dialog|save", func() map[string]any {
		return map[string]any{"options": map[string]any{"title": "Save", "defaultPath": filepath.Join(r.app.scratch, "out.txt"), "filters": []any{map[string]any{"name": "Text", "extensions": []string{"txt"}}}}}
	}, osinput.KeyEscape)
}

// streamsApart puts the lines of stdout before those of stderr. They come through two pipes that are read at the same
// time, so which line is first differs from run to run, with Tauri too. The lines of one stream keep their order, and so
// does what comes before and after them.
func streamsApart(answer any) any {
	m, _ := answer.(map[string]any)
	events, _ := m["events"].([]any)
	name := func(e any) string {
		event, _ := e.(map[string]any)
		s, _ := event["event"].(string)
		return s
	}
	line := func(e any) bool { return name(e) == "Stdout" || name(e) == "Stderr" }
	for i := 0; i < len(events); i++ {
		end := i
		for end < len(events) && line(events[end]) {
			end++
		}
		slices.SortStableFunc(events[i:end], func(a, b any) int { return strings.Compare(name(b), name(a)) })
		i = max(i, end-1)
	}
	return answer
}

func shellOpenerScenario(r *run) {
	prog, args, exitArgs := "parity-sh", []string{"-c", "echo out-line; echo err-line >&2; sleep 3"}, []string{"-c", "echo bye; exit 7"}
	if win {
		prog = "parity-cmd"
		args = []string{"/c", "echo out-line & echo err-line 1>&2 & ping -n 4 127.0.0.1 >nul"}
		exitArgs = []string{"/c", "echo bye & exit 7"}
	}
	r.step("spawn-and-kill", func() error {
		v, err := r.app.ask("main", "shellSpawnKill", map[string]any{"program": prog, "args": args}, 15*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("shell", streamsApart(r.app.tidy(v)))
		return nil
	})
	r.step("execute-exit-code", func() error {
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:shell|execute", "args": map[string]any{"program": prog, "args": exitArgs, "options": map[string]any{}}}, 15*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("shell.exec", r.app.tidy(v))
		return nil
	})
	r.step("scope-refused", func() error {
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:shell|execute", "args": map[string]any{"program": "not-in-scope", "args": []string{}, "options": map[string]any{}}}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("shell.refused", r.app.tidy(v))
		return nil
	})
	r.step("opener-js-refused", func() error {
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:opener|open_url", "args": map[string]any{"url": "javascript:alert(1)"}}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("opener.js", r.app.tidy(v))
		return nil
	})
	r.step("opener-custom-refused", func() error {
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:opener|open_url", "args": map[string]any{"url": "parity-blocked://example"}}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("opener.custom", r.app.tidy(v))
		return nil
	})
	r.step("opener-standin", func() error {
		standin := filepath.Join(r.app.scratch, "url-recorder.sh")
		_ = os.WriteFile(standin, []byte("#!/bin/sh\necho \"$@\" > \""+filepath.Join(r.app.scratch, "url-opened.txt")+"\"\n"), 0o755)
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:opener|open_url", "args": map[string]any{"url": "https://example.invalid", "with": standin}}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("opener.standin", r.app.tidy(v))
		return nil
	})
}

func processExitScenario(r *run) {
	r.ends(42)
	r.step("exit-42", r.tell("main", "invokeRaw", map[string]any{"cmd": "plugin:process|exit", "args": map[string]any{"code": 42}}))
}

func processRelaunchScenario(r *run) {
	r.ends(0)
	r.step("relaunch", func() error {
		firstPID := r.app.pid()
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:process|restart"}, 5*time.Second)
		if err != nil && !errors.Is(err, errNoAnswer) {
			return err
		}
		if v != nil {
			r.putFactMap("restart", r.app.tidy(v))
		}
		// If plugin:process|restart failed synchronously (e.g. Gouri binds relaunch), also record relaunch.
		if m, ok := v.(map[string]any); ok && m["ok"] == false {
			v2, err2 := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:process|relaunch"}, 5*time.Second)
			if err2 == nil && v2 != nil {
				r.putFactMap("relaunch", r.app.tidy(v2))
			}
		}
		oldExited := false
		select {
		case <-r.app.exited:
			oldExited = true
		case <-time.After(8 * time.Second):
		}
		newPID := 0
		if r.relaunchMarker != "" {
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if data, rerr := os.ReadFile(r.relaunchMarker); rerr == nil {
					for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
						var p int
						if _, _ = fmt.Sscanf(strings.TrimSpace(line), "%d", &p); p > 0 && p != firstPID {
							newPID = p
							break
						}
					}
					if newPID > 0 {
						break
					}
				}
				time.Sleep(150 * time.Millisecond)
			}
			if newPID > 0 {
				if proc, ferr := os.FindProcess(newPID); ferr == nil {
					_ = proc.Kill()
				}
			}
		}
		r.putFact("old.exited", oldExited)
		r.putFact("new.started", newPID > 0)
		return nil
	})
}

func updaterScenario(r *run) {
	cases := []struct {
		step     string
		mode     string
		download bool
	}{
		{"no-update", "none", false},
		{"update-found", "available", false},
		{"wrong-signature", "bad-sig", true},
		{"server-error", "error", false},
	}
	for _, tc := range cases {
		tc := tc
		r.step(tc.step, func() error {
			if r.updater == nil {
				return errors.New("updater fixture not initialized")
			}
			r.updater.setMode(tc.mode)
			v, err := r.app.ask("main", "updaterCheck", map[string]any{"downloadOnSuccess": tc.download}, 15*time.Second)
			if err != nil {
				return err
			}
			// Normalize ephemeral loopback URL port if echoed in errors.
			norm := r.app.tidy(v)
			if data, merr := json.Marshal(norm); merr == nil {
				s := strings.ReplaceAll(string(data), r.updater.server.URL, "<updater-server>")
				var out any
				if json.Unmarshal([]byte(s), &out) == nil {
					norm = out
				}
			}
			r.putFactMap("updater", norm)
			return nil
		})
	}
}

func notificationScenario(r *run) {
	r.step("is-permission-granted", func() error {
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:notification|is_permission_granted"}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("notif.granted", r.app.tidy(v))
		return nil
	})
	r.step("request-permission", func() error {
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:notification|request_permission"}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("notif.request", r.app.tidy(v))
		return nil
	})
	r.step("notify", func() error {
		v, err := r.app.ask("main", "invokeRaw", map[string]any{"cmd": "plugin:notification|notify", "args": map[string]any{"options": map[string]any{"title": "Parity Test", "body": "Stage 6 probe"}}}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("notif.notify", r.app.tidy(v))
		return nil
	})
}

func privateMacOSTrayFileScenario(r *run) {
	r.activate()
	r.step("tray-from-file", func() error {
		iconPath := filepath.Join(r.app.scratch, "tray-file.png")
		if err := os.WriteFile(iconPath, minimalPNG, 0o644); err != nil {
			return err
		}
		v, err := r.app.ask("main", "trayFromFile", map[string]any{"path": iconPath, "tooltip": "Parity tray file"}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("tray.file", r.app.tidy(v))
		return nil
	})
	r.ends(0)
	r.step("quit", r.tell("main", "win", map[string]any{"window": "main", "method": "destroy"}))
	_ = runtime.GOOS
}
