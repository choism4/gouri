// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//! Records what the unmodified src/models.rs of tauri-plugin-notification 2.8.1 makes of JSON values.

use serde::{Serialize, de::DeserializeOwned};
use serde_json::{Value, json};

#[allow(dead_code, unexpected_cfgs)]
mod models {
    include!(concat!(env!("NOTIFICATION_SRC"), "/models.rs"));
}

fn read<T: DeserializeOwned + Serialize>(value: &Value) -> Result<Value, String> {
    let read = serde_json::from_value::<T>(value.clone()).map_err(|e| e.to_string())?;
    Ok(serde_json::to_value(read).unwrap_or(Value::Null))
}

fn main() {
    for line in std::io::stdin().lines() {
        let (kind, value): (String, Value) = serde_json::from_str(&line.unwrap()).unwrap();
        let result = match kind.as_str() {
            "NotificationData" => read::<models::NotificationData>(&value),
            "ActiveNotification" => read::<models::ActiveNotification>(&value),
            "ActionPerformed" => read::<models::ActionPerformed>(&value),
            "ActionType" => read::<models::ActionType>(&value),
            "Schedule" => read::<models::Schedule>(&value),
            _ => panic!("unknown type {kind}"),
        };
        let mut record = json!({ "type": kind, "value": value });
        match result {
            Ok(mut read) => {
                if kind == "NotificationData" && value.get("id").is_none() && read.is_object() {
                    read["id"] = json!(0); // it is random
                }
                record["ok"] = json!(read.to_string());
            }
            Err(error) => record["error"] = json!(error),
        }
        println!("{record}");
    }
}
