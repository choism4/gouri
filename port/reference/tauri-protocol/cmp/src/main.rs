// Differential comparison harness compiling unmodified tauri 2.12.7 source files
// via #[path = ...] with minimal crate:: stubs for interfaces owned by other slices.

#![allow(dead_code, unused_imports, unused_variables, clippy::all)]

use std::cell::RefCell;
use std::collections::HashMap;
use std::io::{self, Write};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

pub type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;

pub trait Runtime: Send + Sync + 'static {}
pub struct MockRuntime;
impl Runtime for MockRuntime {}

pub mod ipc {
    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    pub struct CallbackFn(pub u32);

    #[path = "../../tauri-2.12.7/src/ipc/format_callback.rs"]
    pub mod format_callback;
}

pub mod path {
    use std::path::{Component, Path, PathBuf};

    #[derive(Debug, Clone)]
    pub struct SafePathBuf(PathBuf);

    impl SafePathBuf {
        pub fn new(path: PathBuf) -> Result<Self, &'static str> {
            // Minimal deterministic stub matching the interface contract:
            // reject empty paths or ".." components or explicit sentinel.
            let s = path.to_string_lossy();
            if s.is_empty() || s.contains("UNSAFE_SENTINEL") {
                return Err("unsafe path");
            }
            for c in path.components() {
                if matches!(c, Component::ParentDir) {
                    return Err("parent dir not allowed");
                }
            }
            Ok(SafePathBuf(path))
        }
    }

    impl AsRef<Path> for SafePathBuf {
        fn as_ref(&self) -> &Path {
            &self.0
        }
    }
}

pub mod scope {
    pub mod fs {
        use std::collections::HashSet;
        use std::path::PathBuf;
        use std::sync::{Arc, Mutex};

        #[derive(Clone, Default)]
        pub struct Scope {
            denied: Arc<Mutex<HashSet<String>>>,
        }

        impl Scope {
            pub fn new_with_denied(denied: Vec<String>) -> Self {
                Self {
                    denied: Arc::new(Mutex::new(denied.into_iter().collect())),
                }
            }

            pub fn is_allowed(&self, path: &crate::path::SafePathBuf) -> bool {
                let s = path.as_ref().to_string_lossy().to_string();
                !self.denied.lock().unwrap().contains(&s) && !s.contains("DENIED_SENTINEL")
            }
        }
    }
}

pub mod async_runtime {
    use std::future::Future;

    pub fn spawn<F>(future: F)
    where
        F: Future<Output = ()> + Send + 'static,
    {
        let rt = tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()
            .unwrap();
        rt.block_on(future);
    }
}

pub mod webview {
    use std::borrow::Cow;
    use std::sync::{Arc, Mutex};

    pub type WebResourceRequestHandler =
        dyn Fn(http::Request<Vec<u8>>, &mut http::Response<Cow<'static, [u8]>>) + Send + Sync;

    pub struct UriSchemeResponder {
        out: Arc<Mutex<Option<http::Response<Cow<'static, [u8]>>>>>,
    }

    impl UriSchemeResponder {
        pub fn new() -> (Self, Arc<Mutex<Option<http::Response<Cow<'static, [u8]>>>>>) {
            let out = Arc::new(Mutex::new(None));
            (Self { out: out.clone() }, out)
        }

        pub fn respond<T: Into<Cow<'static, [u8]>>>(self, response: http::Response<T>) {
            let (parts, body) = response.into_parts();
            let resp = http::Response::from_parts(parts, body.into());
            *self.out.lock().unwrap() = Some(resp);
        }
    }

    pub type UriSchemeProtocolHandler =
        Box<dyn Fn((), http::Request<Vec<u8>>, UriSchemeResponder) + Send + Sync>;
}

pub struct AssetResult {
    pub bytes: Vec<u8>,
    pub mime_type: String,
    pub csp_header: Option<String>,
}

pub trait Assets<R: Runtime>: Send + Sync {
    fn get(&self, key: &tauri_utils::assets::AssetKey) -> Option<std::borrow::Cow<'_, [u8]>>;
}

pub mod manager {
    use super::{AssetResult, Assets, Runtime};
    use std::collections::HashMap;
    use std::sync::{Arc, Mutex};

    pub mod webview {
        pub const PROXY_DEV_SERVER: bool = false;
        pub const PROCESS_IPC_MESSAGE_FN: &str = "window.__TAURI_INTERNALS__.ipc";
    }

    pub struct SecurityConfig {
        pub headers: Option<Vec<(String, String)>>,
    }

    pub struct AppConfig {
        pub security: SecurityConfig,
    }

    pub struct Config {
        pub app: AppConfig,
    }

    pub struct AppManager<R: Runtime> {
        pub config: Config,
        pub assets: Mutex<HashMap<String, std::result::Result<AssetResult, String>>>,
        pub last_get_asset_call: Mutex<Option<(String, bool)>>,
        pub last_csp_base: Mutex<Option<String>>,
        pub csp_out: Mutex<String>,
        pub _marker: std::marker::PhantomData<R>,
    }

