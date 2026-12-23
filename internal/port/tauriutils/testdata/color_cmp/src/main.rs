// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Records reference outputs and error texts from unmodified tauri-utils 2.10.4
// Color / InnerColor deserialization into ../color_compare.jsonl.

use serde_json::{Value, json};
use std::io::Write;
use tauri_utils::config::Config;

fn main() {
  let cases: &[(&str, &str, &str)] = &[
    // String (hex) forms
    ("hex3", "bg", r##""#f0a""##),
    ("hex6", "bg", r##""#112233""##),
    ("hex8", "bg", r##""#11223344""##),
    ("hex_no_hash", "bg", r#""ff00aa""#),
    ("hex_trimmed", "bg", r##"" #abc ""##),
    ("hex_bad_char", "bg", r##""#zzzzzz""##),
    ("hex_bad_len", "bg", r##""#1234""##),
    ("hex_empty", "bg", r#""""#),
    // Array forms: Rgb((u8,u8,u8)), Rgba((u8,u8,u8,u8))
    ("arr_rgb", "bg", r#"[1,2,3]"#),
    ("arr_rgba", "bg", r#"[1,2,3,4]"#),
    ("arr_len2", "bg", r#"[1,2]"#),
    ("arr_len5", "bg", r#"[1,2,3,4,5]"#),
    ("arr_overflow", "bg", r#"[256,0,0]"#),
    ("arr_negative", "bg", r#"[-1,0,0]"#),
    ("arr_float", "bg", r#"[1.5,0,0]"#),
    ("arr_neg_zero", "bg", r#"[-0,0,0]"#),
    ("arr_string", "bg", r#"["1",0,0]"#),
    ("arr_null_elem", "bg", r#"[1,2,null]"#),
    // Object forms: RgbaObject { red, green, blue, alpha = 255 }
    ("obj_rgb", "bg", r#"{"red":1,"green":2,"blue":3}"#),
    ("obj_rgba", "bg", r#"{"red":10,"green":20,"blue":30,"alpha":40}"#),
    ("obj_extra_field", "bg", r#"{"red":1,"green":2,"blue":3,"extra":99}"#),
    ("obj_dup_key", "bg", r#"{"red":1,"red":2,"green":3,"blue":4}"#),
    ("obj_dup_key_alpha", "bg", r#"{"red":1,"green":2,"blue":3,"alpha":4,"alpha":5}"#),
    ("obj_missing_blue", "bg", r#"{"red":1,"green":2}"#),
    ("obj_alpha_null", "bg", r#"{"red":1,"green":2,"blue":3,"alpha":null}"#),
    ("obj_overflow", "bg", r#"{"red":256,"green":2,"blue":3}"#),
    ("obj_negative", "bg", r#"{"red":-1,"green":2,"blue":3}"#),
    ("obj_float", "bg", r#"{"red":1.5,"green":2,"blue":3}"#),
    ("obj_neg_zero", "bg", r#"{"red":-0,"green":2,"blue":3}"#),
    ("obj_wrong_case", "bg", r#"{"Red":1,"green":2,"blue":3}"#),
    ("obj_empty", "bg", r#"{}"#),
    // Wrong top-level types and null option
    ("top_null", "bg", r#"null"#),
    ("top_int", "bg", r#"123"#),
    ("top_bool", "bg", r#"true"#),
    // windowEffects.color path
    ("eff_obj_rgb", "eff", r#"{"red":5,"green":6,"blue":7}"#),
    ("eff_obj_rgba", "eff", r#"{"red":5,"green":6,"blue":7,"alpha":8}"#),
    ("eff_obj_dup_key", "eff", r#"{"red":1,"red":2,"green":3,"blue":4}"#),
    ("eff_hex3", "eff", r##""#0f0""##),
    ("eff_arr_rgb", "eff", r#"[7,8,9]"#),
    ("eff_null", "eff", r#"null"#),
  ];

  let out_path = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../color_compare.jsonl");
  let mut file = std::fs::File::create(&out_path).expect("create color_compare.jsonl");
  for (name, target, color_raw) in cases {
    let doc = match *target {
      "bg" => format!(r#"{{"identifier":"com.example.app","app":{{"windows":[{{"backgroundColor":{color_raw}}}]}}}}"#),
      "eff" => format!(r#"{{"identifier":"com.example.app","app":{{"windows":[{{"windowEffects":{{"effects":["blur"],"color":{color_raw}}}}}]}}}}"#),
      _ => unreachable!(),
    };
    let row = match serde_json::from_str::<Config>(&doc) {
      Ok(cfg) => {
        let color = match *target {
          "bg" => cfg.app.windows[0].background_color,
          "eff" => cfg.app.windows[0].window_effects.as_ref().and_then(|e| e.color),
          _ => unreachable!(),
        };
        let cv = color.map(|c| json!([c.0, c.1, c.2, c.3])).unwrap_or(Value::Null);
        json!({
          "case": name,
          "target": target,
          "input": color_raw,
          "ok": true,
          "color": cv,
          "error": Value::Null,
        })
      }
      Err(err) => {
        let msg = err.to_string();
        let core_msg = msg
          .rsplit_once(" at line ")
          .map(|(head, _)| head.to_string())
          .unwrap_or(msg);
        json!({
          "case": name,
          "target": target,
          "input": color_raw,
          "ok": false,
          "color": Value::Null,
          "error": core_msg,
        })
      }
    };
    writeln!(file, "{}", serde_json::to_string(&row).unwrap()).expect("write row");
  }
  eprintln!("wrote {} lines to {}", cases.len(), out_path.display());
}
