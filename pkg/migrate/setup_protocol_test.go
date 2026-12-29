package migrate

import (
	"strings"
	"testing"
)

func TestMigrateProtocolClosures(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 use tauri::http::{Response,StatusCode,header::CONTENT_TYPE};
 const ASSETS:&str="note-assets";
 fn main(){
  tauri::Builder::default()
   .register_uri_scheme_protocol(ASSETS, |ctx,req| {
    if req.uri().path().starts_with("/missing") {
     return Response::builder().status(StatusCode::NOT_FOUND).body(br#"no \n"#.to_vec()).unwrap()
    }
    Response::builder().status(200u16)
     .header(CONTENT_TYPE,"application/octet-stream")
     .header("X-View",ctx.webview_label())
     .header("X-Name",&ctx.app_handle().package_info().name)
     .header("X-URI",req.uri().to_string())
     .header("X-Multi","a").header("X-Multi","b")
     .body(req.uri().path().as_bytes().to_vec()).expect("known response")
   })
   .register_asynchronous_uri_scheme_protocol("sound",move |_,request,responder|{
    responder.respond(Response::new(request.into_body()));
   })
   .register_uri_scheme_protocol("art",|_,_|Response::new(vec![0xFFu8,0b1,02,128,]))
   .run(tauri::generate_context!()).unwrap()
 }
 `)
	if strings.Contains(strings.Join(r.Warnings, " "), "URISchemeProtocol") {
		t.Fatal(r.Warnings)
	}
	for _, want := range []string{
		`gourirt.WithURISchemeProtocol("note-assets",`, `strings.HasPrefix(request.Path(), "/missing")`,
		`response.Status = 404`, `response.Body = []byte("no \\n")`,
		`response.Status = 200`, `response.Headers.Add("content-type", "application/octet-stream")`,
		`response.Headers.Add("x-view", owner.WebviewLabel())`, `response.Headers.Add("x-name", owner.AppHandle().PackageInfo().Name)`,
		`response.Headers.Add("x-uri", request.URI)`, `response.Headers.Add("x-multi", "a")`, `response.Headers.Add("x-multi", "b")`,
		`response.Body = []byte(request.Path())`,
		`gourirt.WithAsynchronousURISchemeProtocol("sound",`, `response.Body = request.Body`, `_ = reply.Respond(response)`,
		`gourirt.WithURISchemeProtocol("art",`, `response.Body = []byte{255, 1, 2, 128}`,
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
		main = rest
	}
	vetGenerated(t, r.OutputDir)
}

func TestMigrateProtocolFunction(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 mod reader {
  use tauri::{UriSchemeContext as FromView,http::{Request as Read, Response as Answer, Method, StatusCode, header::{ACCESS_CONTROL_ALLOW_ORIGIN, RANGE}}};
  pub fn open(ctx:FromView<'_, tauri::Wry>,req:Read<Vec<u8>>)->Answer<Vec<u8>> {
   let base=Answer::builder().header(ACCESS_CONTROL_ALLOW_ORIGIN,"tauri://localhost").header("X-View",ctx.webview_label());
   if req.method()==Method::POST{return base.status(201).body(req.into_body()).unwrap()}
   if let Some(val)=req.headers().get(RANGE){
    return base.status(StatusCode::PARTIAL_CONTENT).header("X-Range",val).body(b"\xff\x00\x80".to_vec()).unwrap()
   }
   base.body(vec![]).unwrap()
  }
 }
 use reader::open as serve;
 fn main(){
  tauri::Builder::default()
   .register_uri_scheme_protocol("reader",serve)
   .register_uri_scheme_protocol("audio", |a,b|reader::open(a,b))
   .register_asynchronous_uri_scheme_protocol("film",|view,request,reply|{
    let data=serve(view,request);
    std::thread::spawn(move || { reply.respond(data); });
   })
   .run(tauri::generate_context!()).unwrap()
 }
 `)
	for fragment, want := range map[string]int{
		`request.Method == "POST"`: 3, `request.Headers.Values("range")`: 3, `response.Headers.Add("x-range", values[0])`: 3,
		`response.Status = 206`: 3, `response.Body = []byte("\xff\x00\x80")`: 3, `response.Body = []byte{}`: 3,
		`response.Headers.Add("access-control-allow-origin", "tauri://localhost")`: 9, `go reply.Respond(response)`: 3,
	} {
		if n := strings.Count(main, fragment); n != want {
			t.Fatalf("found %d of %d %q: %v\n%s", n, want, fragment, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSkipUnresolvedProtocolGroup(t *testing.T) {
	for _, call := range []string{
		`register_uri_scheme_protocol("notes",load)`,
		`register_uri_scheme_protocol("notes",|ctx,req| read(req,ctx))`,
		`register_uri_scheme_protocol("notes",|ctx,req| {check(req);Response::new(vec![])})`,
		`register_uri_scheme_protocol("notes",|ctx,req| {if allowed(req){return Response::new(vec![1])}Response::new(vec![])})`,
		`register_uri_scheme_protocol("notes",|ctx,req| Response::builder().header("X-View",compute(ctx)).body(vec![]).unwrap())`,
		`register_uri_scheme_protocol("notes",|ctx,req| Response::builder().header("X-View","a\nb").body(vec![]).unwrap())`,
		`register_uri_scheme_protocol("notes",|ctx,req| Response::builder().body(req.into_body()).unwrap_or_else(fallback))`,
		`register_asynchronous_uri_scheme_protocol("notes",|_,req,send| {send.respond(Response::new(vec![]));log(req);})`,
		`register_asynchronous_uri_scheme_protocol("notes",|ctx,req,send| other.respond(Response::new(vec![])))`,
		`register_uri_scheme_protocol("notes",|ctx,req| {let b=Response::builder();if req.uri().path()=="/sample"{return b.body(vec![]).unwrap()} other.body(vec![]).unwrap()})`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
  use tauri::http::Response;
  fn main(){
   tauri::Builder::default().manage(7u32)
    .register_uri_scheme_protocol("audio", |_,_|Response::new(vec![]))
    .`+call+`
    .run(tauri::generate_context!()).unwrap()
  }
  `)
		if strings.Contains(main, "URISchemeProtocol(") || !strings.Contains(main, "gourirt.WithState(uint32(7))") || !strings.Contains(strings.Join(r.Warnings, " "), "WithURISchemeProtocol") {
			t.Fatalf("partial protocol or missing warning: %s: %v\n%s", call, r.Warnings, main)
		}
	}
}

func TestProtocolHandlerScope(t *testing.T) {
	for _, prefix := range []string{`let load=select();`, `let mut load=alternate;`} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 use tauri::http::{Request,Response};
 fn load(_:tauri::UriSchemeContext<'_,tauri::Wry>,_:Request<Vec<u8>>)->Response<Vec<u8>>{Response::new(vec![])}
 fn main(){
  `+prefix+`
  tauri::Builder::default().register_uri_scheme_protocol("reader",load)
   .run(tauri::generate_context!()).unwrap()
 }`)
		if strings.Contains(main, "URISchemeProtocol(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithURISchemeProtocol") {
			t.Fatal(prefix, r.Warnings, main)
		}
	}
}
func TestProtocolByteLiteral(t *testing.T) {
	for _, raw := range []string{`"화면"`, `"\u{80}"`, `r#"페이지"#`, `"\x0"`} {
		if _, ok := decodeRustQuoted(raw, true); ok {
			t.Error("invalid byte string", raw)
		}
	}
	if _, ok := decodeRustString(`"\xff"`); ok {
		t.Errorf("eight-bit escape in a text string")
	}
	if s, ok := decodeRustQuoted(`"\x00\xff"`, true); !ok || s != "\x00\xff" {
		t.Errorf("wrong bytes %x", s)
	}
}
