// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//! Writes the trace of trace.go. Both probes have it.

use std::{
  collections::BTreeMap,
  sync::{Arc, Mutex},
  thread::sleep,
  time::{Duration, Instant},
};

use serde_json::{json, Map, Value};
use tauri_runtime::Result;

/// How long nothing may happen before a step is over, and how long to wait at most.
pub const QUIET: Duration = Duration::from_millis(500);
pub const PATIENCE: Duration = Duration::from_secs(20);
pub const WHOLE_RUN: Duration = Duration::from_secs(180);

pub struct Trace {
  scenario: &'static str,
  steps: Vec<Value>,
  name: String,
  events: Vec<Value>,
  last: Instant,
  facts: BTreeMap<String, Value>,
  // When, in milliseconds after the step began. Not compared; see trace.go.
  began: Instant,
  at: Vec<u64>,
  waited: BTreeMap<String, u64>,
  pub complete: bool,
}

#[derive(Clone)]
pub struct Recorder(pub Arc<Mutex<Trace>>);

impl Recorder {
  pub fn new(scenario: &'static str) -> Self {
    Self(Arc::new(Mutex::new(Trace {
      scenario,
      steps: Vec::new(),
      name: "launch".into(),
      events: Vec::new(),
      last: Instant::now(),
      facts: BTreeMap::new(),
      began: Instant::now(),
      at: Vec::new(),
      waited: BTreeMap::new(),
      complete: false,
    })))
  }

  pub fn event(&self, name: &str, data: Value) {
    let mut t = self.0.lock().unwrap();
    t.last = Instant::now();
    let mut event = Map::new();
    event.insert("name".into(), name.into());
    if !data.is_null() {
      event.insert("data".into(), data);
    }
    t.events.push(event.into());
    let at = (t.last - t.began).as_millis() as u64;
    t.at.push(at);
  }

  pub fn fact<T: Into<Value>>(&self, name: &str, value: Result<T>) {
    let value = value.map_or_else(|_| "(error)".into(), Into::into);
    self.0.lock().unwrap().facts.insert(name.into(), value);
  }

  /// Ends the step and begins the next.
  pub fn cut(&self, next: &str) {
    let mut t = self.0.lock().unwrap();
    let (events, facts) = (std::mem::take(&mut t.events), std::mem::take(&mut t.facts));
    let name = std::mem::replace(&mut t.name, next.into());
    let (at, waited) = (std::mem::take(&mut t.at), std::mem::take(&mut t.waited));
    let step = json!({
      "name": name, "streams": {"host": events}, "facts": facts,
      "millis": t.began.elapsed().as_millis() as u64, "at": at, "waited": waited,
    });
    t.steps.push(step);
    t.last = Instant::now();
    t.began = t.last;
  }

  /// Asks until the answer is yes, and writes down when that was. See until in trace.go.
  #[allow(dead_code)] // only the scenario "macos" has an animation to wait for
  pub fn until(&self, name: &str, asked: impl Fn() -> Result<bool>) {
    let begin = Instant::now();
    while begin.elapsed() < PATIENCE {
      if matches!(asked(), Ok(true)) {
        let mut t = self.0.lock().unwrap();
        let at = t.began.elapsed().as_millis() as u64;
        t.waited.insert(name.into(), at);
        return;
      }
      sleep(Duration::from_millis(20));
    }
    self.event("the probe gave up waiting", Value::Null);
  }

  /// Waits for the event, and then until nothing more happens.
  pub fn settle(&self, event: Option<(&str, Value)>) {
    let begin = Instant::now();
    while begin.elapsed() < PATIENCE {
      sleep(Duration::from_millis(20));
      let t = self.0.lock().unwrap();
      let seen = event.as_ref().is_none_or(|(name, data)| {
        t.events.iter().any(|e| e["name"] == *name && (data.is_null() || e["data"] == *data))
      });
      if seen && t.last.elapsed() > QUIET {
        return;
      }
    }
    self.event("the probe gave up waiting", Value::Null);
  }

  pub fn save(&self) {
    let t = self.0.lock().unwrap();
    let run = std::env::args().nth(2).and_then(|n| n.parse().ok()).unwrap_or(1);
    let id = format!("tauri-{}-{run}", std::process::id());
    let trace = json!({
      "format": 2, "runtime": "tauri", "os": std::env::consts::OS.replace("macos", "darwin"),
      "scenario": t.scenario, "run": run, "runId": id, "recording": id, "build": "tauri",
      "steps": t.steps, "complete": t.complete,
    });
    let file = std::env::args().nth(1).expect("the file to write");
    std::fs::write(file, serde_json::to_string_pretty(&trace).unwrap() + "\n").unwrap();
  }
}
