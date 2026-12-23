// Headless public API comparison. The generator never opens a webview.
use serde_json::json;
use std::{collections::BTreeMap, fs};
use tauri::ipc::{Origin, RuntimeAuthority};
use tauri_utils::{
    acl::{manifest::Manifest, resolved::Resolved},
    platform::Target,
};
use url::Url;

fn main() {
    let addresses = [
        "local",
        "https://example.org",
        "https://user:pass@EXAMPLE.org:443/a",
        "https://example.org.:8443",
        "HTTPS://A.EXAMPLE.ORG/foo",
        "https://bücher.example",
        "http://example.org:8080",
        "https://example.org:8443/a",
        "https://[::1]/",
        "wss://example.org/socket",
        "ftp://example.org/a",
        "custom://example.org/a",
        "file:///tmp",
        "data:text/plain,hello",
        "https://",
        "null",
        "https://a.example.org:8443/",
        "https://example.org./",
        "https://xn--bcher-kva.example",
        "https://example.org:bad",
    ];
    let patterns = [
        "https://example.org",
        "https://*.example.org",
        "https://example.org:8443/*",
        "http://example.org:8080",
        "wss://example.org",
        "ftp://example.org",
        "https://bücher.example",
        "https://example.org.",
        "https://*",
        "https://example.org/a",
    ];
    let labels = ["main", "editor-1", "editor-x", "other", "main2", "é"];
    let globs = [
        "main",
        "editor-?",
        "editor-[0-9]",
        "*",
        "other",
        "é",
        "main*",
    ];
    let commands = [
        "plugin:demo|read",
        "plugin:demo|write",
        "plugin:demo|unknown",
        "plugin:demo|list",
    ];
    let manifest = json!({"demo":{"permissions":{
      "read":{"identifier":"read","commands":{"allow":["read","list"]}},
      "write":{"identifier":"write","commands":{"allow":["write","list"]}},
      "deny":{"identifier":"deny","commands":{"deny":["write"]}},
      "global":{"identifier":"global","scope":{"allow":["global"],"deny":["private"]}}
    },"permission_sets":{}}});
    let acl: BTreeMap<String, Manifest> = serde_json::from_value(manifest.clone()).unwrap();
    let mut seed = 0x723ab518u32;
    let mut pick = |n: usize| {
        seed ^= seed << 13;
        seed ^= seed >> 17;
        seed ^= seed << 5;
        seed as usize % n
    };
    let mut groups = vec![];
    for _ in 0..80 {
        let mut caps = json!({});
        for i in 0..8 {
            let key = format!("cap-{i}");
            let p = ["read", "write", "deny", "global"][pick(4)];
            caps[&key] = json!({"identifier":key,"local":pick(2)==0,
              "remote":{"urls":[patterns[pick(patterns.len())]]},
              "windows":[globs[pick(globs.len())]],"webviews":[globs[pick(globs.len())]],
              "permissions":[{"identifier":format!("demo:{p}"),"allow":[i],"deny":[i+10]}]});
        }
        let resolved = Resolved::resolve(
            &acl,
            serde_json::from_value(caps.clone()).unwrap(),
            Target::Linux,
        )
        .unwrap();
        let scope =
            |s: &tauri_utils::acl::resolved::ResolvedScope| json!({"allow":s.allow,"deny":s.deny});
        let scopes: BTreeMap<_, _> = resolved
            .command_scope
            .iter()
            .map(|(k, v)| (*k, scope(v)))
            .collect();
        let global: BTreeMap<_, _> = resolved
            .global_scope
            .iter()
            .map(|(k, v)| (k.clone(), scope(v)))
            .collect();
        let auth =
            RuntimeAuthority::new(serde_json::from_value(manifest.clone()).unwrap(), resolved);
        let mut rows = vec![];
        for i in 0..200 {
            let (c, w, v, u) = (
                pick(4),
                pick(labels.len()),
                pick(labels.len()),
                i % addresses.len(),
            );
            let origin = if u == 0 {
                Some(Origin::Local)
            } else {
                Url::parse(addresses[u])
                    .ok()
                    .map(|url| Origin::Remote { url })
            };
            let result =
                origin.and_then(|o| auth.resolve_access(commands[c], labels[w], labels[v], &o));
            let ids =
                result.map(|entries| entries.into_iter().map(|e| e.scope_id).collect::<Vec<_>>());
            rows.push(json!([c, w, v, u, ids]));
        }
        groups.push(json!({"caps":caps,"scopes":scopes,"global":global,"rows":rows}));
    }
    fs::write(
        "answers.json",
        serde_json::to_vec(&json!({"manifest":manifest,"addresses":addresses,
       "labels":labels,"commands":commands,"groups":groups}))
        .unwrap(),
    )
    .unwrap();
}
