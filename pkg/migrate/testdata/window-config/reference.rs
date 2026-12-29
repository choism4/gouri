// Run with cargo run --quiet > expected.json from this directory.
// The tauri-utils version matches Tauri 2.12.7. The Go tests need no Rust toolchain.
use serde_json::{json, Value};
use std::collections::BTreeMap;
use tauri_utils::config::WindowConfig;

fn resolve(input: Value) -> Value {
    let cfg: WindowConfig = serde_json::from_value(input.clone())
        .unwrap_or_else(|e| panic!("cannot read {input}: {e}"));
    serde_json::to_value(cfg).unwrap()
}

fn main() {
    let fields: BTreeMap<String, Value> =
        serde_json::from_str(include_str!("fields.json")).unwrap();
    let invalid: Vec<Value> = serde_json::from_str(include_str!("invalid.json")).unwrap();
    for item in invalid {
        assert!(
            serde_json::from_value::<WindowConfig>(item.clone()).is_err(),
            "Tauri accepted {item}"
        );
    }
    let defaults = resolve(json!({}));
    let aliases: BTreeMap<String, String> =
        serde_json::from_str(include_str!("aliases.json")).unwrap();
    for (alias, field) in aliases {
        let value = &fields[&field];
        assert_eq!(
            resolve(json!({(alias): value})),
            resolve(json!({(field): value}))
        );
    }
    let variants: Vec<Value> = serde_json::from_str(include_str!("variants.json")).unwrap();
    let mut cases = Vec::new();
    for input in variants {
        let mut output = resolve(input);
        let changed = output.as_object_mut().unwrap();
        assert!(defaults
            .as_object()
            .unwrap()
            .keys()
            .all(|k| changed.contains_key(k)));
        changed.retain(|k, v| defaults.get(k) != Some(v));
        cases.push(output);
    }
    let mut nullable = Vec::new();
    let mut expected = BTreeMap::new();
    for (field, value) in fields {
        if let Ok(cfg) = serde_json::from_value::<WindowConfig>(json!({(field.clone()): null})) {
            assert_eq!(serde_json::to_value(cfg).unwrap(), defaults);
            nullable.push(field.clone());
        }
        let mut output = resolve(json!({(field.clone()): value}));
        let result = output.as_object_mut().unwrap().remove(&field).unwrap();
        let mut rest = defaults.clone();
        rest.as_object_mut().unwrap().remove(&field);
        assert_eq!(output, rest, "{field} affects other fields");
        assert_ne!(defaults.get(&field), Some(&result), "default for {field}");
        expected.insert(field, result);
    }
    let result = json!({
        "defaults": defaults,
        "fields": expected,
        "nullable": nullable,
        "variants": cases,
    });
    println!("{}", serde_json::to_string_pretty(&result).unwrap());
}
