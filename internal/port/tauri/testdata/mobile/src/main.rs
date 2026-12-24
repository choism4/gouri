use serde_json::{json, Value};
use std::sync::{Arc, Mutex};
use tauri::{ipc::Channel, test::mock_app};
fn main() {
    let app = mock_app();
    let events = Arc::new(Mutex::new(Vec::new()));
    let out = events.clone();
    let channel = Channel::<Value>::new(move |body| {
        out.lock().unwrap().push(body.deserialize::<Value>()?);
        Ok(())
    });
    channel.send(json!({"index":1})).unwrap();
    channel.clone().send(Value::Null).unwrap();
    println!("{}", json!({
        "multiple":app.supports_multiple_windows(),
        "channel":channel,
        "id":channel.id(),
        "events":*events.lock().unwrap()
    }));
}