    impl<R: Runtime> AppManager<R> {
        pub fn new(headers: Option<Vec<(String, String)>>) -> Self {
            Self {
                config: Config {
                    app: AppConfig {
                        security: SecurityConfig { headers },
                    },
                },
                assets: Mutex::new(HashMap::new()),
                last_get_asset_call: Mutex::new(None),
                last_csp_base: Mutex::new(None),
                csp_out: Mutex::new(String::new()),
                _marker: std::marker::PhantomData,
            }
        }

        pub fn get_asset(&self, path: String, use_https: bool) -> crate::Result<AssetResult> {
            *self.last_get_asset_call.lock().unwrap() = Some((path.clone(), use_https));
            let map = self.assets.lock().unwrap();
            match map.get(&path) {
                Some(Ok(a)) => Ok(AssetResult {
                    bytes: a.bytes.clone(),
                    mime_type: a.mime_type.clone(),
                    csp_header: a.csp_header.clone(),
                }),
                Some(Err(e)) => Err(e.clone().into()),
                None => Err(format!("asset not found: {path}").into()),
            }
        }
    }

    pub fn set_csp<R: Runtime>(
        _asset: &mut String,
        _assets: &Arc<dyn Assets<R>>,
        _key: &tauri_utils::assets::AssetKey,
        manager: &Arc<AppManager<R>>,
        csp: tauri_utils::config::Csp,
    ) -> tauri_utils::config::CspDirectiveMap {
        let p = match csp {
            tauri_utils::config::Csp::Policy(p) => p,
            tauri_utils::config::Csp::DirectiveMap(m) => m.0,
        };
        *manager.last_csp_base.lock().unwrap() = Some(p.clone());
        let out = manager.csp_out.lock().unwrap().clone();
        if out.is_empty() {
            tauri_utils::config::CspDirectiveMap(p)
        } else {
            tauri_utils::config::CspDirectiveMap(out)
        }
    }
}

pub extern crate tauri_utils;

impl<R: Runtime> Assets<R> for tauri_utils::assets::EmbeddedAssets {
    fn get(&self, key: &tauri_utils::assets::AssetKey) -> Option<std::borrow::Cow<'_, [u8]>> {
        self.0.get(&key.0).map(|v| std::borrow::Cow::Borrowed(v.as_slice()))
    }
}

pub use tauri_utils::assets::EmbeddedAssets;

// Include unmodified tauri 2.12.7 protocol/{mod,tauri,asset,isolation}.rs!
#[path = "../../tauri-2.12.7/src/protocol/mod.rs"]
pub mod protocol;

// Minimal xorshift64 PRNG for deterministic test generation.
struct Rng(u64);
impl Rng {
    fn next(&mut self) -> u64 {
        let mut x = self.0;
        x ^= x << 13;
        x ^= x >> 7;
        x ^= x << 17;
        self.0 = x;
        x
    }
    fn usize(&mut self, n: usize) -> usize {
        (self.next() as usize) % n
    }
}

// Pure-Rust SHA-256 (FIPS 180-4) so we don't need an extra crate.
fn sha256_hex(data: &[u8]) -> String {
    const K: [u32; 64] = [
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
        0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
        0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
        0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
        0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
        0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
        0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
    ];
    let mut h: [u32; 8] = [
        0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
    ];
    let bit_len = (data.len() as u64) * 8;
    let mut msg = data.to_vec();
    msg.push(0x80);
    while msg.len() % 64 != 56 {
        msg.push(0);
    }
    msg.extend_from_slice(&bit_len.to_be_bytes());
    for chunk in msg.chunks(64) {
        let mut w = [0u32; 64];
        for i in 0..16 {
            w[i] = u32::from_be_bytes([chunk[4*i], chunk[4*i+1], chunk[4*i+2], chunk[4*i+3]]);
        }
        for i in 16..64 {
            let s0 = w[i-15].rotate_right(7) ^ w[i-15].rotate_right(18) ^ (w[i-15] >> 3);
            let s1 = w[i-2].rotate_right(17) ^ w[i-2].rotate_right(19) ^ (w[i-2] >> 10);
            w[i] = w[i-16].wrapping_add(s0).wrapping_add(w[i-7]).wrapping_add(s1);
        }
        let [mut a, mut b, mut c, mut d, mut e, mut f, mut g, mut hh] = h;
        for i in 0..64 {
            let s1 = e.rotate_right(6) ^ e.rotate_right(11) ^ e.rotate_right(25);
            let ch = (e & f) ^ ((!e) & g);
            let temp1 = hh.wrapping_add(s1).wrapping_add(ch).wrapping_add(K[i]).wrapping_add(w[i]);
            let s0 = a.rotate_right(2) ^ a.rotate_right(13) ^ a.rotate_right(22);
            let maj = (a & b) ^ (a & c) ^ (b & c);
            let temp2 = s0.wrapping_add(maj);
            hh = g; g = f; f = e; e = d.wrapping_add(temp1);
            d = c; c = b; b = a; a = temp1.wrapping_add(temp2);
        }
        h[0] = h[0].wrapping_add(a); h[1] = h[1].wrapping_add(b);
        h[2] = h[2].wrapping_add(c); h[3] = h[3].wrapping_add(d);
        h[4] = h[4].wrapping_add(e); h[5] = h[5].wrapping_add(f);
        h[6] = h[6].wrapping_add(g); h[7] = h[7].wrapping_add(hh);
    }
    h.iter().map(|v| format!("{v:08x}")).collect()
}

