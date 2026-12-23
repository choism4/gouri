// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Records deterministic outputs from unmodified crates/rules used by
// tauri-cli 2.12.6 src/mobile/ios/{build,xcode_script,mod}.rs and
// tauri-macos-sign 2.4.3.

use base64::Engine;
use regex::Regex;
use serde::Serialize;

#[derive(Serialize)]
struct Recordings {
    base64_cases: Vec<Base64Case>,
    cert_format_cases: Vec<CertFormatCase>,
    apple_dev_cn_cases: Vec<AppleDevCNCase>,
    plist_merge_cases: Vec<PlistMergeCase>,
    export_method_cases: Vec<ExportMethodCase>,
}

#[derive(Serialize)]
struct Base64Case {
    input: String,
    ok: bool,
    len: usize,
}

#[derive(Serialize)]
struct CertFormatCase {
    name: &'static str,
    bytes: Vec<u8>,
    security_format: &'static str,
}

#[derive(Serialize)]
struct AppleDevCNCase {
    cn: &'static str,
    captured: Option<String>,
}

#[derive(Serialize)]
struct PlistMergeCase {
    name: &'static str,
    base_xml: &'static str,
    override_xml: &'static str,
    merged_keys: Vec<String>,
    merged_json: serde_json::Value,
}

#[derive(Serialize)]
struct ExportMethodCase {
    method: &'static str,
    xcode_version: &'static str,
    ok: bool,
    output: String,
}

fn plist_to_json(v: &plist::Value) -> serde_json::Value {
    match v {
        plist::Value::Boolean(b) => serde_json::Value::Bool(*b),
        plist::Value::Integer(i) => {
            if let Some(n) = i.as_signed() {
                serde_json::json!(n)
            } else if let Some(u) = i.as_unsigned() {
                serde_json::json!(u)
            } else {
                serde_json::Value::Null
            }
        }
        plist::Value::Real(f) => serde_json::json!(f),
        plist::Value::String(s) => serde_json::Value::String(s.clone()),
        plist::Value::Array(arr) => serde_json::Value::Array(arr.iter().map(plist_to_json).collect()),
        plist::Value::Dictionary(dict) => {
            let mut m = serde_json::Map::new();
            let mut keys: Vec<_> = dict.keys().collect();
            keys.sort();
            for k in keys {
                m.insert(k.clone(), plist_to_json(&dict[k]));
            }
            serde_json::Value::Object(m)
        }
        plist::Value::Data(d) => serde_json::Value::String(base64::engine::general_purpose::STANDARD.encode(d)),
        plist::Value::Date(d) => serde_json::Value::String(d.to_xml_format()),
        _ => serde_json::Value::Null,
    }
}

