// Cross-platform oracle for tauri 2.12.7 src/scope/fs.rs using unmodified glob 0.3.4.
// Intended for scratch CI runs on Linux (non-UTF-8 names, case-sensitive ext4, symlinks)
// and Windows (verbatim paths, 8.3 short names, trailing dots/spaces, case folding,
// drive-relative paths, other drives, same-machine UNC).
use std::collections::HashSet;
use std::fs::{self, File};
use std::io::{BufWriter, Write};
use std::path::{Path, PathBuf};

use glob::{MatchOptions, Pattern};
use serde_json::json;

fn canonicalize_parent(mut path: PathBuf) -> Option<PathBuf> {
    let mut failed_components: Option<PathBuf> = None;
    loop {
        if let Ok(path) = path.canonicalize() {
            break Some(if let Some(p) = failed_components {
                path.join(p)
            } else {
                path
            });
        }
        if let Some(mut last) = path.iter().next_back().map(PathBuf::from) {
            if !path.pop() {
                break None;
            }
            if let Some(fc) = &failed_components {
                last.push(fc);
            }
            failed_components.replace(last);
        } else {
            break None;
        }
    }
}

fn push_pattern<P: AsRef<Path>>(
    list: &mut HashSet<Pattern>,
    pattern: P,
) -> Result<(), glob::PatternError> {
    let path: PathBuf = pattern.as_ref().components().collect();
    let path_str = path.to_string_lossy();
    list.insert(Pattern::new(&path_str)?);

    #[cfg(windows)]
    {
        use std::path::{Component, Prefix};
        let is_unc = match path.components().next() {
            Some(Component::Prefix(p)) => matches!(p.kind(), Prefix::VerbatimDisk(..)),
            _ => false,
        };
        if is_unc {
            let simplified = path
                .to_str()
                .and_then(|s| s.get(4..))
                .map_or(path.as_path(), Path::new);
            let simplified_str = simplified.to_string_lossy();
            if simplified_str != path_str {
                list.insert(Pattern::new(&simplified_str)?);
            }
        }
    }

    if let Some(p) = canonicalize_parent(path) {
        list.insert(Pattern::new(&p.to_string_lossy())?);
    }
    Ok(())
}

fn try_resolve_symlink_and_canonicalize<P: AsRef<Path>>(path: P) -> std::io::Result<PathBuf> {
    let path = path.as_ref();
    let path = if path.is_symlink() {
        fs::read_link(path)?
    } else {
        path.to_path_buf()
    };
    if !path.exists() {
        Ok(path)
    } else {
        fs::canonicalize(path)
    }
}

fn is_allowed(allowed: &HashSet<Pattern>, forbidden: &HashSet<Pattern>, opts: MatchOptions, path: &Path) -> bool {
    if let Ok(p) = try_resolve_symlink_and_canonicalize(path) {
        let norm: PathBuf = p.components().collect();
        if forbidden.iter().any(|pat| pat.matches_path_with(&norm, opts)) {
            false
        } else {
            allowed.iter().any(|pat| pat.matches_path_with(&norm, opts))
        }
    } else {
        false
    }
}

fn is_forbidden(forbidden: &HashSet<Pattern>, opts: MatchOptions, path: &Path) -> bool {
    if let Ok(p) = try_resolve_symlink_and_canonicalize(path) {
        let norm: PathBuf = p.components().collect();
        forbidden.iter().any(|pat| pat.matches_path_with(&norm, opts))
    } else {
        true
    }
}

fn hex_encode(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        s.push_str(&format!("{b:02x}"));
    }
    s
}

#[cfg(unix)]
fn path_to_bytes(p: &Path) -> Vec<u8> {
    use std::os::unix::ffi::OsStrExt;
    p.as_os_str().as_bytes().to_vec()
}

#[cfg(windows)]
fn path_to_bytes(p: &Path) -> Vec<u8> {
    p.to_string_lossy().as_bytes().to_vec()
}

#[cfg(unix)]
fn default_require_dot() -> bool { true }
#[cfg(windows)]
fn default_require_dot() -> bool { false }

