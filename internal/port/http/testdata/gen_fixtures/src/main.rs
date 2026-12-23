// Generates deterministic JSON differential test fixtures from the exact
// published Rust http 1.5.0 crate. Zero extra crates beyond http.
//
// Run with:
//   cargo run --release > ../rust_http_1_5_0_fixtures.json

use std::fmt::Write as _;

use http::header::{HeaderMap, HeaderName, HeaderValue};
use http::uri::{Authority, PathAndQuery, Scheme, Uri};
use http::{Method, Request, Response, StatusCode};

fn json_str(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 2);
    out.push('"');
    for ch in s.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => {
                let _ = write!(out, "\\u{:04x}", c as u32);
            }
            c => out.push(c),
        }
    }
    out.push('"');
    out
}

fn json_opt_str(v: Option<&str>) -> String {
    match v {
        Some(s) => json_str(s),
        None => "null".to_string(),
    }
}

fn json_bytes_array(b: &[u8]) -> String {
    // Compact run-length encoding for long inputs (e.g. 65KB header/URI tests):
    // single bytes are integers, runs of >= 8 identical bytes are [byte, count].
    let mut out = String::from("[");
    let mut i = 0;
    let mut first = true;
    while i < b.len() {
        let mut j = i + 1;
        while j < b.len() && b[j] == b[i] {
            j += 1;
        }
        if !first {
            out.push(',');
        }
        first = false;
        let run = j - i;
        if run >= 8 {
            let _ = write!(out, "[{},{}]", b[i], run);
            i = j;
        } else {
            let _ = write!(out, "{}", b[i]);
            i += 1;
        }
    }
    out.push(']');
    out
}

