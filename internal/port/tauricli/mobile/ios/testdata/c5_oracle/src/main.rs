use serde_json::json;
use sublime_fuzzy::best_match;

fn main() {
    let devices = [
        "iPhone 15 Pro",
        "iPhone 15",
        "iPhone 16 Pro Max",
        "iPhone SE (3rd generation)",
        "iPad Pro (12.9-inch) (6th generation)",
        "iPad Air",
        "My iPhone",
        "John's iPhone",
        "Test Device_1-2.3",
        "SoccerCartoonController",
        "SccsCoolController",
        "café iPhone",
        "αβγ Simulator",
        "",
        "iPhone",
        "iphone",
        "IPHONE",
    ];
    let queries = [
        "",
        " ",
        "i",
        "ip",
        "iphone",
        "iPhone",
        "IPHONE",
        "15",
        "15p",
        "15 pro",
        "pro max",
        "se",
        "se3",
        "ipad",
        "ipadpro",
        "12.9",
        "john",
        "my",
        "scc",
        "SCC",
        "cafe",
        "café",
        "αβ",
        "td123",
        "nonexistent",
        "xyz",
        "  i P  ",
        "pro",
        "Pro",
        "MAX",
        "device",
        "gen",
        "6th",
    ];

    let mut fuzzy_rows = Vec::new();
    for q in &queries {
        for t in &devices {
            match best_match(q, t) {
                Some(m) => fuzzy_rows.push(json!({
                    "query": q,
                    "target": t,
                    "matched": true,
                    "score": m.score(),
                })),
                None => fuzzy_rows.push(json!({
                    "query": q,
                    "target": t,
                    "matched": false,
                    "score": 0,
                })),
            }
        }
    }

    // Tie-breaking check matching src/mobile/ios/mod.rs:293-301 (.rev().max_by_key).
    let tie_targets = ["iPhone 15", "iPhone 15", "iPhone 16", "iPhone 15 Pro"];
    let mut tie_rows = Vec::new();
    for q in ["iPhone", "iPhone 15", "pro", "zzz"] {
        let picked = tie_targets
            .iter()
            .enumerate()
            .rev()
            .map(|(i, name)| (i, *name, best_match(q, name).map_or(0, |m| m.score())))
            .max_by_key(|(_, _, s)| *s)
            .unwrap();
        tie_rows.push(json!({
            "query": q,
            "targets": tie_targets,
            "best_idx": picked.0,
            "best_name": picked.1,
            "best_score": picked.2,
            "accepted": picked.2 > 0,
        }));
    }

    let out = json!({
        "crate": "sublime_fuzzy 0.7.0",
        "fuzzy_cases": fuzzy_rows,
        "tie_cases": tie_rows,
    });
    let dir = std::path::PathBuf::from(std::env::args().nth(1).unwrap_or_else(|| ".".to_string()));
    std::fs::create_dir_all(&dir).unwrap();
    let path = dir.join("recordings.json");
    std::fs::write(path, serde_json::to_string_pretty(&out).unwrap() + "\n").unwrap();
    eprintln!("wrote {} fuzzy cases and {} tie cases", fuzzy_rows.len(), tie_rows.len());
}
