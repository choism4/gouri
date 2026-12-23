#![allow(dead_code, unused_imports, deprecated)]

use std::any::{Any, TypeId};
use std::collections::HashMap;
use std::fmt;
use std::fs::File;
use std::io::{BufWriter, Write};
use std::path::PathBuf;
use std::str::FromStr;
use std::sync::{Arc, Mutex};

use http::header::{HeaderMap, HeaderName, HeaderValue};
use serde::Deserialize;
use serde_json::{Value as JsonValue, json};

pub use tauri_macros::{command, generate_handler};

pub type Result<T> = std::result::Result<T, Error>;

#[derive(Debug)]
pub enum Error {
    InvalidArgs(&'static str, &'static str, serde_json::Error),
    Json(serde_json::Error),
    Other(String),
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidArgs(cmd, arg, err) => {
                write!(f, "invalid args `{arg}` for command `{cmd}`: {err}")
            }
            Self::Json(err) => write!(f, "{err}"),
            Self::Other(s) => f.write_str(s),
        }
    }
}

impl std::error::Error for Error {}

impl From<serde_json::Error> for Error {
    fn from(value: serde_json::Error) -> Self {
        Self::Json(value)
    }
}

pub trait Runtime: Clone + Send + Sync + 'static {}

#[derive(Debug, Clone)]
pub struct Wry;
impl Runtime for Wry {}

pub type ChannelInterceptor<R> =
    Box<dyn Fn(&Webview<R>, ipc::CallbackFn, usize, &ipc::InvokeResponseBody) -> bool + Send + Sync>;

pub struct StateManager {
    pub map: Mutex<HashMap<TypeId, Box<dyn Any + Send + Sync>>>,
}

impl Default for StateManager {
    fn default() -> Self {
        Self {
            map: Mutex::new(HashMap::new()),
        }
    }
}

pub struct State<'r, T: Send + Sync + 'static>(&'r T);

impl<'r, T: Send + Sync + 'static> std::ops::Deref for State<'r, T> {
    type Target = T;
    fn deref(&self) -> &Self::Target {
        self.0
    }
}

pub struct AppManager<R: Runtime> {
    pub state: Arc<StateManager>,
    pub channel_interceptor: Option<ChannelInterceptor<R>>,
}

impl<R: Runtime> AppManager<R> {
    pub fn new(interceptor: Option<ChannelInterceptor<R>>) -> Arc<Self> {
        Arc::new(Self {
            state: Arc::new(StateManager::default()),
            channel_interceptor: interceptor,
        })
    }
}

pub mod webview {
    use super::*;

    pub struct Webview<R: Runtime> {
        pub label: String,
        pub registered: Arc<std::sync::atomic::AtomicBool>,
        pub evals: Arc<Mutex<Vec<String>>>,
        pub queue: ipc::channel::ChannelDataIpcQueue,
        pub manager: Arc<AppManager<R>>,
    }

    impl<R: Runtime> fmt::Debug for Webview<R> {
        fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
            f.debug_struct("Webview").field("label", &self.label).finish()
        }
    }

    impl<R: Runtime> Clone for Webview<R> {
        fn clone(&self) -> Self {
            Self {
                label: self.label.clone(),
                registered: self.registered.clone(),
                evals: self.evals.clone(),
                queue: self.queue.clone(),
                manager: self.manager.clone(),
            }
        }
    }

    impl<R: Runtime> Webview<R> {
        pub fn new(
            label: &str,
            queue: ipc::channel::ChannelDataIpcQueue,
            interceptor: Option<ChannelInterceptor<R>>,
        ) -> Self {
            Self {
                label: label.to_string(),
                registered: Arc::new(std::sync::atomic::AtomicBool::new(true)),
                evals: Arc::new(Mutex::new(Vec::new())),
                queue,
                manager: AppManager::new(interceptor),
            }
        }

        pub fn label(&self) -> &str {
            &self.label
        }

        pub fn is_registered(&self) -> bool {
            self.registered.load(std::sync::atomic::Ordering::SeqCst)
        }

        pub fn eval(&self, js: impl Into<String>) -> Result<()> {
            self.evals.lock().unwrap().push(js.into());
            Ok(())
        }
    }
}

pub use webview::Webview;

