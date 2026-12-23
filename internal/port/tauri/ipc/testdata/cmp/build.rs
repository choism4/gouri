use std::env;
use std::fs;
use std::path::PathBuf;

fn main() {
    println!("cargo:rerun-if-env-changed=TAURI_SRC_DIR");
    let manifest_dir = PathBuf::from(env::var("CARGO_MANIFEST_DIR").expect("CARGO_MANIFEST_DIR"));
    let tauri_dir = env::var("TAURI_SRC_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|_| manifest_dir.join("tauri-2.12.7"));
    let tauri_dir = tauri_dir.canonicalize().unwrap_or_else(|e| {
        panic!(
            "cannot find unpacked tauri 2.12.7 at {}: {e} (set TAURI_SRC_DIR)",
            tauri_dir.display()
        )
    });

    let ipc_src = tauri_dir.join("src").join("ipc");
    let out_dir = PathBuf::from(env::var("OUT_DIR").expect("OUT_DIR"));
    let ipc_out = out_dir.join("ipc_mount");
    fs::create_dir_all(&ipc_out).expect("create ipc_mount");

    // Copy the five upstream files verbatim (zero edits) so sibling module
    // declarations (`mod authority;`, `mod protocol;`) resolve against minimal
    // stubs in OUT_DIR without modifying the unpacked crate directory.
    for name in [
        "mod.rs",
        "command.rs",
        "channel.rs",
        "capability_builder.rs",
        "format_callback.rs",
    ] {
        let src = ipc_src.join(name);
        assert!(src.is_file(), "missing {}", src.display());
        let dst = ipc_out.join(name);
        fs::copy(&src, &dst).unwrap_or_else(|e| panic!("copy {}: {e}", src.display()));
    }

    fs::write(
        ipc_out.join("authority.rs"),
        "pub struct CommandScope<T>(pub std::marker::PhantomData<T>);\n\
         pub struct GlobalScope<T>(pub std::marker::PhantomData<T>);\n\
         pub struct Origin;\n\
         pub struct RuntimeAuthority;\n\
         pub struct ScopeObject;\n\
         pub struct ScopeObjectMatch;\n\
         pub struct ScopeValue;\n",
    )
    .expect("write authority stub");
    fs::write(ipc_out.join("protocol.rs"), "").expect("write protocol stub");

    let ipc_mod = ipc_out.join("mod.rs");
    let generated = format!("#[path = {ipc_mod:?}]\npub mod ipc;\n");
    fs::write(out_dir.join("upstream_mounts.rs"), generated).expect("write upstream_mounts.rs");

    println!("cargo::rustc-check-cfg=cfg(mobile)");
    println!("cargo::rustc-check-cfg=cfg(dev)");
}
