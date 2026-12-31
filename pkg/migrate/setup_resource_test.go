package migrate

import (
	"strings"
	"testing"
)

func resourceSetup(body string) string {
	return `use tauri::http::{HeaderName as Name,HeaderValue as Value,StatusCode,header::CONTENT_LANGUAGE};
 ` + desktopSetupSource(`
 tauri::WebviewWindowBuilder::new(state,"reader",tauri::WebviewUrl::App("reader.html".into()))
 .on_web_resource_request(move |req, res| {`+body+`})
 .build()?;
 `)
}
func TestSetupResourceChanges(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, resourceSetup(`
 let headers=res.headers_mut();
 headers.insert("x-result","all".parse::<Value>().unwrap());
 if req.uri().path().ends_with(".json") && req.method().as_str()=="GET" {
  headers.insert("x-result",Value::from_str("json").unwrap());
  headers.insert(CONTENT_LANGUAGE,Value::from_static("ko"));
 } else if req.uri().path() == "/alternate" {
  headers.append(Name::from_static("x-result"),Value::from_static("alternate"));
  *res.status_mut()=StatusCode::ACCEPTED;
  *res.body_mut()=b"Response".to_vec().into();
 } else {
  res.headers_mut().remove("x-result");
  if !req.uri().path().contains("private") {
   *res.body_mut()="새 본문".as_bytes().to_vec().into();
  }
 }
 `))
	if strings.Contains(strings.Join(r.Warnings, " "), "OnWebResourceRequest") {
		t.Fatal(r.Warnings)
	}
	for _, want := range []string{
		"gourirt.WithSlimSetup(", ".OnWebResourceRequest(func(request gourirt.URIRequest, response *gourirt.URIResponse)",
		`response.Headers.Set("x-result", "all")`,
		`strings.HasSuffix(request.Path(), ".json")`, `request.Method == "GET"`,
		`response.Headers.Set("x-result", "json")`, `response.Headers.Set("content-language", "ko")`,
		`else if request.Path() == "/alternate"`, `response.Headers.Add("x-result", "alternate")`,
		"response.Status = 202", `response.Body = []byte("Response")`,
		`response.Headers.Del("x-result")`, `strings.Contains(request.Path(), "private")`, `response.Body = []byte("새 본문")`, ").Build()",
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
		main = rest
	}
	vetGenerated(t, r.OutputDir)
}

func TestChildResourceChanges(t *testing.T) {
	src := desktopSetupSource(`
 let frame=tauri::window::WindowBuilder::new(state,"frame").build()?;
 let child=tauri::webview::WebviewBuilder::new("child",tauri::WebviewUrl::App("index.html".into()))
 .on_web_resource_request(|_,res|{res.headers_mut().insert("x-place","child".parse().unwrap());});
 frame.add_child(child,tauri::LogicalPosition::new(0,0),tauri::LogicalSize::new(100,90))?;
 `)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	if strings.Count(main, ".OnWebResourceRequest(") != 1 || !strings.Contains(main, `response.Headers.Set("x-place", "child")`) || strings.Contains(strings.Join(r.Warnings, " "), "OnWebResourceRequest") {
		t.Fatal(r.Warnings, main)
	}
}

func TestResourceChangesAreAtomic(t *testing.T) {
	for _, bad := range []string{
		`other.headers_mut().remove("x-a");`,
		`if req.uri().path()=="/a" || unknown() {res.headers_mut().remove("x-a");}`,
		`if req.uri().path()=="/a" {} else {res.headers_mut().remove(key());}`,
		`if req.uri().path()=="/a"{let h=res.headers_mut();} h.remove("x-a");`,
		`res.headers_mut().insert("invalid:header",Value::from_static("abc"));`,
		`res.headers_mut().insert("x-name","new\nline".parse().unwrap());`,
		`res.headers_mut().insert("x-name",foreign::HeaderValue::from_static("v"));`,
		`res.headers_mut().insert("x-name","ok".parse::<foreign::Value>().unwrap());`,
		`*res.status_mut()=foreign::StatusCode::OK;`,
		`*res.body_mut()=load_response();`,
		`let h=res.headers_mut();h.insert("x-a",dynamic());`,
		`if req.method().as_str()=="GET"{*res.status_mut()=StatusCode::OK;}else if condition(){record();}`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, resourceSetup(`res.headers_mut().remove("x-before");`+bad))
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "OnWebResourceRequest") {
			t.Errorf("partially translated %s: %v", bad, r.Warnings)
		}
	}
}