fn resp_headers(resp: &http::Response<std::borrow::Cow<'static, [u8]>>) -> Vec<(String, String)> {
    resp.headers()
        .iter()
        .map(|(k, v)| (k.as_str().to_string(), v.to_str().unwrap_or("<non-utf8>").to_string()))
        .collect()
}

fn normalize_boundary(headers: &mut Vec<(String, String)>, body: &[u8]) -> (Option<String>, Vec<u8>) {
    let mut boundary = None;
    for (k, v) in headers.iter_mut() {
        if k.eq_ignore_ascii_case("content-type") {
            if let Some(b) = v.strip_prefix("multipart/byteranges; boundary=") {
                boundary = Some(b.to_string());
                *v = "multipart/byteranges; boundary=<BOUNDARY>".to_string();
            }
        }
    }
    if let Some(ref b) = boundary {
        let bs = b.as_bytes();
        let mut out = Vec::with_capacity(body.len());
        let mut i = 0;
        while i < body.len() {
            if i + bs.len() <= body.len() && &body[i..i+bs.len()] == bs {
                out.extend_from_slice(b"<BOUNDARY>");
                i += bs.len();
            } else {
                out.push(body[i]);
                i += 1;
            }
        }
        (boundary, out)
    } else {
        (None, body.to_vec())
    }
}

fn hex_encode(b: &[u8]) -> String {
    b.iter().map(|x| format!("{x:02x}")).collect()
}

