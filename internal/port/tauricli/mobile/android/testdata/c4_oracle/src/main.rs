// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Small oracle program using the unmodified crates from the adjacent lock file
// (sublime_fuzzy 0.7, url 2, serde_json 1) to record deterministic ground-truth
// outputs for slice C4 Go tests.
//
// What this cannot cover:
//   - tauri-cli is a binary/library crate whose dev/run/device_prompt/options
//     server functions are private and require real adb, Android Studio,
//     emulators, or interactive terminals. Those flows are verified via Go unit
//     tests with fake runners, real loopback WebSocket tests, and real child
//     process interruption tests on macOS and Windows.

use serde_json::{json, Value};
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr};
use sublime_fuzzy::best_match;
use url::{Host, Url};

fn is_localhost_url(url: &Url) -> bool {
    match url.host() {
        Some(Host::Domain(d)) => d == "localhost",
        Some(Host::Ipv4(i)) => i == Ipv4Addr::LOCALHOST || i == Ipv4Addr::UNSPECIFIED,
        Some(Host::Ipv6(i)) => i == Ipv6Addr::LOCALHOST || i == Ipv6Addr::UNSPECIFIED,
        None => false,
    }
}

fn is_android_studio_forward_host(url: &Url) -> bool {
    match url.host() {
        Some(Host::Domain(d)) => d == "localhost",
        Some(Host::Ipv4(i)) => i == Ipv4Addr::LOCALHOST,
        _ => false,
    }
}

fn reverse_list_has_forward(output: &str, forward: &str) -> bool {
    output
        .lines()
        .any(|line| line.split_whitespace().nth(1) == Some(forward))
}

fn main() {
    let fuzzy_cases = vec![
        ("pix", "Pixel_8_API_35"),
        ("pix", "Pixel_7_API_34"),
        ("p8", "Pixel_8_API_35"),
        ("8", "Pixel_8_API_35"),
        ("api35", "Pixel_8_API_35"),
        ("gal", "Galaxy_S24"),
        ("s24", "Galaxy_S24"),
        ("xyz", "Pixel_8_API_35"),
        ("", "Pixel_8_API_35"),
        ("a", ""),
        ("emu", "emulator-5554"),
        ("SM", "SM-G991B"),
        ("sm", "SM-G991B"),
        ("mydev", "My_Dev_Phone"),
    ];
    let mut fuzzy_out = Vec::new();
    for (q, t) in fuzzy_cases {
        let m = best_match(q, t);
        fuzzy_out.push(json!({
            "query": q,
            "target": t,
            "matched": m.is_some(),
            "score": m.map(|v| v.score()).unwrap_or(0),
        }));
    }

    let urls = vec![
        "http://localhost:1420",
        "http://LOCALHOST:1420",
        "http://127.0.0.1:1420",
        "http://0.0.0.0:1420",
        "http://[::1]:1420",
        "http://[::]:1420",
        "http://[::ffff:127.0.0.1]:1420",
        "http://192.168.0.10:1420",
        "http://example.com:8080",
        "http://[fe80::1]:1420",
        "tauri://127.0.0.1:1420",
        "tauri://localhost:1420",
        "http://127.0.0.1",
        "https://localhost/app?x=1#y",
    ];
    let mut url_out = Vec::new();
    for s in urls {
        let u = Url::parse(s).unwrap();
        let mut replaced_v4 = u.clone();
        let v4_ok = replaced_v4
            .set_ip_host(IpAddr::V4(Ipv4Addr::new(192, 168, 1, 42)))
            .is_ok();
        let mut replaced_v6 = u.clone();
        let v6_ok = replaced_v6
            .set_ip_host(IpAddr::V6(Ipv6Addr::new(0xfe80, 0, 0, 0, 0, 0, 0, 2)))
            .is_ok();
        url_out.push(json!({
            "url": s,
            "is_localhost": is_localhost_url(&u),
            "is_forward_host": is_android_studio_forward_host(&u),
            "port_or_default": u.port_or_known_default(),
            "replaced_v4": if v4_ok { Value::String(replaced_v4.to_string()) } else { Value::Null },
            "replaced_v6": if v6_ok { Value::String(replaced_v6.to_string()) } else { Value::Null },
        }));
    }

    let rev_cases = vec![
        ("emulator-5554 tcp:8080 tcp:8080\nemulator-5554 tcp:1420 tcp:1420\n", "tcp:8080"),
        ("emulator-5554 tcp:8080 tcp:8080\nemulator-5554 tcp:1420 tcp:1420\n", "tcp:1420"),
        ("emulator-5554 tcp:8080 tcp:8080\nemulator-5554 tcp:1420 tcp:1420\n", "tcp:80"),
        ("emulator-5554 tcp:8080 tcp:8080\nemulator-5554 tcp:1420 tcp:1420\n", "tcp:142"),
        ("", "tcp:1420"),
        ("UsbFfs tcp:5173 tcp:1420\n", "tcp:5173"),
        ("UsbFfs tcp:5173 tcp:1420\n", "tcp:1420"),
    ];
    let mut rev_out = Vec::new();
    for (output, fwd) in rev_cases {
        rev_out.push(json!({
            "output": output,
            "forward": fwd,
            "has_forward": reverse_list_has_forward(output, fwd),
        }));
    }

    let root = json!({
        "fuzzy": fuzzy_out,
        "urls": url_out,
        "reverse_list": rev_out,
    });
    println!("{}", serde_json::to_string_pretty(&root).unwrap());
}
