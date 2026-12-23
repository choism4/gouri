// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//! The scenario "document" with the unmodified tauri: the commands of run_document_macos.go, and the same
//! page and steps (../document). It opens a window: see README.md.

#[path = "../../probe/src/recorder.rs"]
#[allow(dead_code)]
mod recorder;

use std::{
  borrow::Cow,
  sync::{Arc, Mutex},
  thread::sleep,
};

use recorder::{Recorder, WHOLE_RUN};
use serde_json::{json, Value};
use tauri::{
  ipc::{Invoke, InvokeBody, InvokeResponseBody, JavaScriptChannelId},
  test::mock_context,
  utils::assets::{AssetKey, AssetsIter, CspHash},
  webview::PageLoadEvent,
  App, AppHandle, Assets, Builder, RunEvent, Url, WebviewUrl, WebviewWindow, WebviewWindowBuilder, Wry,
};

const FILES: [(&str, &str); 5] = [
  ("/index.html", include_str!("../../document/index.html")),
  ("/next.html", include_str!("../../document/next.html")),
  ("/frame.html", include_str!("../../document/frame.html")),
  ("/ask.js", include_str!("../../document/ask.js")),
  ("/probe.js", include_str!("../../document/probe.js")),
];

struct Files;

impl Assets<Wry> for Files {
  fn get(&self, key: &AssetKey) -> Option<Cow<'_, [u8]>> {
    FILES.iter().find(|(name, _)| *name == key.as_ref()).map(|(_, data)| data.as_bytes().into())
  }

  fn iter(&self) -> Box<AssetsIter<'_>> {
    Box::new(FILES.iter().map(|(name, data)| (Cow::from(*name), Cow::from(data.as_bytes()))))
  }

  fn csp_hashes(&self, _: &AssetKey) -> Box<dyn Iterator<Item = CspHash<'_>> + '_> {
    Box::new(std::iter::empty())
  }
}

/// Everything before the #.
fn without_place(address: &str) -> String {
  Url::parse(address).unwrap().as_str().split('#').next().unwrap().into()
}

fn command(rec: &Recorder, commit: &Mutex<String>, invoke: Invoke<Wry>) -> bool {
  let InvokeBody::Json(args) = invoke.message.payload().clone() else { return false };
  match invoke.message.command() {
    "report" => {
      rec.fact("value", Ok(args["value"].clone()));
      let start = without_place(args["start"].as_str().unwrap());
      rec.fact("commit", Ok(start == without_place(&commit.lock().unwrap())));
      rec.event("report", Value::Null);
      invoke.resolver.resolve(());
    }
    "send" => {
      let body = if args["kind"] == "raw" {
        InvokeResponseBody::Raw((0..2048).map(|i| (i % 251) as u8).collect())
      } else {
        InvokeResponseBody::Json(json!("x".repeat(9000)).to_string())
      };
      let id: JavaScriptChannelId = args["channel"].as_str().unwrap().parse().unwrap();
      let sent = id.channel_on(invoke.message.webview()).send(body);
      rec.fact("send", Ok(if sent.is_ok() { "ok" } else { "(error)" }));
      invoke.resolver.resolve(());
    }
    "secret" => {
      rec.fact("ran", Ok(true));
      invoke.resolver.resolve("the secret");
    }
    _ => return false,
  }
  true
}

fn script(rec: Recorder, app: AppHandle, window: WebviewWindow, key: String) {
  let steps: Vec<Value> = serde_json::from_str(include_str!("../../document/steps.json")).unwrap();
  rec.settle(Some(("page load Finished", Value::Null)));
  for s in steps {
    rec.cut(s["name"].as_str().unwrap());
    if s["asks"] == true {
      rec.fact("ran", Ok(false));
    }
    // Tauri has no value of a document. The header is sent all the same, so that the requests are alike.
    let none = json!("0".repeat(32)).to_string();
    let script = s["script"].as_str().unwrap().replace("OLD", &none).replace("LIVE", &none);
    let sent = window.eval(script.replace("KEY", &json!(key).to_string()));
    rec.fact("eval", Ok(if sent.is_ok() { "ok" } else { "(error)" }));
    let wanted = if s["loads"] == true { "page load Finished" } else { "report" };
    rec.settle(Some((wanted, Value::Null)));
  }
  rec.cut("exit");
  rec.fact("values", Ok(0));
  rec.fact("exit", Ok("ok"));
  app.exit(7);
}

fn main() {
  if std::env::var("GOURI_GUI_TESTS").as_deref() != Ok("1") {
    eprintln!("this opens windows: set GOURI_GUI_TESTS=1 on a machine that is made for it");
    std::process::exit(2);
  }
  let rec = Recorder::new("runtime-window-document-macos");
  let r = rec.clone();
  std::thread::spawn(move || {
    sleep(WHOLE_RUN);
    r.cut("the run took too long");
    r.save();
    std::process::exit(3);
  });

  let (commands, loads) = (rec.clone(), rec.clone());
  let commit = Arc::new(Mutex::new(String::new()));
  let committed = commit.clone();
  let app: App = Builder::<Wry>::new()
    .enable_macos_default_menu(false)
    .on_page_load(move |_, payload| {
      let name = match payload.event() {
        PageLoadEvent::Started => {
          *commit.lock().unwrap() = payload.url().to_string();
          "page load Started"
        }
        PageLoadEvent::Finished => "page load Finished",
      };
      loads.event(name, payload.url().as_str().into());
    })
    .invoke_handler(move |invoke| command(&commands, &committed, invoke))
    .setup(|app| {
      WebviewWindowBuilder::new(app, "main", WebviewUrl::default())
        .title("Document")
        .inner_size(640.0, 480.0)
        .position(60.0, 80.0)
        .build()?;
      Ok(())
    })
    .build(mock_context(Files))
    .unwrap();
  let (r, key) = (rec.clone(), app.invoke_key().to_string());
  let code = app.run_return(move |app, event| match event {
    RunEvent::Ready => {
      use tauri::Manager;
      r.event("Ready", Value::Null);
      let (r, app, key) = (r.clone(), app.clone(), key.clone());
      let window = app.get_webview_window("main").unwrap();
      std::thread::spawn(move || script(r, app, window, key));
    }
    RunEvent::ExitRequested { code, .. } => r.event("ExitRequested", code.map_or(Value::Null, Into::into)),
    RunEvent::Exit => r.event("Exit", Value::Null),
    _ => {}
  });
  rec.fact("exit code", Ok(code));
  rec.cut("");
  rec.0.lock().unwrap().complete = true;
  rec.save();
}