pub trait Manager<R: Runtime> {
    fn state<T: Send + Sync + 'static>(&self) -> State<'_, T>;
}

impl<R: Runtime> Manager<R> for Webview<R> {
    fn state<T: Send + Sync + 'static>(&self) -> State<'_, T> {
        let r = (&self.queue as &dyn Any).downcast_ref::<T>().expect("only ChannelDataIpcQueue is stored");
        State(r)
    }
}

pub mod async_runtime {
    pub fn spawn<F: std::future::Future<Output = ()> + Send + 'static>(_fut: F) {}
}

pub mod plugin {
    use super::Runtime;
    use std::marker::PhantomData;

    pub struct TauriPlugin<R: Runtime>(PhantomData<R>);
    pub struct Builder<R: Runtime>(PhantomData<R>);

    impl<R: Runtime> Builder<R> {
        pub fn new(_name: &'static str) -> Self {
            Self(PhantomData)
        }
        pub fn invoke_handler<F: Fn(crate::ipc::Invoke<R>) -> bool>(self, _f: F) -> Self {
            self
        }
        pub fn build(self) -> TauriPlugin<R> {
            TauriPlugin(PhantomData)
        }
    }
}

// Mount the copied unmodified upstream src/ipc/*.rs files.
include!(concat!(env!("OUT_DIR"), "/upstream_mounts.rs"));

fn write_jsonl(w: &mut BufWriter<File>, v: &JsonValue) {
    serde_json::to_writer(&mut *w, v).unwrap();
    w.write_all(b"\n").unwrap();
}

fn new_writer(path: &PathBuf) -> BufWriter<File> {
    BufWriter::new(File::create(path).unwrap())
}

fn err_str(ie: &ipc::InvokeError) -> String {
    match &ie.0 {
        JsonValue::String(s) => s.clone(),
        other => other.to_string(),
    }
}

fn record_mod(path: &PathBuf) -> usize {
    let mut w = new_writer(path);
    let mut rows = 0;

    let def = ipc::InvokeBody::default();
    let def_resp = ipc::InvokeResponseBody::from(def);
    let def_json = match def_resp {
        ipc::InvokeResponseBody::Json(s) => s,
        _ => panic!("expected json"),
    };
    write_jsonl(&mut w, &json!({"case": "default_body", "json": def_json}));
    rows += 1;

    // InvokeBody::Raw -> InvokeResponseBody::Raw
    let raw_in = vec![0u8, 1, 127, 128, 255];
    let raw_resp = ipc::InvokeResponseBody::from(ipc::InvokeBody::Raw(raw_in.clone()));
    let raw_out = match raw_resp {
        ipc::InvokeResponseBody::Raw(b) => b,
        _ => panic!("expected raw"),
    };
    write_jsonl(&mut w, &json!({"case": "raw_body", "bytes": raw_out}));
    rows += 1;

    // InvokeResponseBody::deserialize
    let j1 = ipc::InvokeResponseBody::Json("[1, 123, 1231]".to_string());
    write_jsonl(
        &mut w,
        &json!({
            "case": "deser_json_vec_u16",
            "ok": j1.deserialize::<Vec<u16>>().ok(),
        }),
    );
    rows += 1;

    let j2 = ipc::InvokeResponseBody::Json("\"string value\"".to_string());
    write_jsonl(
        &mut w,
        &json!({
            "case": "deser_json_string_as_vec_u16_err",
            "is_err": j2.deserialize::<Vec<u16>>().is_err(),
        }),
    );
    rows += 1;

    let r1 = ipc::InvokeResponseBody::Raw(vec![1, 2, 3, 4, 5, 6, 1]);
    write_jsonl(
        &mut w,
        &json!({
            "case": "deser_raw_vec_u8",
            "ok": r1.deserialize::<Vec<u8>>().ok(),
        }),
    );
    rows += 1;

    let r2 = ipc::InvokeResponseBody::Raw(vec![1, 2, 3]);
    write_jsonl(
        &mut w,
        &json!({
            "case": "deser_raw_string_err",
            "is_err": r2.deserialize::<String>().is_err(),
        }),
    );
    rows += 1;

    // InvokeError::from_error & from_anyhow
    let io_err = std::io::Error::new(std::io::ErrorKind::NotFound, "boom");
    let ie1 = ipc::InvokeError::from_error(io_err);
    let ie2 = ipc::InvokeError::from_anyhow(anyhow::Error::msg("any boom"));
    let ie3 = ipc::InvokeError::from(json!({"code": 42, "msg": "nope"}));
    write_jsonl(
        &mut w,
        &json!({
            "case": "invoke_errors",
            "from_error": ie1.0,
            "from_anyhow": ie2.0,
            "from_value": ie3.0,
        }),
    );
    rows += 1;

    // InvokeResolver single & double answer (panic on second)
    let wv = Webview::<Wry>::new("main", ipc::channel::ChannelDataIpcQueue::default(), None);
    let calls = Arc::new(Mutex::new(Vec::<String>::new()));
    let calls_cb = calls.clone();
    let responder: Arc<Mutex<Option<Box<ipc::OwnedInvokeResponder<Wry>>>>> =
        Arc::new(Mutex::new(Some(Box::new(move |_, cmd, resp, ok_cb, err_cb| {
            let tag = match resp {
                ipc::InvokeResponse::Ok(ipc::InvokeResponseBody::Json(s)) => format!("ok:{s}"),
                ipc::InvokeResponse::Ok(ipc::InvokeResponseBody::Raw(b)) => format!("raw:{}", b.len()),
                ipc::InvokeResponse::Err(e) => format!("err:{}", e.0),
            };
            calls_cb.lock().unwrap().push(format!("{cmd}|{tag}|{}|{}", ok_cb.0, err_cb.0));
        }))));
    let resolver = ipc::InvokeResolver::new(
        wv.clone(),
        responder,
        "ping".to_string(),
        ipc::CallbackFn(10),
        ipc::CallbackFn(11),
    );
    let clone_r = resolver.clone();
    resolver.resolve("pong");
    let second_panicked = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
        clone_r.reject("late");
    }))
    .is_err();
    write_jsonl(
        &mut w,
        &json!({
            "case": "resolver_once",
            "calls": *calls.lock().unwrap(),
            "second_panicked": second_panicked,
        }),
    );
    rows += 1;

    w.flush().unwrap();
    rows
}