fn main() {
    let out_dir = PathBuf::from("../../fixtures");
    std::fs::create_dir_all(&out_dir).unwrap();

    let mut rng = Rng(0xDEADBEEF_CAFEBABE);

    // 1. http-range 0.1.5
    {
        let mut f = io::BufWriter::new(std::fs::File::create(out_dir.join("http_range.jsonl")).unwrap());
        let sizes: Vec<u64> = vec![
            0, 1, 2, 5, 10, 11, 20, 200, 8191, 8192, 8193, 10000, 1_024_000, 1_024_001,
            (1u64 << 32) + 8192, u64::MAX - 1, u64::MAX,
        ];
        let mut headers: Vec<String> = vec![
            "", "foo", "bytes=", "Bytes=0-1", "bytes=7", "bytes= 7 ", "bytes=1-", "bytes=5-4",
            "bytes=--6", "bytes=--0", "bytes=---0", "bytes=-6", "bytes=6-", "bytes=-6-",
            "bytes=-0", "bytes=-1", "bytes=0-2,5-4", "bytes=2-5,4-3", "bytes=--5,4--3",
            "bytes=A-", "bytes=A- ", "bytes=A-Z", "bytes= -Z", "bytes=5-Z",
            "bytes=Ran-dom, garbage", "bytes=0x01-0x02", "bytes=         ", "bytes= , , ,   ",
            "bytes=\t0\t-\t5\t", "bytes=\r0-5", "bytes=0-5\n", "bytes=0-5\x0b", "bytes=0-5\x0c",
            "bytes=0-9", "bytes=0-", "bytes=5-", "bytes=0-20", "bytes=15-,0-5", "bytes=1-2,5-",
            "bytes=-2 , 7-", "bytes=0-0 ,2-2, 7-", "bytes=-5", "bytes=-15", "bytes=0-499",
            "bytes=500-999", "bytes=-500", "bytes=9500-", "bytes=0-0,-1",
            "bytes=500-600,601-999", "bytes=500-700,601-999",
            "bytes=   1 -2   ,  4- 5, 7 - 8 , ,,", "bytes=50-60,2-3", "bytes=50-60,-5",
            "bytes=50-60,7-", "bytes=50-60,20-", "bytes=50-60,20-,3-4", "bytes=9-20,-5",
            "bytes=15-20,-0", "bytes=1-2,bytes=3-4", "bytes=1-2,blergh=3-4",
            "blergh=1-2,bytes=3-4", "bytes=0-99999999999999999999999999999999999999999999",
            "bytes=18446744073709551615-18446744073709551615",
            "bytes=18446744073709551616-18446744073709551616",
            "bytes=-18446744073709551615", "bytes=-18446744073709551616",
            "bytes=0-18446744073709551614", "bytes=0-18446744073709551615",
            "bytes=4294967296-4294975487", "bytes=4294967295-", "bytes=+0-1", "bytes=0-+1",
            "bytes=000-005", "bytes=-000", "bytes=-001", "bytes=0-0,0-0,0-0",
            "bytes= , 0-0 , ", "bytes=0-1-", "bytes=1-2-3",
        ].into_iter().map(String::from).collect();

        // Add 200 generated range headers.
        let tokens = ["", "0", "1", "5", "9", "10", "11", "8191", "8192", "1024000", "4294967296", "18446744073709551615", "18446744073709551616", "x", " ", "\t", "-"];
        for _ in 0..200 {
            let nparts = 1 + rng.usize(3);
            let mut parts = Vec::new();
            for _ in 0..nparts {
                let a = tokens[rng.usize(tokens.len())];
                let sep = if rng.usize(6) == 0 { "" } else { "-" };
                let b = tokens[rng.usize(tokens.len())];
                let ws1 = if rng.usize(3) == 0 { " " } else { "" };
                let ws2 = if rng.usize(3) == 0 { "\t" } else { "" };
                parts.push(format!("{ws1}{a}{sep}{b}{ws2}"));
            }
            let prefix = if rng.usize(10) == 0 { "items=" } else { "bytes=" };
            headers.push(format!("{prefix}{}", parts.join(",")));
        }

        let mut count = 0usize;
        for h in &headers {
            for &sz in &sizes {
                // Skip exact u64::MAX when header produces 0..u64::MAX+1? No, Rust won't overflow here,
                // wait: http-range does `end - start + 1` which overflows on 0-18446744073709551615 with size=MAX!
                if sz == u64::MAX && (h.contains("18446744073709551615") || h.contains("0-18446744073709551614")) {
                    continue;
                }
                let res = http_range::HttpRange::parse(h, sz);
                let rec = match res {
                    Ok(rs) => {
                        let arr: Vec<[u64; 2]> = rs.iter().map(|r| [r.start, r.length]).collect();
                        serde_json::json!({"h": h, "s": sz, "ok": true, "r": arr})
                    }
                    Err(http_range::HttpRangeParseError::InvalidRange) => {
                        serde_json::json!({"h": h, "s": sz, "ok": false, "e": "invalid"})
                    }
                    Err(http_range::HttpRangeParseError::NoOverlap) => {
                        serde_json::json!({"h": h, "s": sz, "ok": false, "e": "no_overlap"})
                    }
                };
                writeln!(f, "{rec}").unwrap();
                count += 1;
            }
        }
        eprintln!("http_range rows: {count}");
    }

    // 2. protocol::mod (EncodeURIComponent + Origin)
    {
        let mut f = io::BufWriter::new(std::fs::File::create(out_dir.join("protocol_mod.jsonl")).unwrap());
        let mut inputs = vec![
            "".to_string(),
            "aZ09-_.!~*'() /\\?#&%+é".to_string(),
            "hello world".to_string(),
            "🚀🐱‍👤\u{2028}\u{2029}\0\n\r\t".to_string(),
            "한글/日本語/العربية/עברית".to_string(),
        ];
        for cp in 0u32..=127 {
            inputs.push(char::from_u32(cp).unwrap().to_string());
        }
        let alphabet: Vec<char> = "aAzZ09-_.!~*'() /\\?#&%+:;=@[]{}<>\"^`|,\u{00e9}\u{2028}\u{2029}\u{d7ff}\u{1f680}".chars().collect();
        for _ in 0..250 {
            let len = rng.usize(24);
            let s: String = (0..len).map(|_| alphabet[rng.usize(alphabet.len())]).collect();
            inputs.push(s);
        }
        let mut count = 0usize;
        for s in &inputs {
            let enc = percent_encoding::utf8_percent_encode(s, protocol::ENCODE_URI_COMPONENT).to_string();
            writeln!(f, "{}", serde_json::json!({"kind": "encode", "in": s, "out": enc})).unwrap();
            count += 1;
        }
        for scheme in ["tauri", "asset", "ipc", "custom-1"] {
            for use_https in [false, true] {
                let got = protocol::origin(scheme, use_https);
                writeln!(f, "{}", serde_json::json!({"kind": "origin", "scheme": scheme, "https": use_https, "out": got})).unwrap();
                count += 1;
            }
        }
        eprintln!("protocol_mod rows: {count}");
    }

    // 3. protocol::tauri
    {
        let mut f = io::BufWriter::new(std::fs::File::create(out_dir.join("protocol_tauri.jsonl")).unwrap());
        let uris = [
            "tauri://localhost/",
            "tauri://localhost/index.html",
            "tauri://localhost/index.html?a=1&b=2",
            "tauri://localhost/index.html#frag",
            "tauri://localhost/index.html?a=1#frag",
            "tauri://localhost/index.html#frag?a=1",
            "tauri://localhost/a%20b/c.js?v=1",
            "tauri://localhost/../secret",
            "tauri://localhost",
            "https://tauri.localhost/index.html",
            "http://tauri.localhost/index.html?x=1",
            "custom://other/foo",
            "tauri://localhost/missing",
        ];
        let mut count = 0usize;
        for uri in uris {
            for hdr_mode in [0u8, 1u8] {
                for csp_mode in [false, true] {
                    for hook in [false, true] {
                        let sec_headers = if hdr_mode == 1 {
                            Some(vec![("X-Custom".to_string(), "1".to_string()), ("X-Second".to_string(), "two".to_string())])
                        } else {
                            None
                        };
                        let mgr = Arc::new(manager::AppManager::<MockRuntime>::new(sec_headers));
                        for p in ["/", "/index.html", "/a%20b/c.js", "/../secret", ""] {
                            mgr.assets.lock().unwrap().insert(
                                p.to_string(),
                                Ok(AssetResult {
                                    bytes: format!("body:{p}").into_bytes(),
                                    mime_type: "text/html".to_string(),
                                    csp_header: if csp_mode { Some("default-src 'self'".to_string()) } else { None },
                                }),
                            );
                        }
                        let handler_cb: Option<Box<webview::WebResourceRequestHandler>> = if hook {
                            Some(Box::new(|_req, resp| {
                                resp.headers_mut().insert("x-hook", http::HeaderValue::from_static("yes"));
                            }))
                        } else {
                            None
                        };
                        let h = protocol::tauri::get(mgr.clone(), "http://tauri.localhost".to_string(), handler_cb);
                        let req = http::Request::builder().uri(uri).body(Vec::new()).unwrap();
                        let (responder, out) = webview::UriSchemeResponder::new();
                        h((), req, responder);
                        let resp = out.lock().unwrap().take().unwrap();
                        let call = mgr.last_get_asset_call.lock().unwrap().take();
                        let rec = serde_json::json!({
                            "uri": uri,
                            "hdr_mode": hdr_mode,
                            "csp": csp_mode,
                            "hook": hook,
                            "asset_call": call,
                            "status": resp.status().as_u16(),
                            "headers": resp_headers(&resp),
                            "body": String::from_utf8_lossy(resp.body()).to_string(),
                        });
                        writeln!(f, "{rec}").unwrap();
                        count += 1;
                    }
                }
            }
        }
        eprintln!("protocol_tauri rows: {count}");
    }

    // 4. protocol::isolation
    {
        let mut f = io::BufWriter::new(std::fs::File::create(out_dir.join("protocol_isolation.jsonl")).unwrap());
        let paths = [
            "isolation://localhost/",
            "isolation://localhost//",
            "isolation://localhost///",
            "isolation://localhost",
            "isolation://localhost/index.html",
            "isolation://localhost/xindex.html",
            "isolation://localhost/xindex.html/",
            "isolation://localhost//xindex.html//",
            "isolation://localhost/a/index.html",
            "isolation://localhost/%69ndex.html",
            "isolation://localhost/x%69ndex.html",
            "isolation://localhost/%FFindex.html",
            "isolation://localhost/x%20index.html",
            "isolation://localhost/index.html?a=1#b",
            "isolation://localhost/xindex.html?a=1#b",
            "isolation://localhost/a",
            "isolation://localhost/%E2%82",
            "isolation://localhost/x%E2%82",
            "isolation://localhost/x%C0%AF",
            "isolation://localhost/x%ED%A0%80",
            "isolation://localhost/x%F4%90%80%80",
            "isolation://localhost/../index.html",
            "isolation://localhost/x../index.html",
            "isolation://localhost/a%2Fb",
            "isolation://localhost/%2F",
            "isolation://localhost/%2F%2F",
            "isolation://localhost/x%69%6E%64%65%78%2E%68%74%6D%6C",
            "isolation:foo",
        ];
        let mut count = 0usize;
        for uri in paths {
            for asset_mode in [0u8, 1u8, 2u8] {
                // 0 = present normal, 1 = missing, 2 = RENDER_ERROR
                for use_https in [false, true] {
                    for hdr_mode in [0u8, 1u8] {
                        let sec_headers = if hdr_mode == 1 {
                            Some(vec![("X-Iso".to_string(), "ok".to_string())])
                        } else {
                            None
                        };
                        let mgr = Arc::new(manager::AppManager::<MockRuntime>::new(sec_headers));
                        *mgr.csp_out.lock().unwrap() = "default-src 'none'; frame-src test".to_string();
                        let mut map = HashMap::new();
                        if asset_mode == 0 {
                            map.insert("index.html".to_string(), b"<html>ok</html>".to_vec());
                        } else if asset_mode == 2 {
                            map.insert("index.html".to_string(), b"RENDER_ERROR".to_vec());
                        }
                        let assets = Arc::new(EmbeddedAssets(map));
                        let key = [0x42u8; 32];
                        let h = protocol::isolation::get(
                            mgr.clone(),
                            "tauri",
                            assets,
                            key,
                            "http://tauri.localhost".to_string(),
                            use_https,
                        );
                        let req = http::Request::builder().uri(uri).body(Vec::new()).unwrap();
                        let (responder, out) = webview::UriSchemeResponder::new();
                        h((), req, responder);
                        let resp = out.lock().unwrap().take().unwrap();
                        let base_csp = mgr.last_csp_base.lock().unwrap().take();
                        let rec = serde_json::json!({
                            "uri": uri,
                            "asset_mode": asset_mode,
                            "https": use_https,
                            "hdr_mode": hdr_mode,
                            "base_csp": base_csp,
                            "status": resp.status().as_u16(),
                            "headers": resp_headers(&resp),
                            "body": String::from_utf8_lossy(resp.body()).to_string(),
                        });
                        writeln!(f, "{rec}").unwrap();
                        count += 1;
                    }
                }
            }
        }
        eprintln!("protocol_isolation rows: {count}");
    }

    // 5. protocol::asset (real temp files including >4 GiB sparse file!)
    {
        let tmp_dir = PathBuf::from("../../tmpfiles");
        let _ = std::fs::remove_dir_all(&tmp_dir);
        std::fs::create_dir_all(&tmp_dir).unwrap();

        let make_pattern = |len: usize| -> Vec<u8> {
            (0..len).map(|i| ((i * 31 + 7) & 0xFF) as u8).collect()
        };

        let f_empty = tmp_dir.join("empty.bin");
        std::fs::write(&f_empty, b"").unwrap();
        let f_100 = tmp_dir.join("f100.bin");
        std::fs::write(&f_100, make_pattern(100)).unwrap();
        let f_8191 = tmp_dir.join("f8191.bin");
        std::fs::write(&f_8191, make_pattern(8191)).unwrap();
        let f_8192 = tmp_dir.join("f8192.bin");
        std::fs::write(&f_8192, make_pattern(8192)).unwrap();
        let f_8193 = tmp_dir.join("f8193.bin");
        std::fs::write(&f_8193, make_pattern(8193)).unwrap();
        let f_max = tmp_dir.join("fmax.bin");
        std::fs::write(&f_max, make_pattern(1_024_000)).unwrap();
        let f_over = tmp_dir.join("fover.bin");
        std::fs::write(&f_over, make_pattern(1_024_050)).unwrap();
        let f_big = tmp_dir.join("fbig.bin");
        std::fs::write(&f_big, make_pattern(2_500_000)).unwrap();
        let f_sparse = tmp_dir.join("sparse_4g.bin");
        let sparse_len: u64 = (1u64 << 32) + 8192;
        {
            use std::io::Seek;
            let mut sf = std::fs::File::create(&f_sparse).unwrap();
            sf.write_all(b"START-MARKER-0123456789").unwrap();
            sf.seek(io::SeekFrom::Start((1u64 << 32) - 16)).unwrap();
            sf.write_all(b"CROSS-4G-BOUNDARY-MARKER-ABCDEF").unwrap();
            sf.seek(io::SeekFrom::Start(sparse_len - 16)).unwrap();
            sf.write_all(b"END-OF-SPARSE-4G").unwrap();
            sf.set_len(sparse_len).unwrap();
        }
        let f_dir = tmp_dir.join("subdir");
        std::fs::create_dir_all(&f_dir).unwrap();
        let f_missing = tmp_dir.join("does_not_exist.bin");
        let f_denied = tmp_dir.join("DENIED_SENTINEL.bin");
        let f_unsafe = tmp_dir.join("UNSAFE_SENTINEL.bin");
        let f_dotdot = tmp_dir.join("sub").join("..").join("f100.bin");

        let mut f = io::BufWriter::new(std::fs::File::create(out_dir.join("protocol_asset.jsonl")).unwrap());
        let scope = scope::fs::Scope::new_with_denied(vec![]);
        let h = protocol::asset::get(scope, "http://tauri.localhost".to_string());

        let enc_path = |p: &Path| -> String {
            percent_encoding::percent_encode(
                p.to_string_lossy().as_bytes(),
                percent_encoding::NON_ALPHANUMERIC,
            ).to_string()
        };

        let files: Vec<(&str, PathBuf)> = vec![
            ("empty", f_empty.clone()),
            ("f100", f_100.clone()),
            ("f8191", f_8191.clone()),
            ("f8192", f_8192.clone()),
            ("f8193", f_8193.clone()),
            ("fmax", f_max.clone()),
            ("fover", f_over.clone()),
            ("fbig", f_big.clone()),
            ("dir", f_dir.clone()),
            ("missing", f_missing.clone()),
            ("denied", f_denied.clone()),
            ("unsafe", f_unsafe.clone()),
            ("dotdot", f_dotdot.clone()),
        ];

        let ranges: Vec<Option<Vec<u8>>> = vec![
            None,
            Some(b"".to_vec()),
            Some(b"bytes=".to_vec()),
            Some(b"bytes= , , ".to_vec()),
            Some(b"invalid".to_vec()),
            Some(b"bytes=0-0".to_vec()),
            Some(b"bytes=0-9".to_vec()),
            Some(b"bytes=10-19".to_vec()),
            Some(b"bytes=0-8191".to_vec()),
            Some(b"bytes=0-1023999".to_vec()),
            Some(b"bytes=0-1024000".to_vec()),
            Some(b"bytes=0-99999999".to_vec()),
            Some(b"bytes=5-".to_vec()),
            Some(b"bytes=-1".to_vec()),
            Some(b"bytes=-0".to_vec()),
            Some(b"bytes=-10".to_vec()),
            Some(b"bytes=-99999999".to_vec()),
            Some(b"bytes=99999999-".to_vec()),
            Some(b"bytes=5-4".to_vec()),
            Some(b"bytes=0-2,5-4".to_vec()),
            Some(b"bytes=0-9, 20-29".to_vec()),
            Some(b"bytes=0-9, 999999-9999999".to_vec()),
            Some(b"bytes=999999-9999999, 0-9".to_vec()),
            Some(b"bytes=0-2000000, 10-20".to_vec()),
            Some(b"bytes=0-0, 1-1, 2-2".to_vec()),
            Some(vec![0xff, 0xfe]),
        ];

        let mut count = 0usize;
        for (tag, path) in &files {
            let uri_path = enc_path(path);
            for method in ["GET", "HEAD"] {
                for r in &ranges {
                    if *tag == "dir" && r.is_some() { continue; }
                    let mut b = http::Request::builder()
                        .method(method)
                        .uri(format!("asset://localhost/{uri_path}?q=1#frag"));
                    if let Some(rv) = r {
                        b = b.header("range", http::HeaderValue::from_bytes(rv).unwrap());
                    }
                    let req = b.body(Vec::new()).unwrap();
                    let (responder, out) = webview::UriSchemeResponder::new();
                    h((), req, responder);
                    let resp = out.lock().unwrap().take().unwrap();
                    let mut hdrs = resp_headers(&resp);
                    let (boundary, norm_body) = normalize_boundary(&mut hdrs, resp.body());
                    let boundary_ok = boundary.as_ref().map(|s| !s.is_empty() && s.len() <= 60 && s.bytes().all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))).unwrap_or(true);
                    let rec = serde_json::json!({
                        "file": tag,
                        "method": method,
                        "range_hex": r.as_ref().map(|v| hex_encode(v)),
                        "status": resp.status().as_u16(),
                        "headers": hdrs,
                        "boundary_ok": boundary_ok,
                        "body_len": norm_body.len(),
                        "body_sha256": sha256_hex(&norm_body),
                    });
                    writeln!(f, "{rec}").unwrap();
                    count += 1;
                }
            }
        }

        // Sparse >4 GiB file cases (never full GET — only HEAD and targeted ranges!).
        let sparse_uri = enc_path(&f_sparse);
        let sparse_cases: Vec<(&str, Option<&str>)> = vec![
            ("HEAD", None),
            ("GET", Some("bytes=0-31")),
            ("GET", Some("bytes=0-")),
            ("GET", Some("bytes=4294967280-4294967315")),
            ("GET", Some("bytes=4294975472-4294975487")),
            ("GET", Some("bytes=4294975487-4294975487")),
            ("GET", Some("bytes=4294975488-")),
            ("GET", Some("bytes=-16")),
            ("GET", Some("bytes=-2000000")),
            ("GET", Some("bytes=0-15, 4294967280-4294967310, 4294975472-4294975487")),
            ("GET", Some("bytes=4294975488-4294975500")),
            ("HEAD", Some("bytes=4294975488-")),
            ("HEAD", Some("bytes=0-10")),
        ];
        for (method, r) in sparse_cases {
            let mut b = http::Request::builder()
                .method(method)
                .uri(format!("asset://localhost/{sparse_uri}"));
            if let Some(rv) = r {
                b = b.header("range", rv);
            }
            let req = b.body(Vec::new()).unwrap();
            let (responder, out) = webview::UriSchemeResponder::new();
            h((), req, responder);
            let resp = out.lock().unwrap().take().unwrap();
            let mut hdrs = resp_headers(&resp);
            let (boundary, norm_body) = normalize_boundary(&mut hdrs, resp.body());
            let boundary_ok = boundary.as_ref().map(|s| !s.is_empty() && s.len() <= 60 && s.bytes().all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))).unwrap_or(true);
            let rec = serde_json::json!({
                "file": "sparse_4g",
                "method": method,
                "range_hex": r.map(|v| hex_encode(v.as_bytes())),
                "status": resp.status().as_u16(),
                "headers": hdrs,
                "boundary_ok": boundary_ok,
                "body_len": norm_body.len(),
                "body_sha256": sha256_hex(&norm_body),
            });
            writeln!(f, "{rec}").unwrap();
            count += 1;
        }

        // Empty authority-form path (`asset:foo`).
        {
            let req = http::Request::builder().uri(http::Uri::from_static("asset:foo")).body(Vec::new()).unwrap();
            let (responder, out) = webview::UriSchemeResponder::new();
            h((), req, responder);
            let resp = out.lock().unwrap().take().unwrap();
            let rec = serde_json::json!({
                "file": "empty_uri",
                "method": "GET",
                "range_hex": serde_json::Value::Null,
                "status": resp.status().as_u16(),
                "headers": resp_headers(&resp),
                "boundary_ok": true,
                "body_len": resp.body().len(),
                "body_sha256": sha256_hex(resp.body()),
            });
            writeln!(f, "{rec}").unwrap();
            count += 1;
        }

        // Invalid UTF-8 percent-encoded paths passed to SafePathBuf (testing decode_utf8_lossy).
        for raw_enc in ["%C0%AF", "%E2%82", "%ED%A0%80", "%F4%90%80%80", "%FF%FE", "%E2%82%AC", "a%E2%82b"] {
            let req = http::Request::builder().uri(format!("asset://localhost/{raw_enc}")).body(Vec::new()).unwrap();
            let (responder, out) = webview::UriSchemeResponder::new();
            h((), req, responder);
            let resp = out.lock().unwrap().take().unwrap();
            let rec = serde_json::json!({
                "file": format!("enc:{raw_enc}"),
                "method": "GET",
                "range_hex": serde_json::Value::Null,
                "status": resp.status().as_u16(),
                "headers": resp_headers(&resp),
                "boundary_ok": true,
                "body_len": resp.body().len(),
                "body_sha256": sha256_hex(resp.body()),
            });
            writeln!(f, "{rec}").unwrap();
            count += 1;
        }

        let _ = std::fs::remove_dir_all(&tmp_dir);
        eprintln!("protocol_asset rows: {count}");
    }

    // 6. ipc::format_callback
    {
        let mut f = io::BufWriter::new(std::fs::File::create(out_dir.join("format_callback.jsonl")).unwrap());
        let mut count = 0usize;

        let t_min = "T".repeat(10_240);
        let t_min_m1 = "T".repeat(10_239);
        let t_min_p1 = "T".repeat(10_241);
        let raw_inputs: Vec<(u32, String)> = vec![
            (0, "null".into()),
            (1, "true".into()),
            (2, "false".into()),
            (3, "5".into()),
            (4, "-0.0".into()),
            (5, "\"\"".into()),
            (6, "\"hello'world\\\\\\n<>&\"".into()),
            (7, "\"\u{2028}\u{2029}\"".into()),
            (8, "\"\\u2028\\u2029\"".into()),
            (9, "\"\\uD800\"".into()),
            (10, "\"\\uDC00\"".into()),
            (11, "\"\\uD800\\uDC00\"".into()),
            (12, "{ \"x\": [1, 2, 3] }".into()),
            (13, "  {\"a\":1}  ".into()),
            (14, "\t\n[1,2,3]\r\n".into()),
            (15, format!("\"{t_min}\"")),
            (16, format!("{{\"a\":\"{t_min}\"}}")),
            (17, format!("{{\"value\":\"{t_min}\"}}")),
            (18, format!("{{\"a\":\"{}\"}}", "x".repeat(10_234))), // len == 10240 exact!
            (19, format!("{{\"a\":\"{}\"}}", "x".repeat(10_235))), // len == 10241 exact!
            (20, format!("[\"{}\"]", "x".repeat(10_236))), // len == 10240 exact!
            (21, format!("[\"{}\"]", "x".repeat(10_237))), // len == 10241 exact!
            (22, format!("  {{\"a\":\"{}\"}}  ", "x".repeat(10_235))), // padded > 10240
            (23, format!("  {{\"a\":\"{}\"}}  ", "x".repeat(10_234))), // trimmed == 10240
            (24, format!("{{\"a\":\"don't\\\\forget\\u2028{}\u{2028}\u{2029}\"}}", "z".repeat(10_240))),
            (25, format!("{{\"a\":\"{}\"}}", t_min_m1)),
            (26, format!("{{\"a\":\"{}\"}}", t_min_p1)),
            (27, format!("{{\"a\":\"\\uD800{}\"}}", "q".repeat(10_240))),
            (28, r#"{"test":"don\\🚀🐱‍👤\\'t forget to escape me!🚀🐱‍👤","te🚀🐱‍👤st2":"don't forget to escape me!","test3":"\\🚀🐱‍👤\\\\'''\\\\🚀🐱‍👤\\\\🚀🐱‍👤\\'''''"}"#.into()),
            (29, "".into()),
            (30, "   ".into()),
            (31, "{bad}".into()),
            (32, "[1,]".into()),
            (33, "01".into()),
            (34, "'single'".into()),
            (35, "\"\n\"".into()),
            (36, "{\"a\":1} trailing".into()),
            (37, "{\"a\":\"\\u2028\\\\u2028\\\\\\u2028\"}".into()),
            (38, format!("{{\"a\":\"\\\\u2028{}\"}}", "b".repeat(10_240))),
            (39, format!("{{\"a\":\"{}\"}}", "🚀".repeat(2600))),
            (40, "1e1000".into()),
            (41, "1e-1000".into()),
            (42, "\u{feff}null".into()),
            (43, "{\"a\": NaN}".into()),
            (44, "undefined".into()),
        ];

        for (id, raw) in &raw_inputs {
            let res = ipc::format_callback::format_raw(ipc::CallbackFn(*id), raw.clone());
            let rec = match res {
                Ok(out) => serde_json::json!({"kind": "format_raw", "id": id, "in": raw, "ok": true, "out": out}),
                Err(_) => serde_json::json!({"kind": "format_raw", "id": id, "in": raw, "ok": false}),
            };
            writeln!(f, "{rec}").unwrap();
            count += 1;
        }

        // Also test escape_json_parse directly with freeze=false and freeze=true.
        for (idx, raw) in raw_inputs.iter().enumerate() {
            if let Ok(rv) = serde_json::value::RawValue::from_string(raw.1.clone()) {
                for freeze in [false, true] {
                    let opts = serialize_to_javascript::Options { freeze, buf: 0 };
                    let out = serialize_to_javascript::Serialized::new(&rv, &opts).into_string();
                    writeln!(f, "{}", serde_json::json!({"kind": "escape", "id": idx as u32, "freeze": freeze, "in": rv.get(), "out": out})).unwrap();
                    count += 1;
                }
            }
        }

        // Generate 300 random JSON string values formatted via format(cb, &s) (tests serde_json escaping!).
        let chars: Vec<char> = [
            'a', 'Z', '0', '"', '\'', '\\', '/', '<', '>', '&', '\n', '\r', '\t', '\x08', '\x0c',
            '\x00', '\x1f', '\x7f', '\u{00e9}', '\u{2028}', '\u{2029}', '\u{d7ff}', '\u{e000}', '\u{1f680}',
        ].to_vec();
        for i in 0..300u32 {
            let len = rng.usize(40);
            let s: String = (0..len).map(|_| chars[rng.usize(chars.len())]).collect();
            let out = ipc::format_callback::format(ipc::CallbackFn(i), &s).unwrap();
            writeln!(f, "{}", serde_json::json!({"kind": "format_str", "id": i, "in": s, "out": out})).unwrap();
            count += 1;
        }

        eprintln!("format_callback rows: {count}");
    }
}
