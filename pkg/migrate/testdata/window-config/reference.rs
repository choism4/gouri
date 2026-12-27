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
    let mut expected = BTreeMap::new();
    for (field, value) in fields {
        let mut output = resolve(json!({(field.clone()): value}));
        let result = output.as_object_mut().unwrap().remove(&field).unwrap();
        let mut rest = defaults.clone();
        rest.as_object_mut().unwrap().remove(&field);
        assert_eq!(output, rest, "{field} affects other fields");
        assert_ne!(defaults.get(&field), Some(&result), "default for {field}");
        expected.insert(field, result);
    }
    let result = json!({"defaults": defaults, "fields": expected});
    println!("{}", serde_json::to_string_pretty(&result).unwrap());
}
