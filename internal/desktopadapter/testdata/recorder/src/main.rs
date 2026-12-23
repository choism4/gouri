// Writes down how the published tauri-utils reads the cases of ../cases.json, and whether it
// understands the configurations that the Go conversion made of them, ../converted.json.
use serde_json::{Map, Value, json};
use std::{error::Error, fs, path::Path};
use tauri_utils::{
  config::{Config, WindowConfig, parse::read_from},
  platform::Target,
};

/// Leaves out what has its default value, so that a recording shows what a case is about.
fn prune(value: &mut Value, default: &Value) {
  let (Some(value), Some(default)) = (value.as_object_mut(), default.as_object()) else { return };
  value.retain(|key, v| key == "label" || default.get(key) != Some(v));
  for (key, v) in value.iter_mut() {
    if key == "windows" && v.is_array() {
      let window = serde_json::to_value(WindowConfig::default()).unwrap();
      v.as_array_mut().unwrap().iter_mut().for_each(|w| prune(w, &window));
    } else if key != "plugins" && let Some(default) = default.get(key) {
      prune(v, default);
    }
  }
}

fn decode(value: Value) -> Result<Value, String> {
  let config = serde_json::from_value::<Config>(value).map_err(|e| e.to_string())?;
  let mut value = serde_json::to_value(&config).unwrap();
  prune(&mut value, &serde_json::to_value(Config::default()).unwrap());
  Ok(value)
}

fn main() -> Result<(), Box<dyn Error>> {
  let own = Path::new(env!("CARGO_MANIFEST_DIR"));
  let out = own.join("out");
  let read = |name: &str| -> Result<Value, Box<dyn Error>> {
    Ok(serde_json::from_str(&fs::read_to_string(own.join("..").join(name))?)?)
  };

  let mut tauri = Map::new();
  for (i, case) in read("cases.json")?.as_array().unwrap().iter().enumerate() {
    // A folder of its own per case, as read_from looks for file names.
    let dir = out.join("work").join(i.to_string());
    fs::create_dir_all(&dir)?;
    fs::write(dir.join("tauri.conf.json"), case["base"].to_string())?;
    for system in ["macos", "windows", "linux"] {
      let file = dir.join(format!("tauri.{system}.conf.json"));
      if let Some(text) = case[format!("{system}Text")].as_str() {
        fs::write(file, text)?;
      } else if let Some(patch) = case.get(system) {
        fs::write(file, patch.to_string())?;
      }
    }
    let mut systems = Map::new();
    for (name, target) in [("darwin", Target::MacOS), ("windows", Target::Windows), ("linux", Target::Linux)] {
      let answer = match read_from(target, &dir) {
        Ok((value, _)) => decode(value),
        // The message has the path of the file.
        Err(e) => Err(e.to_string().replace(&*dir.to_string_lossy(), "")),
      };
      systems.insert(name.into(), answer.map_or_else(|e| json!({ "error": e }), |c| json!({ "config": c })));
    }
    tauri.insert(case["name"].as_str().unwrap().into(), systems.into());
  }

  // "same" says that the crate reads the configuration and writes the same one again.
  let mut accepted = Map::new();
  for (name, systems) in read("converted.json")?.as_object().unwrap() {
    let mut answers = Map::new();
    for (system, converted) in systems.as_object().unwrap() {
      let Some(config) = converted.get("config") else { continue };
      let answer = match decode(config.clone()) {
        Ok(again) if again == *config => json!("same"),
        Ok(again) => json!({ "config": again }),
        Err(e) => json!({ "error": e }),
      };
      answers.insert(system.clone(), answer);
    }
    accepted.insert(name.clone(), answers.into());
  }

  let recording = json!({ "tauri": tauri, "accepted": accepted });
  fs::write(out.join("recording.json"), serde_json::to_string_pretty(&recording)? + "\n")?;
  Ok(())
}
