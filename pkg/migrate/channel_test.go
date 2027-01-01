package migrate

import (
	"context"
	"github.com/choism4/gouri/internal/guitest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Port only the command body, then exercise the generated callback argument
// through the original snake_case command with the page's camelCase payload.
func TestGeneratedCommandChannel(t *testing.T) {
	report, _ := pluginApp(t, `{"identifier":"org.example.stream","app":{"withGlobalTauri":true,"windows":[{"label":"detail","width":450,"height":280}]}}`, "", `
 #[tauri::command]
 fn stream_items(on_event: tauri::ipc::Channel<String>) {on_event.send("first".into()).unwrap();}
 #[tauri::command]
 fn accept(on_event: tauri::ipc::Channel<String>, count: u32) {let _ = (on_event,count);}
 #[derive(serde::Deserialize)]
 #[serde(rename_all="camelCase")]
 struct Subscription {
    on_data: tauri::ipc::JavaScriptChannelId,
    other: Option<tauri::ipc::JavaScriptChannelId>,
    extra: Vec<tauri::ipc::JavaScriptChannelId>,
 }
 #[tauri::command]
 fn subscribe(subscription: Subscription) { let _ = subscription; }
 `)
	file := filepath.Join(report.OutputDir, "backend_migrated.go")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.Replace(string(data), `return fmt.Errorf("not implemented: stream_items")`, `
 ch,err:=b.openChannel(ctx,args.OnEvent)
 if err!=nil{return err}
 if err:=ch.Send("first");err!=nil{return err}
 return ch.Close()`, 1)
	code = strings.Replace(code, `return fmt.Errorf("not implemented: subscribe")`, `
 ch,err:=args.Subscription.OnData.ChannelOn(ctx)
 if err!=nil{return err}
 if err:=ch.Send("first");err!=nil{return err}
 return ch.Close()`, 1)
	if err := os.WriteFile(file, []byte(code), 0644); err != nil {
		t.Fatal(err)
	}
	const test = `package main

import (
	"context"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"strings"
	"testing"
)

func TestDelivery(t *testing.T) {
	var calls []string
	backend := &MigratedBackend{trackChannels: true, windowEval: func(label, js string) error {
		if label != "second" {
			t.Errorf("wrong window %q", label)
		}
		calls = append(calls, js)
		return nil
	}}
	r := ipc.NewRouter()
	if err := RegisterMigratedCommands(r, backend); err != nil {
		t.Fatal(err)
	}
	page := ipc.WithWindowLabel(context.Background(), "main")
	native := (ipc.RuntimeGuard{Origins: []string{"tauri://localhost"}}).Context(page, ipc.PageCall{Window: "second", Origin: "tauri://localhost"})
	req := core.InvokeRequest{ID: "1", Cmd: "stream_items", Args: []byte("{\"onEvent\":\"__CHANNEL__:42\"}")}
	if resp := r.Handle(page, req); resp.OK || len(calls) != 0 {
		t.Fatal("unverified caller received the callback")
	}
	if resp := r.Handle(native, req); !resp.OK {
		t.Fatal(resp.Error)
	}
	first, _ := ipc.FormatChannelMessageJS(42, 0, "first")
	end, _ := ipc.FormatChannelEndJS(42, 1)
	if len(calls) != 2 || calls[0] != first || calls[1] != end {
		t.Fatal(calls)
	}
	child := (ipc.RuntimeGuard{Origins: []string{"tauri://localhost"}}).Context(page, ipc.PageCall{Window: "second", Webview: "pane", Origin: "tauri://localhost"})
	if resp := r.Handle(child, req); resp.OK || len(calls) != 2 {
		t.Fatal("child callback fell back to the host window")
	}
	var pane []string
	child = ipc.WithChannelSender(child, ipc.ChannelSenderFunc(func(js string) error {
		pane = append(pane, js)
		return nil
	}))
	if resp := r.Handle(child, req); !resp.OK {
		t.Fatal(resp.Error)
	}
	if len(pane) != 2 || pane[0] != first || pane[1] != end || len(calls) != 2 {
		t.Fatal(pane, calls)
	}
	req.Args = []byte("{\"onEvent\":\"bad\"}")
	if resp := r.Handle(native, req); resp.OK || len(calls) != 2 {
		t.Fatal("accepted invalid channel")
	}
	req.Cmd = "accept"
	req.Args = []byte("{\"onEvent\":\"__CHANNEL__:4294967296\",\"count\":\"bad\"}")
	if resp := r.Handle(native, req); resp.OK || !strings.Contains(resp.Error, "invalid channel value") {
		t.Fatal("expected channel error before count", resp.Error)
	}
	req.Args = []byte("{\"onEvent\":\"__CHANNEL__:23\",\"count\":\"bad\"}")
	dropped, _ := ipc.FormatChannelEndJS(23, 0)
	if resp := r.Handle(child, req); resp.OK || !strings.Contains(resp.Error, "count") || len(pane) != 3 || pane[2] != dropped {
		t.Fatal("channel not dropped on invalid count", resp.Error, pane)
	}
	req.Args = []byte("{\"onEvent\":\"__CHANNEL__:24\",\"count\":0}")
	dropped, _ = ipc.FormatChannelEndJS(24, 0)
	if resp := r.Handle(child, req); resp.OK || !strings.Contains(resp.Error, "not implemented: accept") || len(pane) != 4 || pane[3] != dropped {
		t.Fatal("unused channel not dropped on handler return", resp.Error, pane)
	}
	req.Cmd = "subscribe"
	req.Args = []byte("{\"subscription\":{\"onData\":\"__CHANNEL__:+42\",\"other\":\"__CHANNEL__:43\",\"extra\":[\"__CHANNEL__:44\"]}}")
	pane = nil
	if resp := r.Handle(child, req); !resp.OK || len(pane) != 2 || pane[0] != first || pane[1] != end {
		t.Fatal("embedded callback delivery",resp.Error,pane)
	}
	req.Args = []byte("{\"subscription\":{\"onData\":\"__CHANNEL__:42\",\"extra\":[null]}}")
	if resp := r.Handle(child, req); resp.OK || !strings.Contains(resp.Error, "subscription") || !strings.HasSuffix(resp.Error, "invalid type: null, expected a string") || len(pane)!=2 {
		t.Fatal("invalid nested channel", resp.Error, pane)
	}
}
`
	if err := os.WriteFile(filepath.Join(report.OutputDir, "delivery_test.go"), []byte(test), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-run", "^TestDelivery$", ".")
	cmd.Dir = report.OutputDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Run("Webview", func(t *testing.T) {
		if isWindowsSession0() {
			t.Skip("requires an interactive desktop webview")
		}
		guitest.Require(t)
		checkChannelWebview(t, report.OutputDir)
	})
}

// Exercise the real injected Channel API and the native caller label. The page
// reports only after both the invoke promise and channel delivery complete.
func checkChannelWebview(t *testing.T, dir string) {
	t.Helper()
	const page = `<!doctype html><meta charset="utf-8"><title>Stream</title>
<script>
const {Channel, invoke} = window.__TAURI__.core;
const channel = new Channel();
const received = new Promise(resolve => { channel.onmessage = resolve; });
Promise.all([received, invoke("stream_items", {onEvent: channel})])
  .then(([message]) => invoke("report", {message}))
  .catch(error => invoke("report", {error: String(error)}));
</script>`
	if err := os.WriteFile(filepath.Join(dir, "dist", "index.html"), []byte(page), 0644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.go")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const record = `
 router.Bind("report", func(ctx context.Context, raw json.RawMessage) (any, error) {
     fmt.Printf("CHANNEL %s %s\n", ipc.NativeWindowLabelFromContext(ctx), raw)
     app.Quit()
     return nil, nil
 })
`
	code := strings.Replace(string(data), "if err := app.Run();", record+"if err := app.Run();", 1)
	code = strings.Replace(code, `return fmt.Errorf("not implemented: subscribe")`, `
 ch,err:=args.Subscription.OnData.ChannelOn(ctx)
 if err!=nil{return err}
 if err:=ch.Send("first");err!=nil{return err}
 return ch.Close()`, 1)
	if err := os.WriteFile(file, []byte(code), 0644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "stream")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-mod=mod", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	stdout, stderr, err := runOutputFiles(t, cmd)
	out := append(stdout, stderr...)
	if err != nil || !strings.Contains(string(out), `CHANNEL detail {"message":"first"}`) {
		t.Fatalf("channel delivery: %v\n%s", err, out)
	}
}

func TestChannelArgumentCase(t *testing.T) {
	_, cmds := ParseRustSource("lib.rs", `
 use tauri::ipc::Channel;
 #[tauri::command]
 fn stream(providerId:String,sourcePath:String,onChunk:Channel){}
 #[tauri::command(rename_all="snake_case")]
 fn watch(onHTTPEvent:Channel<String>){}
 `)
	if len(cmds) != 2 {
		t.Fatal(cmds)
	}
	for _, c := range cmds {
		want := map[string][]string{"stream": {"providerId", "sourcePath", "onChunk"}, "watch": {"on_http_event"}}[c.Name]
		if len(c.Params) != len(want) {
			t.Fatal(c)
		}
		for i, p := range c.Params {
			if p.JSONName != want[i] || p.GoType != "string" {
				t.Errorf("%s: %+v", c.Name, p)
			}
		}
	}
}

func TestApplicationChannelStruct(t *testing.T) {
	_, cmds := ParseRustSource("lib.rs", `
 #[derive(serde::Deserialize)]
 struct Channel { title: String }
 #[tauri::command]
 fn subscribe(channel: Channel){}
 `)
	if len(cmds) != 1 || len(cmds[0].Params) != 1 || cmds[0].Params[0].GoType != "Channel" || hasCommandChannels(cmds) {
		t.Fatal(cmds)
	}
}

func TestImportedChannelTypes(t *testing.T) {
	structs, cmds := ParseRustSource("main.rs", `
 mod events {
    pub use tauri::ipc::{Channel as Sender,JavaScriptChannelId as Token};
 }
 use events::{Sender as Pipe,Token as Id};
 #[derive(serde::Deserialize)]
 struct Watch { target: Id, other:Option<Id>, more:Vec<Id> }
 #[tauri::command]
 fn subscribe(watch:Watch,output:Pipe<String>) {}
`)
	if len(cmds) != 1 || len(cmds[0].Params) != 2 || !hasCommandChannels(cmds) {
		t.Fatal(cmds)
	}
	if p := cmds[0].Params[1]; p.RustType != "Pipe<String>" || p.GoType != "string" || !p.Channel {
		t.Fatal(p)
	}
	if len(structs) != 1 || len(structs[0].Fields) != 3 {
		t.Fatal(structs)
	}
	for i, want := range []string{"JavaScriptChannelId", "*JavaScriptChannelId", "[]JavaScriptChannelId"} {
		if got := structs[0].Fields[i].GoType; got != want {
			t.Errorf("field %d: got %s, want %s", i, got, want)
		}
	}
}