fn main() {
    let mut out = String::new();
    out.push_str("{\n");

    // 1. Methods
    let mut method_inputs: Vec<Vec<u8>> = vec![
        b"".to_vec(),
        b"GET".to_vec(),
        b"POST".to_vec(),
        b"PUT".to_vec(),
        b"DELETE".to_vec(),
        b"HEAD".to_vec(),
        b"OPTIONS".to_vec(),
        b"CONNECT".to_vec(),
        b"PATCH".to_vec(),
        b"TRACE".to_vec(),
        b"QUERY".to_vec(),
        b"get".to_vec(),
        b"PoSt".to_vec(),
        b"WOW".to_vec(),
        b"wOw!!".to_vec(),
        b"!#$%&'*+-.^_`|~".to_vec(),
        vec![b'A'; 15],
        vec![b'A'; 16],
        b"This_is_a_very_long_method.It_is_valid_but_unlikely.".to_vec(),
        b"GET ".to_vec(),
        b" GET".to_vec(),
        b"G/T".to_vec(),
        b"G:T".to_vec(),
        b"G\r\nT".to_vec(),
        vec![0x10],
        vec![0x7f],
        vec![0xc0],
        vec![0xe2, 0x84, 0xaa], // Kelvin sign
    ];
    for i in 0..10 {
        method_inputs.push(format!("X-CUSTOM-{i}").into_bytes());
    }

    out.push_str("  \"methods\": [\n");
    for (i, input) in method_inputs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match Method::from_bytes(input) {
            Ok(m) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":true,\"str\":{},\"safe\":{},\"idempotent\":{}}}",
                    json_bytes_array(input),
                    json_str(m.as_str()),
                    m.is_safe(),
                    m.is_idempotent()
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":false,\"err\":{}}}",
                    json_bytes_array(input),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 2. Status codes (u16)
    let status_u16s: Vec<u16> = vec![
        0, 1, 99, 100, 101, 102, 103, 199, 200, 201, 202, 203, 204, 205, 206, 207, 208, 226, 299,
        300, 301, 302, 303, 304, 305, 306, 307, 308, 399, 400, 401, 402, 403, 404, 405, 406, 407,
        408, 409, 410, 411, 412, 413, 414, 415, 416, 417, 418, 421, 422, 423, 424, 425, 426, 428,
        429, 431, 451, 499, 500, 501, 502, 503, 504, 505, 506, 507, 508, 510, 511, 599, 600, 777,
        999, 1000, 65535,
    ];
    out.push_str("  \"status_u16\": [\n");
    for (i, &code) in status_u16s.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match StatusCode::from_u16(code) {
            Ok(sc) => {
                let _ = write!(
                    out,
                    "    {{\"code\":{},\"ok\":true,\"str\":{},\"display\":{},\"reason\":{},\"info\":{},\"success\":{},\"redir\":{},\"client_err\":{},\"server_err\":{}}}",
                    code,
                    json_str(sc.as_str()),
                    json_str(&sc.to_string()),
                    json_opt_str(sc.canonical_reason()),
                    sc.is_informational(),
                    sc.is_success(),
                    sc.is_redirection(),
                    sc.is_client_error(),
                    sc.is_server_error()
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"code\":{},\"ok\":false,\"err\":{}}}",
                    code,
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 3. Status codes (str/bytes)
    let status_strs: Vec<&str> = vec![
        "", "2", "20", "099", "000", "100", "200", "203", "404", "599", "600", "999", "1000",
        " 200", "200 ", "+200", "-200", "2a0", "abc",
    ];
    out.push_str("  \"status_str\": [\n");
    for (i, &s) in status_strs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match s.parse::<StatusCode>() {
            Ok(sc) => {
                let _ = write!(
                    out,
                    "    {{\"input\":{},\"ok\":true,\"code\":{}}}",
                    json_str(s),
                    sc.as_u16()
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"input\":{},\"ok\":false,\"err\":{}}}",
                    json_str(s),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 4. Header names
    let header_name_inputs: Vec<Vec<u8>> = vec![
        b"".to_vec(),
        b"content-type".to_vec(),
        b"Content-Type".to_vec(),
        b"X-CUSTOM-HEADER".to_vec(),
        b"!#$%&'*+-.^_`|~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz".to_vec(),
        vec![b'A'; 64],
        vec![b'A'; 65],
        vec![b'a'; 65535],
        vec![b'a'; 65536],
        b"bad name".to_vec(),
        b"bad:name".to_vec(),
        b"bad\tname".to_vec(),
        b"bad\rname".to_vec(),
        b"bad\nname".to_vec(),
        b"bad/name".to_vec(),
        b"bad\"name".to_vec(),
        vec![0x7f],
        vec![0x80],
        "\u{212a}-key".as_bytes().to_vec(),
        "café".as_bytes().to_vec(),
    ];
    out.push_str("  \"header_names\": [\n");
    for (i, input) in header_name_inputs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match HeaderName::from_bytes(input) {
            Ok(n) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":true,\"str\":{}}}",
                    json_bytes_array(input),
                    json_str(n.as_str())
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":false,\"err\":{}}}",
                    json_bytes_array(input),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 5. Header values
    let header_value_inputs: Vec<Vec<u8>> = vec![
        b"".to_vec(),
        b"hello".to_vec(),
        b" ".to_vec(),
        b"~".to_vec(),
        b"a\tb".to_vec(),
        b"\"quoted\"".to_vec(),
        vec![b'x'; 1024],
        vec![0x00],
        vec![0x08],
        vec![0x0a],
        vec![0x0d],
        vec![0x1f],
        vec![0x20],
        vec![0x7e],
        vec![0x7f],
        vec![0x80],
        vec![0xfe],
        vec![0xff],
        vec![b'o', b'k', 0x80],
    ];
    out.push_str("  \"header_values\": [\n");
    for (i, input) in header_value_inputs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match HeaderValue::from_bytes(input) {
            Ok(v) => match v.to_str() {
                Ok(s) => {
                    let _ = write!(
                        out,
                        "    {{\"bytes\":{},\"ok\":true,\"to_str_ok\":true,\"str\":{}}}",
                        json_bytes_array(input),
                        json_str(s)
                    );
                }
                Err(e) => {
                    let _ = write!(
                        out,
                        "    {{\"bytes\":{},\"ok\":true,\"to_str_ok\":false,\"to_str_err\":{}}}",
                        json_bytes_array(input),
                        json_str(&e.to_string())
                    );
                }
            },
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":false,\"err\":{}}}",
                    json_bytes_array(input),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 6. Schemes
    let scheme_inputs: Vec<Vec<u8>> = vec![
        b"".to_vec(),
        b"http".to_vec(),
        b"https".to_vec(),
        b"HTTP".to_vec(),
        b"HTTPS".to_vec(),
        b"ftp".to_vec(),
        b"FTP".to_vec(),
        b"my+funky+scheme".to_vec(),
        b"a-b.c+d~".to_vec(),
        b"my_funky_scheme".to_vec(),
        b"a:b".to_vec(),
        b"a/b".to_vec(),
        b"a b".to_vec(),
        vec![b'a'; 64],
        vec![b'a'; 65],
        vec![0xc0],
    ];
    out.push_str("  \"schemes\": [\n");
    for (i, input) in scheme_inputs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match Scheme::try_from(input.as_slice()) {
            Ok(s) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":true,\"str\":{}}}",
                    json_bytes_array(input),
                    json_str(s.as_str())
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":false,\"err\":{}}}",
                    json_bytes_array(input),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 7. Authorities
    let auth_inputs: Vec<Vec<u8>> = vec![
        b"".to_vec(),
        b"example.com".to_vec(),
        b"EXAMPLE.COM:8080".to_vec(),
        b"localhost:0".to_vec(),
        b"localhost:65535".to_vec(),
        b"localhost:65536".to_vec(),
        b"localhost:".to_vec(),
        b"localhost:+80".to_vec(),
        b"localhost:-1".to_vec(),
        b"a%2f:b%2f@example.com".to_vec(),
        b"example%2f.com".to_vec(),
        b"a%2f:b%2f@example%2f.com".to_vec(),
        b"[::1]".to_vec(),
        b"[::1]:8080".to_vec(),
        b"[fe80::1:2:3:4%25eth0]".to_vec(),
        b"[0:1:2:3:4:5:6:7:8:9:10:11:12:13:14]".to_vec(),
        b"1234%20[fe80::1:2:3:4]".to_vec(),
        b"[fe80::1:2:3:4]%20".to_vec(),
        b"[]@[".to_vec(),
        b"]o[".to_vec(),
        b"@example.com".to_vec(),
        b"user@".to_vec(),
        b"localhost:8080:3030".to_vec(),
        b"example.com/path".to_vec(),
        vec![0xc0],
    ];
    out.push_str("  \"authorities\": [\n");
    for (i, input) in auth_inputs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match Authority::try_from(input.as_slice()) {
            Ok(a) => {
                let port_u16 = match a.port_u16() {
                    Some(p) => format!("{p}"),
                    None => "null".to_string(),
                };
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":true,\"str\":{},\"host\":{},\"port\":{}}}",
                    json_bytes_array(input),
                    json_str(a.as_str()),
                    json_str(a.host()),
                    port_u16
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":false,\"err\":{}}}",
                    json_bytes_array(input),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 8. PathAndQuery
    let max_pq = format!("/{}?", "a".repeat(65532));
    let too_long_pq = format!("/{}?", "a".repeat(65533));
    let mut pq_inputs: Vec<Vec<u8>> = vec![
        b"".to_vec(),
        b"/".to_vec(),
        b"*".to_vec(),
        b"sneaky".to_vec(),
        b"?key=val".to_vec(),
        b"#frag".to_vec(),
        b"/foo".to_vec(),
        b"/foo?".to_vec(),
        b"/foo?bar=baz".to_vec(),
        b"/foo?bar=baz#frag".to_vec(),
        b"/foo#frag".to_vec(),
        b"/foo#frag?notquery".to_vec(),
        b"/?foo={bar|baz}\\^`".to_vec(),
        b"/foo=bar|baz\\^~%".to_vec(),
        b"/{\"bread\":\"baguette\"}".to_vec(),
        b"/a%20b?r=1".to_vec(),
        b"/a%%b?r=1".to_vec(),
        b"/aaa%".to_vec(),
        b"/aa%2?r=1".to_vec(),
        "/🍕".as_bytes().to_vec(),
        "/test?pizza=🍕".as_bytes().to_vec(),
        b"/<".to_vec(),
        b"/>".to_vec(),
        b"/?<".to_vec(),
        b"/?foo\rbar".to_vec(),
        b"/?foo\nbar".to_vec(),
        b"/\x7f".to_vec(),
        b"/?\x7f".to_vec(),
        vec![b'/', 0xff],
        vec![b'/', b'a', b'?', 0xff],
    ];
    pq_inputs.push(max_pq.into_bytes());
    pq_inputs.push(too_long_pq.into_bytes());

    out.push_str("  \"path_and_query\": [\n");
    for (i, input) in pq_inputs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match PathAndQuery::try_from(input.as_slice()) {
            Ok(pq) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":true,\"path\":{},\"query\":{},\"as_str\":{},\"display\":{}}}",
                    json_bytes_array(input),
                    json_str(pq.path()),
                    json_opt_str(pq.query()),
                    json_str(pq.as_str()),
                    json_str(&pq.to_string())
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":false,\"err\":{}}}",
                    json_bytes_array(input),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 9. URIs
    let max_scheme_uri = format!("{}://localhost/", "a".repeat(64));
    let over_scheme_uri = format!("{}://localhost/", "a".repeat(65));
    let over_len_uri = format!("http://localhost/{}", "a".repeat(65535));
    let exact_len_uri = format!("http://localhost/{}", "a".repeat(65534 - "http://localhost/".len()));
    let uri_inputs: Vec<Vec<u8>> = vec![
        b"".to_vec(),
        b"/".to_vec(),
        b"*".to_vec(),
        b"S".to_vec(),
        b"localhost".to_vec(),
        b"LOCALHOST".to_vec(),
        b"localhost:3000".to_vec(),
        b"user@localhost:3000".to_vec(),
        b"user:pass@localhost:3000".to_vec(),
        b"http://127.0.0.1:61761/chunks".to_vec(),
        b"https://127.0.0.1:61761".to_vec(),
        b"https://127.0.0.1:61761/".to_vec(),
        b"HTTP://EXAMPLE.COM/Path?A=1#Frag".to_vec(),
        b"HTTPS://EXAMPLE.COM".to_vec(),
        b"FTP://Host.Example/a?b=c#d".to_vec(),
        b"app://localhost/index.html#route".to_vec(),
        b"wry://localhost/foo?bar=1#baz".to_vec(),
        b"a://b".to_vec(),
        b"a://".to_vec(),
        b"http://".to_vec(),
        b"https://".to_vec(),
        b"http://127.0.0.1/#?".to_vec(),
        b"http://127.0.0.1/path?".to_vec(),
        b"http://127.0.0.1?foo=bar".to_vec(),
        b"http://127.0.0.1#foo/bar".to_vec(),
        b"http://127.0.0.1#foo?bar".to_vec(),
        b"http://a:b@127.0.0.1:1234/".to_vec(),
        b"http://a:b@127.0.0.1/".to_vec(),
        b"http://a@127.0.0.1/".to_vec(),
        b"http://[2001:0db8:85a3:0000:0000:8a2e:0370:7334]/".to_vec(),
        b"http://[::1]/".to_vec(),
        b"http://[::]/".to_vec(),
        b"http://[2001:db8::2:1]/".to_vec(),
        b"http://[2001:0db8:85a3:0000:0000:8a2e:0370:7334]:8008/".to_vec(),
        b"http://[fe80::1%25eth0]/".to_vec(),
        b"/some/path/here?and=then&hello#and-bye".to_vec(),
        b"/echo/abcdefgh_i-j%20/abcdefg_i-j%20478".to_vec(),
        b"/foo=bar|baz\\^~%".to_vec(),
        b"/?foo={bar|baz}\\^`".to_vec(),
        b"/path?".to_vec(),
        b"/foo?bar#nope".to_vec(),
        "/🍕".as_bytes().to_vec(),
        "http://example.com/café?q=🍕#h".as_bytes().to_vec(),
        b"htt:p//host".to_vec(),
        b"hyper.rs/".to_vec(),
        b"hyper.rs?key=val".to_vec(),
        b"?key=val".to_vec(),
        b"#frag".to_vec(),
        b"localhost/".to_vec(),
        b"localhost?key=val".to_vec(),
        vec![0x00],
        b"http://[::1".to_vec(),
        b"http://::1]".to_vec(),
        b"localhost:8080:3030".to_vec(),
        b"@".to_vec(),
        b"http://username:password@/wut".to_vec(),
        b"/?foo\rbar".to_vec(),
        b"/?foo\nbar".to_vec(),
        b"/?<".to_vec(),
        b"/?>".to_vec(),
        b"http://example.com/a\nb".to_vec(),
        vec![b'/', 0xff],
        max_scheme_uri.into_bytes(),
        over_scheme_uri.into_bytes(),
        exact_len_uri.into_bytes(),
        over_len_uri.into_bytes(),
    ];

    out.push_str("  \"uris\": [\n");
    for (i, input) in uri_inputs.iter().enumerate() {
        if i > 0 {
            out.push_str(",\n");
        }
        match Uri::try_from(input.as_slice()) {
            Ok(u) => {
                let port_u16 = match u.port_u16() {
                    Some(p) => format!("{p}"),
                    None => "null".to_string(),
                };
                let pq_str = u.path_and_query().map(|p| p.to_string());
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":true,\"scheme\":{},\"authority\":{},\"host\":{},\"port\":{},\"path\":{},\"query\":{},\"path_and_query\":{},\"display\":{}}}",
                    json_bytes_array(input),
                    json_opt_str(u.scheme_str()),
                    json_opt_str(u.authority().map(|a| a.as_str())),
                    json_opt_str(u.host()),
                    port_u16,
                    json_str(u.path()),
                    json_opt_str(u.query()),
                    json_opt_str(pq_str.as_deref()),
                    json_str(&u.to_string())
                );
            }
            Err(e) => {
                let _ = write!(
                    out,
                    "    {{\"bytes\":{},\"ok\":false,\"err\":{}}}",
                    json_bytes_array(input),
                    json_str(&e.to_string())
                );
            }
        }
    }
    out.push_str("\n  ],\n");

    // 10. HeaderMap entry order (insert, append, get_mut first value, swap-remove)
    let dump_hm = |m: &HeaderMap| -> String {
        let mut s = String::from("[");
        for (i, (k, v)) in m.iter().enumerate() {
            if i > 0 {
                s.push(',');
            }
            let _ = write!(s, "[{},{}]", json_str(k.as_str()), json_str(v.to_str().unwrap()));
        }
        s.push(']');
        s
    };
    let mut hm = HeaderMap::new();
    hm.insert(HeaderName::from_static("z"), HeaderValue::from_static("1"));
    hm.insert(HeaderName::from_static("b"), HeaderValue::from_static("2"));
    hm.insert(HeaderName::from_static("aa"), HeaderValue::from_static("3"));
    hm.append(HeaderName::from_static("z"), HeaderValue::from_static("4"));
    let hm_after_append = dump_hm(&hm);

    if let Some(first) = hm.get_mut("z") {
        *first = HeaderValue::from_static("1-replaced");
    }
    let hm_after_set_first = dump_hm(&hm);

    hm.insert(HeaderName::from_static("m"), HeaderValue::from_static("5"));
    hm.remove("b"); // swap-removes "m" into "b"'s slot
    let hm_after_remove_middle = dump_hm(&hm);

    hm.remove("z"); // swap-removes "aa" into "z"'s slot
    let hm_after_remove_first = dump_hm(&hm);

    hm.remove("m"); // removes last bucket, leaving ["aa": "3"]
    let hm_after_remove_last = dump_hm(&hm);

    let _ = write!(
        out,
        "  \"header_map_order\": {{\n    \"after_append\": {hm_after_append},\n    \"after_set_first\": {hm_after_set_first},\n    \"after_remove_middle\": {hm_after_remove_middle},\n    \"after_remove_first\": {hm_after_remove_first},\n    \"after_remove_last\": {hm_after_remove_last}\n  }},\n"
    );

    // 11. Defaults for Request and Response
    let req = Request::builder().body(()).unwrap();
    let res = Response::builder().body(()).unwrap();
    let _ = write!(
        out,
        "  \"defaults\": {{\"req_method\":{},\"req_uri\":{},\"req_version\":\"{:?}\",\"res_status\":{},\"res_version\":\"{:?}\"}}\n",
        json_str(req.method().as_str()),
        json_str(&req.uri().to_string()),
        req.version(),
        res.status().as_u16(),
        res.version()
    );

    out.push_str("}\n");
    print!("{out}");
}
