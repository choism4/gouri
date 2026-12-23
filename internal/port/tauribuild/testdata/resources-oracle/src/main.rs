use std::{
    collections::HashMap,
    env,
    fs,
    io::{self, BufRead, Write},
    path::{Path, PathBuf},
};

use tauri_utils::resources::ResourcePaths;

fn write_file(p: &Path, s: &str) {
    if let Some(par) = p.parent() {
        fs::create_dir_all(par).unwrap();
    }
    fs::write(p, s).unwrap();
}

// Creates the exact same fixture on every operating system, including
// `assets/A.TXT` beside `assets/a.txt`. On a case-insensitive filesystem the
// second write overwrites the first; on a case-sensitive filesystem both exist.
fn setup_fixture(fx: &Path) -> PathBuf {
    let app = fx.join("w").join("app");
    for f in [
        "assets/a.txt",
        "assets/b.png",
        "assets/nested/b.txt",
        "assets/nested/deep/c.txt",
        "assets/.hidden.txt",
        "assets/.hd/h.txt",
        "assets/x[1]/i.txt",
        "assets/x[1]/i2.txt",
        "assets/ü.txt",
        "assets/sp ace.txt",
        "assets/a b/c d.txt",
        "LICENSE",
        "one",
        "icons/icon.png",
        "assets/v1.2/f.txt",
        "assets/A.TXT",
    ] {
        write_file(&app.join(f), "x");
    }
    for f in ["shared/s.txt", "shared/sub/t.txt", "top.md"] {
        write_file(&fx.join("w").join(f), "x");
    }
    for d in ["void/inner", "assets/emptydir", "onlylink"] {
        fs::create_dir_all(app.join(d)).unwrap();
    }
    write_file(&app.join("links/f.txt"), "x");
    write_file(&app.join("broken/f.txt"), "x");
    #[cfg(unix)]
    {
        std::os::unix::fs::symlink("assets", app.join("lassets")).unwrap();
        std::os::unix::fs::symlink("a.txt", app.join("assets/la.txt")).unwrap();
        std::os::unix::fs::symlink("../assets/nested", app.join("links/dirlink")).unwrap();
        std::os::unix::fs::symlink("nowhere", app.join("broken/dead")).unwrap();
        std::os::unix::fs::symlink("../assets/nested", app.join("onlylink/dl")).unwrap();
    }
    app
}

fn main() {
    let args: Vec<String> = env::args().collect();
    let in_path = args
        .get(1)
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("../resources_oracle.jsonl"));
    let out_path = args
        .get(2)
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("resources_oracle_out.jsonl"));

    let inp = fs::File::open(&in_path).expect("open input jsonl");
    let mut out = io::BufWriter::new(fs::File::create(&out_path).expect("create output jsonl"));

    let fx = env::temp_dir().join(format!("tauribuild-res-oracle-{}", std::process::id()));
    let _ = fs::remove_dir_all(&fx);
    let app = setup_fixture(&fx);
    let fx_canon = fs::canonicalize(&fx).unwrap_or_else(|_| fx.clone());
    let fx_s = fx_canon.to_str().unwrap().to_owned();
    let app_canon = fs::canonicalize(&app).unwrap_or_else(|_| app.clone());
    env::set_current_dir(&app_canon).unwrap();
    let mut count = 0usize;

    for line in io::BufReader::new(inp).lines() {
        let line = line.unwrap();
        if line.trim().is_empty() {
            continue;
        }
        let v: serde_json::Value = serde_json::from_str(&line).unwrap();
        let walk = v["walk"].as_bool().unwrap();
        let res_v = v["res"].clone();
        let (a, b): (Vec<String>, HashMap<String, String>);
        let mut it = if res_v.is_array() {
            let arr: Vec<String> = serde_json::from_value(res_v.clone()).unwrap();
            a = arr.into_iter().map(|s| s.replace("<FX>", &fx_s)).collect();
            ResourcePaths::new(&a, walk).iter()
        } else {
            let mp: HashMap<String, String> = serde_json::from_value(res_v.clone()).unwrap();
            b = mp
                .into_iter()
                .map(|(k, val)| (k.replace("<FX>", &fx_s), val.replace("<FX>", &fx_s)))
                .collect();
            ResourcePaths::from_map(&b, walk).iter()
        };
        let mut e = Vec::new();
        let mut err = None;
        while let Some(r) = it.next() {
            match r {
                Ok(r) => e.push(format!("{}=>{}", r.path().display(), r.target().display())),
                Err(x) => {
                    err = Some(x.to_string());
                    break;
                }
            }
        }
        e.sort();
        let mut rr: Vec<String> = it
            .rerun_if_changed()
            .iter()
            .map(|p| p.display().to_string())
            .collect();
        if res_v.is_object() {
            rr.sort();
        }
        let want = match err {
            Some(x) => format!("ERR {x}"),
            None => format!("{} RERUN {}", e.join(" , "), rr.join(" , ")),
        }
        .replace(&fx_s, "<FX>")
        .replace('\n', "<NL>");

        let mut rec = serde_json::Map::new();
        rec.insert("res".into(), res_v);
        rec.insert("walk".into(), serde_json::Value::Bool(walk));
        rec.insert("want".into(), serde_json::Value::String(want));
        writeln!(out, "{}", serde_json::Value::Object(rec)).unwrap();
        count += 1;
    }
    drop(out);
    let _ = fs::remove_dir_all(&fx);
    println!("recorded {count} cases to {}", out_path.display());
}