fn main() {
    // 1. base64 whitespace stripping (matches tauri-macos-sign 2.4.3 lib.rs:344)
    let b64_inputs = [
        "SGVsbG8=",
        " SGVs\nbG8=\r\n\t ",
        "YWJj\nZGVm",
        "not!valid!base64",
        "",
    ];
    let base64_cases = b64_inputs
        .iter()
        .map(|s| {
            let cleaned: String = s.chars().filter(|c| !c.is_ascii_whitespace()).collect();
            match base64::engine::general_purpose::STANDARD.decode(&cleaned) {
                Ok(b) => Base64Case {
                    input: (*s).to_string(),
                    ok: true,
                    len: b.len(),
                },
                Err(_) => Base64Case {
                    input: (*s).to_string(),
                    ok: false,
                    len: 0,
                },
            }
        })
        .collect();

    // 2. CertificateFormat::detect (matches tauri-macos-sign 2.4.3 keychain.rs:251)
    let cert_inputs: Vec<(&'static str, Vec<u8>)> = vec![
        ("der_pkcs12", vec![0x30, 0x82, 0x01, 0x00]),
        ("pem_direct", b"-----BEGIN CERTIFICATE-----\n".to_vec()),
        ("pem_leading_ws", b"\n \t\r\x0c-----BEGIN PRIVATE KEY-----\n".to_vec()),
        ("empty", vec![]),
        ("near_miss", b"----BEGIN CERTIFICATE-----".to_vec()),
    ];
    let cert_format_cases = cert_inputs
        .into_iter()
        .map(|(name, bytes)| {
            let fmt = if bytes.trim_ascii_start().starts_with(b"-----BEGIN ") {
                "pemseq"
            } else {
                "pkcs12"
            };
            CertFormatCase {
                name,
                bytes,
                security_format: fmt,
            }
        })
        .collect();

    // 3. Apple dev CN regex (matches tauri-macos-sign 2.4.3 keychain/identity.rs:55)
    let re = Regex::new(r"(?:Apple|iPhone) Develop\w+: (.*) \(.+\)").unwrap();
    let cn_inputs = [
        "Apple Development: Jane Doe (ABCD123456)",
        "iPhone Developer: John Smith (TEAMID0001)",
        "Apple Distribution: Acme Corp (TEAM999999)",
        "Developer ID Application: Acme (XYZ)",
        "iPhone Distribution: Example Inc (1234567890)",
    ];
    let apple_dev_cn_cases = cn_inputs
        .iter()
        .map(|cn| AppleDevCNCase {
            cn,
            captured: re.captures(cn).map(|c| c[1].to_string()),
        })
        .collect();

    // 4. plist 1 shallow merge (matches src/helpers/plist.rs:24-41)
    let base_xml = r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleShortVersionString</key>
  <string>1.0.0</string>
  <key>Nested</key>
  <dict>
    <key>Keep</key>
    <string>old</string>
    <key>OnlyBase</key>
    <true/>
  </dict>
  <key>Escaped</key>
  <string>A &amp; B &lt;C&gt;</string>
  <key>Count</key>
  <integer>42</integer>
</dict>
</plist>"#;
    let override_xml = r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleShortVersionString</key>
  <string>2.3.4</string>
  <key>Nested</key>
  <dict>
    <key>Keep</key>
    <string>new</string>
  </dict>
  <key>Items</key>
  <array>
    <string>one</string>
    <string>two</string>
  </array>
  <key>Blob</key>
  <data>
    SGVs
    bG8=
  </data>
</dict>
</plist>"#;
    let mut merged = plist::from_bytes::<plist::Dictionary>(base_xml.as_bytes()).unwrap();
    let over = plist::from_bytes::<plist::Dictionary>(override_xml.as_bytes()).unwrap();
    for (k, v) in over {
        merged.insert(k, v);
    }
    let mut merged_keys: Vec<String> = merged.keys().cloned().collect();
    merged_keys.sort();
    let plist_merge_cases = vec![PlistMergeCase {
        name: "shallow_override_and_types",
        base_xml,
        override_xml,
        merged_keys,
        merged_json: plist_to_json(&plist::Value::Dictionary(merged)),
    }];

    // 5. ExportMethod + Xcode 15.4 version rule (matches src/mobile/ios/build.rs:106-147,294-314)
    let methods = ["app-store-connect", "release-testing", "debugging", "enterprise"];
    let versions = ["14.3", "15.0", "15.3", "15.3.9", "15.4", "15.4.0", "16.2", "15", "abc.1", "15.xyz", ""];
    let mut export_method_cases = Vec::new();
    for m in methods {
        for v in versions {
            let res: Result<String, String> = (|| {
                let (pre, modern) = match m {
                    "app-store-connect" => ("app-store", "app-store-connect"),
                    "release-testing" => ("ad-hoc", "release-testing"),
                    "debugging" => ("development", "debugging"),
                    _ => return Err("unknown ios target".to_string()),
                };
                let mut iter = v.split('.');
                let major_s = iter
                    .next()
                    .ok_or_else(|| format!("failed to parse Xcode version `{v}` as semver"))?;
                let minor_s = iter
                    .next()
                    .ok_or_else(|| format!("failed to parse Xcode version `{v}` as semver"))?;
                let major = major_s
                    .parse::<u64>()
                    .map_err(|_| format!("failed to parse Xcode version `{v}` as semver: major is not a number"))?;
                let minor = minor_s
                    .parse::<u64>()
                    .map_err(|_| format!("failed to parse Xcode version `{v}` as semver: minor is not a number"))?;
                if major < 15 || (major == 15 && minor < 4) {
                    Ok(pre.to_string())
                } else {
                    Ok(modern.to_string())
                }
            })();
            match res {
                Ok(out) => export_method_cases.push(ExportMethodCase {
                    method: m,
                    xcode_version: v,
                    ok: true,
                    output: out,
                }),
                Err(err) => export_method_cases.push(ExportMethodCase {
                    method: m,
                    xcode_version: v,
                    ok: false,
                    output: err,
                }),
            }
        }
    }

    let rec = Recordings {
        base64_cases,
        cert_format_cases,
        apple_dev_cn_cases,
        plist_merge_cases,
        export_method_cases,
    };
    println!("{}", serde_json::to_string_pretty(&rec).unwrap());
}