fn record_command(path: &PathBuf) -> usize {
    let mut w = new_writer(path);
    let mut rows = 0;

    let wv = Webview::<Wry>::new("main", ipc::channel::ChannelDataIpcQueue::default(), None);

    // 1. Key / payload structure edge cases
    let payloads: Vec<(&str, ipc::InvokeBody)> = vec![
        ("raw", ipc::InvokeBody::Raw(vec![1, 2, 3])),
        ("json_null", ipc::InvokeBody::Json(json!(null))),
        ("json_bool", ipc::InvokeBody::Json(json!(true))),
        ("json_num", ipc::InvokeBody::Json(json!(42))),
        ("json_str", ipc::InvokeBody::Json(json!("hello"))),
        ("json_arr", ipc::InvokeBody::Json(json!([1, 2]))),
        ("json_empty_obj", ipc::InvokeBody::Json(json!({}))),
        ("json_with_null", ipc::InvokeBody::Json(json!({"x": null}))),
        ("json_with_val", ipc::InvokeBody::Json(json!({"x": 7}))),
        ("json_with_empty_key", ipc::InvokeBody::Json(json!({"": 9}))),
    ];

    let keys: Vec<(&'static str, &'static str)> = vec![("empty", ""), ("x", "x")];

    for (pname, payload) in &payloads {
        let msg = ipc::InvokeMessage::new(wv.clone(), "my_cmd".to_string(), payload.clone(), HeaderMap::new());
        for (kname, key) in &keys {
            let item = ipc::CommandItem {
                plugin: None,
                name: "my_cmd",
                key,
                message: &msg,
                acl: &None,
            };
            let req_res = <i32 as ipc::CommandArg<Wry>>::from_command(item);
            let opt_item = ipc::CommandItem {
                plugin: None,
                name: "my_cmd",
                key,
                message: &msg,
                acl: &None,
            };
            let opt_res = <Option<i32> as ipc::CommandArg<Wry>>::from_command(opt_item);
            write_jsonl(
                &mut w,
                &json!({
                    "case": "key_payload",
                    "payload": pname,
                    "key": kname,
                    "req_ok": req_res.as_ref().ok(),
                    "req_err": req_res.as_ref().err().map(err_str),
                    "opt_ok": opt_res.as_ref().ok(),
                    "opt_err": opt_res.as_ref().err().map(err_str),
                }),
            );
            rows += 1;
        }
    }

    // 2. Primitive types & exact error wording
    let vals: Vec<(&str, JsonValue)> = vec![
        ("null", json!(null)),
        ("true", json!(true)),
        ("false", json!(false)),
        ("zero", json!(0)),
        ("neg1", json!(-1)),
        ("i8_min_m1", json!(-129)),
        ("i8_min", json!(-128)),
        ("i8_max", json!(127)),
        ("i8_max_p1", json!(128)),
        ("u8_max", json!(255)),
        ("u8_max_p1", json!(256)),
        ("i16_min_m1", json!(-32769)),
        ("i16_min", json!(-32768)),
        ("i16_max", json!(32767)),
        ("i16_max_p1", json!(32768)),
        ("u16_max", json!(65535)),
        ("u16_max_p1", json!(65536)),
        ("i32_min_m1", json!(-2147483649i64)),
        ("i32_min", json!(-2147483648i64)),
        ("i32_max", json!(2147483647i64)),
        ("i32_max_p1", json!(2147483648i64)),
        ("u32_max", json!(4294967295u64)),
        ("u32_max_p1", json!(4294967296u64)),
        ("i64_min", json!(-9223372036854775808i64)),
        ("i64_max", json!(9223372036854775807i64)),
        ("u64_max", json!(18446744073709551615u64)),
        ("f_1_5", json!(1.5)),
        ("str_empty", json!("")),
        ("str_a", json!("a")),
        ("str_ab", json!("ab")),
        ("str_emoji", json!("😀")),
        ("arr_u8", json!([0, 127, 255])),
        ("arr_bad", json!([0, 256])),
        ("obj", json!({"a": 1})),
    ];

    macro_rules! rec_type {
        ($tname:expr, $ty:ty, $vname:expr, $msg:expr) => {{
            let item = ipc::CommandItem {
                plugin: None,
                name: "typed",
                key: "v",
                message: $msg,
                acl: &None,
            };
            let res = <$ty as ipc::CommandArg<Wry>>::from_command(item);
            write_jsonl(
                &mut w,
                &json!({
                    "case": "typed",
                    "type": $tname,
                    "val": $vname,
                    "ok": res.is_ok(),
                    "err": res.err().as_ref().map(err_str),
                }),
            );
            rows += 1;
        }};
    }

    for (vname, val) in &vals {
        let msg = ipc::InvokeMessage::new(
            wv.clone(),
            "typed".to_string(),
            ipc::InvokeBody::Json(json!({"v": val})),
            HeaderMap::new(),
        );
        rec_type!("bool", bool, vname, &msg);
        rec_type!("i8", i8, vname, &msg);
        rec_type!("i16", i16, vname, &msg);
        rec_type!("i32", i32, vname, &msg);
        rec_type!("i64", i64, vname, &msg);
        rec_type!("u8", u8, vname, &msg);
        rec_type!("u16", u16, vname, &msg);
        rec_type!("u32", u32, vname, &msg);
        rec_type!("u64", u64, vname, &msg);
        rec_type!("f32", f32, vname, &msg);
        rec_type!("f64", f64, vname, &msg);
        rec_type!("char", char, vname, &msg);
        rec_type!("string", String, vname, &msg);
        rec_type!("unit", (), vname, &msg);
    }

    w.flush().unwrap();
    rows
}

