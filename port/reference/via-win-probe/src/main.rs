use std::collections::HashMap;
use std::fs;
use tauri_utils::resources::ResourcePaths;

fn main() {
    let base = std::env::temp_dir().join("gouri_via_win_probe");
    let _ = fs::remove_dir_all(&base);
    let outside = base.join("outside");
    let inside = outside.join("inside");
    let out_select = outside.join("select");
    let local_select = base.join("select");
    for d in [&inside, &out_select, &local_select] {
        fs::create_dir_all(d).unwrap();
    }
    fs::write(out_select.join("keep"), "OUTSIDE").unwrap();
    fs::write(local_select.join("keep"), "LOCAL").unwrap();
    let via = base.join("via");
    #[cfg(unix)]
    std::os::unix::fs::symlink(&inside, &via).unwrap();
    #[cfg(windows)]
    std::os::windows::fs::symlink_dir(&inside, &via).unwrap();

    std::env::set_current_dir(&base).unwrap();
    let mut m = HashMap::new();
    m.insert("via/../select".to_string(), "out".to_string());
    let items: Vec<_> = ResourcePaths::from_map(&m, true).iter().map(|r| r.unwrap()).collect();
    for it in &items {
        let content = fs::read_to_string(it.path()).unwrap_or_else(|e| format!("ERR:{e}"));
        println!(
            "VIA_PROBE os={} path={:?} target={:?} read={:?}",
            std::env::consts::OS,
            it.path(),
            it.target(),
            content
        );
    }
    let _ = fs::remove_dir_all(&base);
}