#[cfg(windows)]
fn query_short_name(p: &Path) -> Option<String> {
    let out = std::process::Command::new("cmd")
        .args(["/c", "for", "%I", "in", &format!("\"{}\"", p.display()), "do", "@echo", "%~sI"])
        .output()
        .ok()?;
    if !out.status.success() {
        return None;
    }
    let s = String::from_utf8_lossy(&out.stdout).trim().to_string();
    if s.is_empty() { None } else { Some(s) }
}

fn main() {
    let out_dir = PathBuf::from(std::env::args().nth(1).expect("usage: scope-cross-oracle <out_dir>"));
    let _ = fs::remove_dir_all(&out_dir);
    fs::create_dir_all(&out_dir).unwrap();

    let root = out_dir.join("tree");
    let allow = root.join("allow");
    let sub = allow.join("sub");
    let deep = sub.join("deep");
    let secret = root.join("secret");
    let hidden_dir = allow.join(".hidden");
    let uni = allow.join("café");
    let spaces = allow.join("my dir");
    for d in [&allow, &sub, &deep, &secret, &hidden_dir, &uni, &spaces] {
        fs::create_dir_all(d).unwrap();
    }

    #[allow(unused_mut)]
    let mut files = vec![
        allow.join("a.txt"),
        allow.join("Upper.TXT"),
        allow.join(".env"),
        allow.join("..double"),
        allow.join("file with space.txt"),
        allow.join("LongFileNameForScopeTest.txt"),
        sub.join("b.txt"),
        sub.join(".subdot"),
        deep.join("c.json"),
        hidden_dir.join("h.txt"),
        uni.join("naïve.md"),
        spaces.join("doc.pdf"),
        secret.join("key.pem"),
        secret.join(".secret"),
    ];
    for f in &files {
        File::create(f).unwrap().write_all(b"x").unwrap();
    }

    let mut raw_paths: Vec<PathBuf> = Vec::new();
    let mut non_utf8_count = 0usize;
    #[allow(unused_mut)]
    let mut short_name_count = 0usize;
    let mut symlinks_created = 0usize;

    #[cfg(unix)]
    {
        use std::ffi::OsString;
        use std::os::unix::ffi::OsStringExt;
        use std::os::unix::fs::symlink;

        let bad_file = allow.join(OsString::from_vec(b"bad\xffname.txt".to_vec()));
        let bad_dot = allow.join(OsString::from_vec(b".dot\xfe".to_vec()));
        let bad_dir = allow.join(OsString::from_vec(b"dir\xfd".to_vec()));
        let bad_in_dir = bad_dir.join("in.txt");
        let bad_secret = secret.join(OsString::from_vec(b"key\xff.pem".to_vec()));
        fs::create_dir_all(&bad_dir).unwrap();
        for p in [&bad_file, &bad_dot, &bad_in_dir, &bad_secret] {
            File::create(p).unwrap().write_all(b"x").unwrap();
            files.push(p.clone());
            raw_paths.push(p.clone());
            non_utf8_count += 1;
        }
        let pairs: Vec<(PathBuf, PathBuf)> = vec![
            (secret.join("key.pem"), allow.join("esc_file")),
            (secret.clone(), allow.join("esc_dir")),
            (sub.join("b.txt"), allow.join("ok_link")),
            (PathBuf::from("sub/b.txt"), allow.join("rel_ok")),
            (PathBuf::from("../secret/key.pem"), allow.join("rel_esc")),
            (allow.join("missing.txt"), allow.join("broken_ok")),
            (secret.join("missing.txt"), allow.join("broken_secret")),
            (allow.join("cycle"), allow.join("cycle")),
            (bad_file.clone(), allow.join("link_to_bad")),
            (bad_secret.clone(), allow.join("link_to_bad_secret")),
            (allow.clone(), root.join("allow_alias")),
        ];
        for (target, link) in pairs {
            if symlink(&target, &link).is_ok() {
                symlinks_created += 1;
                raw_paths.push(link);
            }
        }
        // Non-UTF-8 non-existent path too
        let bad_missing = allow.join(OsString::from_vec(b"miss\x80.txt".to_vec()));
        raw_paths.push(bad_missing);
        non_utf8_count += 1;
    }

    #[cfg(windows)]
    {
        use std::os::windows::fs::{symlink_dir, symlink_file};
        let long_f = allow.join("LongFileNameForScopeTest.txt");
        if let Some(short_p) = query_short_name(&long_f) {
            eprintln!("windows 8.3 short name: {} -> {}", long_f.display(), short_p);
            raw_paths.push(PathBuf::from(&short_p));
            raw_paths.push(PathBuf::from(short_p.to_lowercase()));
            raw_paths.push(PathBuf::from(short_p.to_uppercase()));
            short_name_count += 3;
        } else {
            eprintln!("windows 8.3 short name unavailable on this volume");
        }
        // Also probe C:\PROGRA~1 if it exists (NTFS 8.3 short name for C:\Program Files).
        let pf = Path::new(r"C:\Program Files");
        if pf.exists() {
            let short_pf = PathBuf::from(r"C:\PROGRA~1");
            eprintln!("windows C:\\PROGRA~1 exists={}", short_pf.exists());
            raw_paths.push(short_pf);
            short_name_count += 1;
        }
        for pr in [r"\\.\COM1", r"\\.\COM2", r"\\.\NUL", r"C:\PROGRA~1"] {
            let pp = Path::new(pr);
            eprintln!("RUST_PROBE path={pr:?} exists={} canon={:?}", pp.exists(), fs::canonicalize(pp));
        }
        let dd_sec = allow.join(r"..\secret\key.pem");
        eprintln!("RUST_PROBE path={dd_sec:?} exists={} canon={:?}", dd_sec.exists(), fs::canonicalize(&dd_sec));
        let dd_ok = allow.join(r"sub\..\a.txt");
        eprintln!("RUST_PROBE path={dd_ok:?} exists={} canon={:?}", dd_ok.exists(), fs::canonicalize(&dd_ok));
        let canon_allow_str = fs::canonicalize(&allow).unwrap().to_string_lossy().into_owned();
        let verb_dot_file = PathBuf::from(format!(r"{canon_allow_str}\a..b "));
        match File::create(&verb_dot_file).and_then(|mut f| f.write_all(b"x")) {
            Ok(_) => {
                eprintln!("RUST_PROBE created verbatim file {verb_dot_file:?} exists={} canon={:?}", verb_dot_file.exists(), fs::canonicalize(&verb_dot_file));
                raw_paths.push(verb_dot_file.clone());
            }
            Err(e) => eprintln!("RUST_PROBE verbatim file create failed {verb_dot_file:?}: {e}"),
        }
        let verb_a_dotdot = PathBuf::from(format!(r"{canon_allow_str}\a.txt.."));
        let verb_sub_dotdot = PathBuf::from(format!(r"{canon_allow_str}\sub\..\a.txt"));
        let verb_miss_sp = PathBuf::from(format!(r"{canon_allow_str}\miss.. "));
        let plain_trailing_slash = PathBuf::from(format!(r"{}\allow\a.txt\", root.to_string_lossy()));
        for pp in [&verb_a_dotdot, &verb_sub_dotdot, &verb_miss_sp, &plain_trailing_slash] {
            eprintln!("RUST_PROBE path={pp:?} exists={} canon={:?}", pp.exists(), fs::canonicalize(pp));
            raw_paths.push(pp.clone());
        }
        if symlink_file(secret.join("key.pem"), allow.join("esc_file")).is_ok() {
            symlinks_created += 1;
            raw_paths.push(allow.join("esc_file"));
        }
        if symlink_dir(&secret, allow.join("esc_dir")).is_ok() {
            symlinks_created += 1;
            raw_paths.push(allow.join("esc_dir"));
            raw_paths.push(allow.join("esc_dir").join("key.pem"));
        }
        if symlink_file(secret.join("missing.txt"), allow.join("broken_secret")).is_ok() {
            symlinks_created += 1;
            raw_paths.push(allow.join("broken_secret"));
        }
        // NTFS directory junctions (no admin/dev-mode privilege needed).
        let canon_root_j = fs::canonicalize(&root).unwrap().to_string_lossy().into_owned();
        let plain_root_j = root.to_string_lossy().replace('/', "\\");
        let stripped_j = canon_root_j.strip_prefix(r"\\?\").unwrap_or(&canon_root_j).to_string();
        let drive_j = stripped_j.chars().next().unwrap_or('C').to_ascii_uppercase();
        let after_drive_j = stripped_j.get(2..).unwrap_or("");
        for (name, target) in [("junc_secret", &secret), ("junc_sub", &sub)] {
            let link = allow.join(name);
            let link_s = link.to_string_lossy().replace('/', "\\");
            let target_s = target.to_string_lossy().replace('/', "\\");
            let status = std::process::Command::new("cmd")
                .args(["/c", "mklink", "/J", &link_s, &target_s])
                .output();
            if let Ok(out) = status {
                if out.status.success() {
                    symlinks_created += 1;
                    raw_paths.push(link.clone());
                    raw_paths.push(link.join("key.pem"));
                    raw_paths.push(link.join("b.txt"));
                    eprintln!("windows junction created: {} -> {}", link_s, target_s);
                } else {
                    eprintln!("windows junction failed: {}", String::from_utf8_lossy(&out.stderr).trim());
                }
            }
        }
        // Explicit ".." after junctions (both plain and verbatim).
        for rel in [
            r"allow\junc_secret\..\allow\a.txt",
            r"allow\junc_secret\..\secret\key.pem",
            r"allow\junc_secret\..\key.pem",
            r"allow\junc_sub\..\a.txt",
            r"allow\junc_sub\..\..\secret\key.pem",
            r"allow\junc_sub\..\junc_secret\key.pem",
            r"allow\junc_sub\..\junc_secret\..\allow\a.txt",
        ] {
            raw_paths.push(PathBuf::from(format!(r"{plain_root_j}\{rel}")));
            raw_paths.push(PathBuf::from(format!(r"{canon_root_j}\{rel}")));
            raw_paths.push(PathBuf::from(format!(r"\\localhost\{drive_j}${after_drive_j}\{rel}")));
            raw_paths.push(PathBuf::from(format!(r"\\?\UNC\localhost\{drive_j}${after_drive_j}\{rel}")));
        }
        // Seeded xorshift64 random Windows paths: junctions, .., trailing dots/spaces, 8.3, UNC, verbatim.
        let mut rng: u64 = 0x5c09_e187_cafe_babe;
        let next_u64 = |s: &mut u64| -> u64 {
            let mut x = *s;
            x ^= x << 13;
            x ^= x >> 7;
            x ^= x << 17;
            *s = x;
            x
        };
        let prefixes = [
            stripped_j.clone(),
            canon_root_j.clone(),
            format!(r"\\localhost\{drive_j}${after_drive_j}"),
            format!(r"\\?\UNC\localhost\{drive_j}${after_drive_j}"),
            format!(r"\\127.0.0.1\{drive_j}${after_drive_j}"),
            format!("//?/{}", stripped_j.replace('\\', "/")),
            format!(r"\\.\{}", stripped_j),
            r"C:\PROGRA~1".to_string(),
            r"\\?\C:\PROGRA~1".to_string(),
            format!("{drive_j}:"),
        ];
        let segs = ["allow", "sub", "deep", "secret", "junc_secret", "junc_sub", "..", ".", ".hidden", "café", ""];
        let leaves = ["a.txt", "A.TXT", "a.txt.", "a.txt ", "a.txt..", "a..b ", "miss.. ", "key.pem", ".env", "..double", "b.txt", "c.json"];
        for _ in 0..240 {
            let pfx = &prefixes[(next_u64(&mut rng) as usize) % prefixes.len()];
            let depth = 1 + ((next_u64(&mut rng) as usize) % 5);
            let mut s = pfx.clone();
            let use_fwd = (next_u64(&mut rng) % 4) == 0 && !pfx.starts_with(r"\\?\");
            let sep_ch = if use_fwd { '/' } else { '\\' };
            for _ in 0..depth {
                let seg = segs[(next_u64(&mut rng) as usize) % segs.len()];
                s.push(sep_ch);
                s.push_str(seg);
            }
            let leaf = leaves[(next_u64(&mut rng) as usize) % leaves.len()];
            s.push(sep_ch);
            s.push_str(leaf);
            if (next_u64(&mut rng) % 6) == 0 {
                s.push(sep_ch);
            }
            raw_paths.push(PathBuf::from(s));
        }
        // Also explicitly include verbatim "/" inside body (not a separator in verbatim paths).
        raw_paths.push(PathBuf::from(format!(r"{canon_root_j}\allow/..\secret\key.pem")));
        raw_paths.push(PathBuf::from(format!(r"{canon_root_j}\allow/sub\..\a.txt")));
        raw_paths.push(PathBuf::from(format!(r"\\?\unc\localhost\{drive_j}${after_drive_j}\allow\..\secret\key.pem")));
        raw_paths.push(PathBuf::from(format!(r"\\.\{stripped_j}\allow\..\secret\key.pem")));
        raw_paths.push(PathBuf::from(format!("//?/{}/allow/../secret/key.pem", stripped_j.replace('\\', "/"))));
        raw_paths.push(PathBuf::from(format!(r"\\?\{drive_j}:\..")));
        raw_paths.push(PathBuf::from(format!(r"\\?\{drive_j}:a\..\b")));
    }

    let canon_root = fs::canonicalize(&root).unwrap();
    let rs = canon_root.to_string_lossy().into_owned();
    let rraw = root.to_string_lossy().into_owned();

    // Also include UTF-8 string view of tree paths and edge variants
    for f in &files {
        if let Some(s) = f.to_str() {
            raw_paths.push(PathBuf::from(s));
            raw_paths.push(PathBuf::from(s.to_lowercase()));
            raw_paths.push(PathBuf::from(s.to_uppercase()));
        }
    }
    let sep = std::path::MAIN_SEPARATOR;
    for extra in [
        "allow/a.txt",
        "allow/a.txt.",
        "allow/a.txt ",
        "allow/a.txt..",
        "allow/a.txt. ",
        "allow./a.txt",
        "allow /a.txt",
        "allow/missing.txt",
        "allow/missing.",
        "allow/missing ",
        "allow/sub/../a.txt",
        "allow/../secret/key.pem",
        "allow/sub/../../secret/key.pem",
        "allow/./a.txt",
        "allow//a.txt",
        "allow/a.txt/",
        "allow/café/naïve.md",
        "allow/CAFÉ/NAÏVE.MD",
        "allow/.env",
        "allow/.hidden/h.txt",
        "allow/..double",
        "allow/my dir/doc.pdf",
        "allow/nonexist/x.txt",
        "secret/key.pem",
        "secret/.secret",
        "allow_alias/a.txt",
        "allow_alias/missing.txt",
        "allow/esc_dir/key.pem",
        "allow/broken_ok",
        "allow/broken_secret",
    ] {
        let mapped = extra.replace('/', &sep.to_string());
        raw_paths.push(PathBuf::from(format!("{rs}{sep}{mapped}")));
        raw_paths.push(PathBuf::from(format!("{rraw}{sep}{mapped}")));
    }

    // Windows-specific probes: verbatim, UNC, drive-relative, other drives, device namespace.
    let mut extra_suites: Vec<(String, Vec<String>, Vec<String>, Option<bool>)> = Vec::new();
    #[cfg(windows)]
    {
        let stripped = rs.strip_prefix(r"\\?\").unwrap_or(&rs).to_string();
        let drive = stripped.chars().next().unwrap_or('C').to_ascii_uppercase();
        let after_drive = stripped.get(2..).unwrap_or("");
        let other_drive = if drive == 'C' { 'D' } else { 'C' };

        for p in [
            format!(r"{stripped}\allow\a.txt"),
            format!(r"{stripped}\allow\A.TXT"),
            format!(r"{stripped}\allow\a.txt."),
            format!(r"{stripped}\allow\a.txt "),
            format!(r"{stripped}\allow\Upper.TXT"),
            format!(r"{stripped}\allow\café\naïve.md"),
            format!(r"{stripped}\allow\CAFÉ\NAÏVE.MD"),
            format!(r"{}\allow\a.txt", stripped.to_lowercase()),
            format!(r"\\?\{stripped}\allow\a.txt"),
            format!(r"\\?\{stripped}\allow\missing.txt"),
            format!(r"\\?\{stripped}\secret\key.pem"),
            format!(r"\\localhost\{drive}${after_drive}\allow\a.txt"),
            format!(r"\\127.0.0.1\{drive}${after_drive}\allow\a.txt"),
            format!(r"\\?\UNC\localhost\{drive}${after_drive}\allow\a.txt"),
            format!(r"\\?\UNC\127.0.0.1\{drive}${after_drive}\allow\a.txt"),
            format!(r"\\localhost\{drive}${after_drive}\allow\missing.txt"),
            format!(r"\\?\UNC\localhost\{drive}${after_drive}\allow\missing.txt"),
            format!(r"{drive}:foo.txt"),
            format!(r"{drive}:allow\a.txt"),
            format!(r"{drive}:..\secret\key.pem"),
            format!(r"{other_drive}:\Windows\win.ini"),
            format!(r"{other_drive}:\other.txt"),
            r"\\.\COM1".to_string(),
            r"\\.\COM2".to_string(),
            r"\\.\NUL".to_string(),
            format!("{}/allow/a.txt", stripped.replace('\\', "/")),
        ] {
            raw_paths.push(PathBuf::from(p));
        }

        extra_suites.push(("win_verbatim_globstar".into(), vec![format!(r"\\?\{stripped}\allow\**")], vec![], None));
        extra_suites.push(("win_plain_globstar".into(), vec![format!(r"{stripped}\allow\**")], vec![], None));
        extra_suites.push(("win_unc_globstar".into(), vec![format!(r"\\localhost\{drive}${after_drive}\allow\**")], vec![], None));
        extra_suites.push(("win_verbatim_unc_globstar".into(), vec![format!(r"\\?\UNC\localhost\{drive}${after_drive}\allow\**")], vec![], None));
        extra_suites.push(("win_disk_root".into(), vec![format!(r"\\?\{drive}:\**")], vec![format!(r"{stripped}\secret\**")], None));
        extra_suites.push(("win_device_com1".into(), vec![r"\\.\COM1".into()], vec![], None));
        extra_suites.push(("win_drive_relative".into(), vec![format!(r"{drive}:allow\**")], vec![], None));
        extra_suites.push(("win_dot_true".into(), vec![format!(r"{stripped}\allow\**")], vec![], Some(true)));
        extra_suites.push(("win_dot_false".into(), vec![format!(r"{stripped}\allow\**")], vec![], Some(false)));
        if Path::new(r"C:\Program Files").exists() {
            extra_suites.push(("win_program_files_8dot3".into(), vec![r"C:\Program Files\**".into(), r"C:\Program Files".into()], vec![], None));
        }
    }

    // Add generated paths across depths, dots, cases, extensions
    for d in ["allow", "allow/sub", "allow/sub/deep", "allow/.hidden", "allow/nonexist", "secret"] {
        for b in ["f", "F", "foo", "FOO", ".dot", "..two", "a b", "café", "trailing.", "trailing "] {
            for ext in ["", ".txt", ".TXT", ".md", ".pem", ".env"] {
                let rel = format!("{d}/{b}{ext}").replace('/', &sep.to_string());
                raw_paths.push(PathBuf::from(format!("{rs}{sep}{rel}")));
            }
        }
    }
    raw_paths.push(PathBuf::from(""));
    raw_paths.push(PathBuf::from("relative/file.txt"));
    raw_paths.push(PathBuf::from("../escape.txt"));

    // Deduplicate by raw bytes
    let mut seen_bytes: HashSet<Vec<u8>> = HashSet::new();
    raw_paths.retain(|p| seen_bytes.insert(path_to_bytes(p)));

    let mut suites: Vec<(String, Vec<String>, Vec<String>, Option<bool>)> = vec![
        ("allow_star".into(), vec![format!("{rs}{sep}allow{sep}*")], vec![], None),
        ("allow_globstar".into(), vec![format!("{rs}{sep}allow{sep}**")], vec![], None),
        ("allow_globstar_dot_false".into(), vec![format!("{rs}{sep}allow{sep}**")], vec![], Some(false)),
        ("allow_globstar_dot_true".into(), vec![format!("{rs}{sep}allow{sep}**")], vec![], Some(true)),
        ("allow_globstar_forbid_secret".into(), vec![format!("{rs}{sep}allow{sep}**")], vec![format!("{rs}{sep}secret{sep}**")], None),
        ("allow_globstar_forbid_sub".into(), vec![format!("{rs}{sep}allow{sep}**")], vec![format!("{rs}{sep}allow{sep}sub{sep}**")], None),
        ("allow_globstar_forbid_upper".into(), vec![format!("{rs}{sep}allow{sep}**")], vec![format!("{rs}{sep}allow{sep}UPPER.TXT")], None),
        ("allow_alias_globstar".into(), vec![format!("{rraw}{sep}allow_alias{sep}**")], vec![], None),
        ("allow_unicode".into(), vec![format!("{rs}{sep}allow{sep}café{sep}**")], vec![], None),
        ("allow_unicode_upper".into(), vec![format!("{rs}{sep}allow{sep}CAFÉ{sep}**")], vec![], None),
        ("allow_txt_only".into(), vec![format!("{rs}{sep}allow{sep}**{sep}*.txt")], vec![], None),
        ("allow_hidden_dir".into(), vec![format!("{rs}{sep}allow{sep}.hidden{sep}**")], vec![], None),
        ("allow_spaces".into(), vec![format!("{rs}{sep}allow{sep}my dir{sep}**")], vec![], None),
        ("allow_dotdot".into(), vec![format!("{rs}{sep}allow{sep}sub{sep}..{sep}a.txt")], vec![], None),
        ("allow_nonexist".into(), vec![format!("{rs}{sep}allow{sep}nonexist{sep}**")], vec![], None),
        ("forbid_only".into(), vec![], vec![format!("{rs}{sep}**")], None),
    ];
    suites.extend(extra_suites);

    let mut specs = Vec::new();
    let mut w = BufWriter::new(File::create(out_dir.join("scope_decisions.jsonl")).unwrap());
    let mut total = 0usize;
    let mut allows = 0usize;

    for (id, allow_pats, forbid_pats, req_dot) in suites {
        let mut a_set = HashSet::new();
        for p in &allow_pats {
            push_pattern(&mut a_set, p).unwrap();
        }
        let mut f_set = HashSet::new();
        for p in &forbid_pats {
            push_pattern(&mut f_set, p).unwrap();
        }
        if id == "allow_dotdot" {
            let mut ps: Vec<String> = a_set.iter().map(|x| x.as_str().to_string()).collect();
            ps.sort();
            eprintln!("DEBUG_SUITE allow_dotdot allow_pats={allow_pats:?} compiled={ps:?}");
        }
        let opts = MatchOptions {
            require_literal_separator: true,
            require_literal_leading_dot: req_dot.unwrap_or_else(default_require_dot),
            ..Default::default()
        };
        for p in &raw_paths {
            let a = is_allowed(&a_set, &f_set, opts, p);
            let f = is_forbidden(&f_set, opts, p);
            if a {
                allows += 1;
            }
            let pb = path_to_bytes(p);
            serde_json::to_writer(&mut w, &json!({
                "suite": id,
                "path_hex": hex_encode(&pb),
                "allowed": a,
                "forbidden": f,
            })).unwrap();
            w.write_all(b"\n").unwrap();
            total += 1;
        }
        specs.push(json!({
            "id": id,
            "allow": allow_pats,
            "forbid": forbid_pats,
            "require_dot": req_dot,
        }));
    }
    w.flush().unwrap();
    fs::write(out_dir.join("scope_suites.json"), serde_json::to_vec(&specs).unwrap()).unwrap();
    eprintln!(
        "scope-cross-oracle os={} suites={} paths={} total={} allows={} non_utf8={} short_names={} symlinks={}",
        std::env::consts::OS,
        specs.len(),
        raw_paths.len(),
        total,
        allows,
        non_utf8_count,
        short_name_count,
        symlinks_created,
    );
}