fn record_channel(path: &PathBuf) -> usize {
    let mut w = new_writer(path);
    let mut rows = 0;

    // 1. JavaScriptChannelId::from_str
    let id_inputs = [
        "",
        "__CHANNEL__:",
        "__CHANNEL__:0",
        "__CHANNEL__:42",
        "__CHANNEL__:+1",
        "__CHANNEL__:-1",
        "__CHANNEL__:4294967295",
        "__CHANNEL__:4294967296",
        "__CHANNEL__:007",
        "__CHANNEL__: 1",
        "__CHANNEL__:1 ",
        "__CHANNEL__:1a",
        "__CHANNEL__:_1",
        "__CHANNEL__:0x1",
        "__CHANNEL__:+",
        "wrong:1",
        "__channel__:1",
        "__CHANNEL__:99999999999999999999999",
    ];
    for s in id_inputs {
        let parsed = ipc::JavaScriptChannelId::from_str(s);
        let de_json = format!("{}", json!(s));
        let de_res = serde_json::from_str::<ipc::JavaScriptChannelId>(&de_json);
        write_jsonl(
            &mut w,
            &json!({
                "case": "parse_id",
                "input": s,
                "from_str_ok": parsed.is_ok(),
                "from_str_err": parsed.as_ref().err().copied(),
                "serde_ok": de_res.is_ok(),
                "serde_err": de_res.as_ref().err().map(|e| e.to_string()),
            }),
        );
        rows += 1;
    }

    // 2. Channel::serialize
    let ch_ser = ipc::Channel::<ipc::InvokeResponseBody>::new(|_| Ok(()));
    write_jsonl(
        &mut w,
        &json!({
            "case": "serialize_channel",
            "id": ch_ser.id(),
            "json": serde_json::to_string(&ch_ser).unwrap(),
        }),
    );
    rows += 1;

    // 3. ChannelOn eval vs fetch thresholds + ordering + end message
    let run_channel_on = |payloads: Vec<ipc::InvokeResponseBody>, registered: bool, intercept: bool| -> (Vec<String>, usize) {
        let queue = ipc::channel::ChannelDataIpcQueue::default();
        let intercepted = Arc::new(Mutex::new(Vec::<String>::new()));
        let interceptor: Option<ChannelInterceptor<Wry>> = if intercept {
            let ic = intercepted.clone();
            Some(Box::new(move |_wv, cb, idx, _body| {
                ic.lock().unwrap().push(format!("{}:{idx}", cb.0));
                idx % 2 == 0
            }))
        } else {
            None
        };
        let wv = Webview::<Wry>::new("main", queue, interceptor);
        wv.registered.store(registered, std::sync::atomic::Ordering::SeqCst);
        let id = ipc::JavaScriptChannelId::from_str("__CHANNEL__:77").unwrap();
        let ch = id.channel_on::<Wry, ipc::InvokeResponseBody>(wv.clone());
        for p in payloads {
            ch.send(p).unwrap();
        }
        drop(ch);
        let evals = wv.evals.lock().unwrap().clone();
        let ic_len = intercepted.lock().unwrap().len();
        (evals, ic_len)
    };

    let make_json_len = |n: usize| -> ipc::InvokeResponseBody {
        assert!(n >= 2);
        let s = format!("\"{}\"", "a".repeat(n - 2));
        assert_eq!(s.len(), n);
        ipc::InvokeResponseBody::Json(s)
    };

    for (name, payloads, reg, ic) in [
        ("json_thresholds", vec![make_json_len(2), make_json_len(8191), make_json_len(8192), make_json_len(8193)], true, false),
        ("raw_thresholds", vec![ipc::InvokeResponseBody::Raw(vec![]), ipc::InvokeResponseBody::Raw(vec![0, 1, 255]), ipc::InvokeResponseBody::Raw(vec![7u8; 1023]), ipc::InvokeResponseBody::Raw(vec![8u8; 1024]), ipc::InvokeResponseBody::Raw(vec![9u8; 1025])], true, false),
        ("closed_webview_large", vec![make_json_len(10), make_json_len(8192), ipc::InvokeResponseBody::Raw(vec![1u8; 1024])], false, false),
        ("interceptor_alternating", vec![make_json_len(5), make_json_len(6), make_json_len(7)], true, true),
    ] {
        let (evals, ic_len) = run_channel_on(payloads, reg, ic);
        write_jsonl(
            &mut w,
            &json!({
                "case": "channel_on",
                "name": name,
                "evals": evals,
                "intercept_count": ic_len,
            }),
        );
        rows += 1;
    }

    // 4. Channel::from_callback_fn
    {
        let queue = ipc::channel::ChannelDataIpcQueue::default();
        let wv = Webview::<Wry>::new("main", queue, None);
        let ch = ipc::Channel::<ipc::InvokeResponseBody>::from_callback_fn(wv.clone(), ipc::CallbackFn(55));
        ch.send(make_json_len(10)).unwrap();
        ch.send(make_json_len(8191)).unwrap();
        ch.send(make_json_len(8192)).unwrap();
        ch.send(ipc::InvokeResponseBody::Raw(vec![1, 2, 255])).unwrap();
        ch.send(ipc::InvokeResponseBody::Raw(vec![5u8; 1023])).unwrap();
        ch.send(ipc::InvokeResponseBody::Raw(vec![6u8; 1024])).unwrap();
        drop(ch);
        write_jsonl(
            &mut w,
            &json!({
                "case": "from_callback_fn",
                "evals": *wv.evals.lock().unwrap(),
            }),
        );
        rows += 1;
    }

    // 5. ChannelDataIpcQueue & fetch header parsing edge cases
    {
        let fetch_cases: Vec<(&str, Option<HeaderValue>)> = vec![
            ("missing_header", None),
            ("non_numeric", Some(HeaderValue::from_static("abc"))),
            ("non_ascii_to_str", Some(HeaderValue::from_bytes(b"0\x80").unwrap())),
            ("plus_zero", Some(HeaderValue::from_static("+0"))),
            ("zero", Some(HeaderValue::from_static("0"))),
            ("negative", Some(HeaderValue::from_static("-1"))),
            ("overflow", Some(HeaderValue::from_static("4294967296"))),
            ("tab_invalid", Some(HeaderValue::from_bytes(b"0\t").unwrap())),
            ("space_invalid", Some(HeaderValue::from_static(" 0"))),
        ];
        for (cname, hv) in fetch_cases {
            let mut headers = HeaderMap::new();
            if let Some(v) = hv {
                headers.insert(HeaderName::from_static("tauri-channel-id"), v);
            }
            let parsed_id = headers
                .get("Tauri-Channel-Id")
                .and_then(|v| v.to_str().ok())
                .and_then(|s| s.parse::<u32>().ok());
            write_jsonl(
                &mut w,
                &json!({"case": "fetch_header", "name": cname, "parsed_id": parsed_id}),
            );
            rows += 1;
        }
    }

    w.flush().unwrap();
    rows
}

fn record_capability_builder(path: &PathBuf) -> usize {
    use tauri_utils::platform::Target;
    let mut w = new_writer(path);
    let mut rows = 0;

    let cases: Vec<(&str, ipc::CapabilityBuilder)> = vec![
        ("empty", ipc::CapabilityBuilder::new("empty-cap")),
        (
            "remote_local_false",
            ipc::CapabilityBuilder::new("remote-cap")
                .remote("https://example.com/*".into())
                .remote("https://sub.example.com".into())
                .local(false),
        ),
        (
            "windows_webviews",
            ipc::CapabilityBuilder::new("win-cap")
                .window("main")
                .windows(["a", "b"])
                .webview("wv1")
                .webviews(["wv2", "wv3"]),
        ),
        (
            "permissions_and_platforms",
            ipc::CapabilityBuilder::new("full-cap")
                .permission("core:default")
                .permission_scoped(
                    "fs:allow-read",
                    vec![json!({"path": "$HOME/*"}), json!(123)],
                    vec![json!({"path": "$HOME/.ssh/*"})],
                )
                .permission_scoped::<JsonValue>("empty-scope", vec![], vec![])
                .platform(Target::MacOS)
                .platforms([Target::Windows, Target::Linux]),
        ),
    ];

    for (name, builder) in cases {
        let built = ipc::RuntimeCapability::build(builder);
        write_jsonl(
            &mut w,
            &json!({
                "case": name,
                "capability": serde_json::to_value(&built).unwrap(),
            }),
        );
        rows += 1;
    }

    w.flush().unwrap();
    rows
}

fn main() {
    let out_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("generated")
        .join("fixtures");
    std::fs::create_dir_all(&out_dir).unwrap();

    let n_mod = record_mod(&out_dir.join("ipc_mod.jsonl"));
    let n_cmd = record_command(&out_dir.join("ipc_command.jsonl"));
    let n_ch = record_channel(&out_dir.join("ipc_channel.jsonl"));
    let n_cap = record_capability_builder(&out_dir.join("ipc_capability_builder.jsonl"));

    println!("ipc_mod rows: {n_mod}");
    println!("ipc_command rows: {n_cmd}");
    println!("ipc_channel rows: {n_ch}");
    println!("ipc_capability_builder rows: {n_cap}");
}
