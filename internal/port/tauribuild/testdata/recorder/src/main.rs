use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;
use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use tauri_build::{AppManifest, Attributes, DefaultPermissionRule, InlinedPlugin, WindowsAttributes};

#[derive(Serialize, Deserialize)]
struct Record {
    scenario: String,
    ok: bool,
    error: Option<String>,
    directives: Vec<String>,
    files: BTreeMap<String, String>,
}

fn write_file(path: &Path, content: &str) {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent).expect("create_dir_all");
    }
    fs::write(path, content).expect("write");
}

fn setup_base_project(dir: &Path, tauri_conf: &str, cargo_toml: &str) -> PathBuf {
    let out_dir = dir.join("target").join("debug").join("build").join("demo-012345").join("out");
    fs::create_dir_all(&out_dir).expect("create out_dir");
    write_file(&dir.join("tauri.conf.json"), tauri_conf);
    write_file(&dir.join("Cargo.toml"), cargo_toml);
    write_file(&dir.join("src").join("main.rs"), "fn main() {}\n");
    out_dir
}

fn collect_relative_files(root: &Path, targets: &[&str]) -> BTreeMap<String, String> {
    let mut map = BTreeMap::new();
    for rel in targets {
        let p = root.join(rel);
        if p.is_file() {
            if let Ok(content) = fs::read_to_string(&p) {
                map.insert((*rel).to_string(), content);
            }
        }
    }
    map
}

fn base_conf(identifier: &str) -> String {
    format!(
        r#"{{
  "productName": "Demo App",
  "version": "1.2.3+42",
  "identifier": "{identifier}",
  "app": {{
    "security": {{
      "csp": null
    }}
  }},
  "bundle": {{
    "active": false
  }}
}}"#
    )
}

fn base_cargo(tauri_build_features: &str, tauri_features: &str) -> String {
    format!(
        r#"[package]
name = "demo-app"
version = "1.2.3"
edition = "2024"

[dependencies]
tauri = {{ version = "2", features = [{tauri_features}] }}

[build-dependencies]
tauri-build = {{ version = "2", features = [{tauri_build_features}] }}
"#
    )
}

fn run_single_scenario(scenario: &str, work: &Path) -> Record {
    let mut attrs = Attributes::new();
    let mut files_to_collect: Vec<&str> = vec![];
    let out_dir = match scenario {
        "linux_minimal_dev" => {
            let out = setup_base_project(work, &base_conf("com.example.my-app_test"), &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "darwin_release_min_sys" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.my-org.sub_dir.app-name",
  "bundle": {
    "macOS": {
      "minimumSystemVersion": "12.0"
    }
  }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "macos");
                env::set_var("TARGET", "aarch64-apple-darwin");
                env::set_var("DEP_TAURI_DEV", "false");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "ios_deployment_target" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.ios-app",
  "bundle": {
    "iOS": {
      "minimumSystemVersion": "16.0"
    }
  }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "ios");
                env::set_var("TARGET", "aarch64-apple-ios");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "android_gradle_generation" => {
            let proj = work.join("android-proj");
            fs::create_dir_all(proj.join("app")).unwrap();
            let out = setup_base_project(work, &base_conf("com.example.android-app"), &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "android");
                env::set_var("TARGET", "aarch64-linux-android");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
                env::set_var("TAURI_ANDROID_PROJECT_PATH", &proj);
                env::set_var("DEP_TAURI_ANDROID_LIBRARY_PATH", work.join("libs").join("tauri"));
                env::set_var("DEP_MY_PLUGIN_ANDROID_LIBRARY_PATH", work.join("libs").join("my-plugin"));
            }
            files_to_collect = vec![
                "android-proj/tauri.settings.gradle",
                "android-proj/app/tauri.build.gradle.kts",
            ];
            out
        }
        "static_vcruntime_env_warning" => {
            let out = setup_base_project(work, &base_conf("com.example.app"), &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
                env::set_var("STATIC_VCRUNTIME", "false");
            }
            out
        }
        "tauri_config_merge_override" => {
            let out = setup_base_project(work, &base_conf("com.example.before"), &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "false");
                env::set_var("OUT_DIR", &out);
                env::set_var("TAURI_CONFIG", r#"{"identifier":"org.override.after-merge"}"#);
            }
            out
        }
        "manifest_mismatch_isolation" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.iso",
  "app": {
    "security": {
      "pattern": { "use": "isolation", "options": { "dir": "../iso" } }
    }
  }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", "\"isolation\""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "manifest_mismatch_tauri_features" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.feat",
  "app": {
    "macOSPrivateApi": true
  }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", "\"protocol-asset\""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "windows_missing_default_icon" => {
            let out = setup_base_project(work, &base_conf("com.example.win"), &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "windows");
                env::set_var("CARGO_CFG_TARGET_ENV", "msvc");
                env::set_var("CARGO_CFG_TARGET_ARCH", "x86_64");
                env::set_var("TARGET", "x86_64-pc-windows-msvc");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
                env::set_var("CARGO_MANIFEST_DIR", work);
                env::set_var("CARGO_PKG_NAME", "demo-app");
                env::set_var("CARGO_PKG_VERSION", "1.2.3");
                env::set_var("CARGO_PKG_VERSION_MAJOR", "1");
                env::set_var("CARGO_PKG_VERSION_MINOR", "2");
                env::set_var("CARGO_PKG_VERSION_PATCH", "3");
                env::set_var("CARGO_PKG_DESCRIPTION", "demo");
            }
            out
        }
        "windows_missing_explicit_icon" => {
            let out = setup_base_project(work, &base_conf("com.example.win"), &base_cargo("", ""));
            attrs = attrs.windows_attributes(
                WindowsAttributes::new().window_icon_path("custom/missing.ico"),
            );
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "windows");
                env::set_var("CARGO_CFG_TARGET_ENV", "msvc");
                env::set_var("CARGO_CFG_TARGET_ARCH", "x86_64");
                env::set_var("TARGET", "x86_64-pc-windows-msvc");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
                env::set_var("CARGO_MANIFEST_DIR", work);
                env::set_var("CARGO_PKG_NAME", "demo-app");
                env::set_var("CARGO_PKG_VERSION", "1.2.3");
                env::set_var("CARGO_PKG_VERSION_MAJOR", "1");
                env::set_var("CARGO_PKG_VERSION_MINOR", "2");
                env::set_var("CARGO_PKG_VERSION_PATCH", "3");
                env::set_var("CARGO_PKG_DESCRIPTION", "demo");
            }
            out
        }
        "acl_app_and_inlined_plugin_ok" => {
            let out = setup_base_project(work, &base_conf("com.example.acl"), &base_cargo("", ""));
            write_file(
                &work.join("capabilities").join("default.json"),
                r#"{
  "identifier": "default",
  "windows": ["main"],
  "permissions": ["allow-greet", "demo-plug:default", "demo-plug:allow-ping"]
}"#,
            );
            attrs = attrs
                .app_manifest(AppManifest::new().commands(&["greet"]))
                .plugin(
                    "demo-plug",
                    InlinedPlugin::new()
                        .commands(&["ping"])
                        .default_permission(DefaultPermissionRule::AllowAllCommands),
                );
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            files_to_collect = vec![
                "permissions/autogenerated/greet.toml",
                "target/debug/build/demo-012345/out/plugins/demo-plug/default.toml",
                "target/debug/build/demo-012345/out/plugins/demo-plug/ping.toml",
                "target/debug/build/demo-012345/out/__global-api-script.js",
            ];
            out
        }
        "acl_typo_suggestion" => {
            let out = setup_base_project(work, &base_conf("com.example.acl"), &base_cargo("", ""));
            write_file(
                &work.join("capabilities").join("default.json"),
                r#"{
  "identifier": "default",
  "windows": ["main"],
  "permissions": ["demo-plug:allow-set-titel"]
}"#,
            );
            attrs = attrs.plugin(
                "demo-plug",
                InlinedPlugin::new()
                    .commands(&["set_title"])
                    .default_permission(DefaultPermissionRule::AllowAllCommands),
            );
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "acl_missing_allow_prefix_suggestion" => {
            let out = setup_base_project(work, &base_conf("com.example.acl"), &base_cargo("", ""));
            write_file(
                &work.join("capabilities").join("default.json"),
                r#"{
  "identifier": "default",
  "windows": ["main"],
  "permissions": ["echo"]
}"#,
            );
            attrs = attrs.app_manifest(AppManifest::new().commands(&["echo"]));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "copy_resources_and_sidecar" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.copy",
  "bundle": {
    "resources": ["res/hello.txt"],
    "externalBin": ["bin/helper"]
  }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            write_file(&work.join("res").join("hello.txt"), "hello resource");
            write_file(&work.join("bin").join("helper-x86_64-unknown-linux-gnu"), "fake-bin");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            files_to_collect = vec![
                "target/debug/res/hello.txt",
                "target/debug/helper",
            ];
            out
        }
        "sidecar_same_as_package_name" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.conflict",
  "bundle": {
    "externalBin": ["bin/demo-app"]
  }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            write_file(&work.join("bin").join("demo-app-x86_64-unknown-linux-gnu"), "fake-bin");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "config_path_with_spaces_and_parent" => {
            let sub = work.join("my configs");
            let out = setup_base_project(work, &base_conf("com.example.root"), &base_cargo("", ""));
            write_file(&sub.join("tauri.conf.json"), &base_conf("com.example.spaced"));
            attrs = attrs.config_path("my configs/tauri.conf.json");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "out_dir_missing_build_ancestor" => {
            let out = work.join("flat-out");
            fs::create_dir_all(&out).unwrap();
            write_file(&work.join("tauri.conf.json"), &base_conf("com.example.flat"));
            write_file(&work.join("Cargo.toml"), &base_cargo("", ""));
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "global_api_script_env" => {
            let out = setup_base_project(work, &base_conf("com.example.api"), &base_cargo("", ""));
            let my_api = work.join("my-api.js");
            let tauri_api = work.join("tauri-api.js");
            write_file(&my_api, "console.log('my');\n");
            write_file(&tauri_api, "console.log('tauri');\n");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
                env::set_var("DEP_MY_GLOBAL_API_SCRIPT_PATH", &my_api);
                env::set_var("DEP_TAURI_GLOBAL_API_SCRIPT_PATH", &tauri_api);
            }
            files_to_collect = vec!["target/debug/build/demo-012345/out/__global-api-script.js"];
            out
        }
        "remove_unused_commands_project_dir" => {
            let out = setup_base_project(work, &base_conf("com.example.rm"), &base_cargo("", ""));
            write_file(
                &work.join("permissions").join("can-read.toml"),
                "[[permission]]\nidentifier = \"can-read\"\ncommands.allow = [\"read_file\"]\n",
            );
            write_file(
                &work.join("capabilities").join("default.json"),
                r#"{"identifier":"default","windows":["main"],"permissions":["can-read"]}"#,
            );
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
                env::set_var("REMOVE_UNUSED_COMMANDS", work);
            }
            files_to_collect = vec!["target/debug/build/demo-012345/out/allowed-commands.json"];
            out
        }
        "remove_unused_commands_nonexistent_true" => {
            let out = setup_base_project(work, &base_conf("com.example.rmbad"), &base_cargo("", ""));
            write_file(
                &work.join("permissions").join("can-read.toml"),
                "[[permission]]\nidentifier = \"can-read\"\ncommands.allow = [\"read_file\"]\n",
            );
            write_file(
                &work.join("capabilities").join("default.json"),
                r#"{"identifier":"default","windows":["main"],"permissions":["can-read"]}"#,
            );
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
                env::set_var("REMOVE_UNUSED_COMMANDS", "true");
            }
            out
        }
        "manifest_error_before_acl_error" => {
            let out = setup_base_project(work, &base_conf("com.example.order"), &base_cargo("\"isolation\"", ""));
            write_file(
                &work.join("capabilities").join("default.json"),
                r#"{"identifier":"default","windows":["main"],"permissions":["missing-perm"]}"#,
            );
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "resource_map_relative_watch" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.mapwatch",
  "bundle": {
    "resources": {"assets/data.txt": "nested/data.txt"}
  }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            write_file(&work.join("assets").join("data.txt"), "mapped-data");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            files_to_collect = vec!["target/debug/nested/data.txt"];
            out
        }
        "resource_glob_star_literal_sep" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.globstar",
  "bundle": { "resources": ["assets/*.txt"] }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            write_file(&work.join("assets").join("a.txt"), "top");
            write_file(&work.join("assets").join("nested").join("b.txt"), "nested");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            files_to_collect = vec!["target/debug/assets/a.txt"];
            out
        }
        "resource_glob_no_match" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.globmiss",
  "bundle": { "resources": ["assets/*.png"] }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            write_file(&work.join("assets").join("a.txt"), "top");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "resource_map_empty_dest" => {
            let conf = r#"{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.mapempty",
  "bundle": { "resources": {"assets/a.txt": ""} }
}"#;
            let out = setup_base_project(work, conf, &base_cargo("", ""));
            write_file(&work.join("assets").join("a.txt"), "empty-dest");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            files_to_collect = vec!["target/debug/a.txt"];
            out
        }
        "resource_abs_source_slice" => {
            let abs_src = work.join("abs").join("x.txt");
            let conf = format!(
                r#"{{
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "com.example.abssrc",
  "bundle": {{ "resources": [{}] }}
}}"#,
                serde_json::to_string(&abs_src.to_string_lossy()).unwrap()
            );
            let out = setup_base_project(work, &conf, &base_cargo("", ""));
            write_file(&abs_src, "abs-content");
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            let rel_dst = format!("target/debug/_root_{}", abs_src.to_string_lossy());
            // collect dynamically below
            let _ = rel_dst;
            out
        }
        "cargo_workspace_root_inherited_isolation" => {
            let cargo = r#"[workspace]
members = []

[workspace.dependencies]
tauri-build = { version = "2", features = ["isolation"] }

[package]
name = "ws-root"
version = "0.1.0"
edition = "2024"

[build-dependencies]
tauri-build.workspace = true
"#;
            let out = setup_base_project(work, &base_conf("com.example.wsroot"), cargo);
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "cargo_workspace_member_inherited_feature" => {
            let ws_cargo = r#"[workspace]
members = ["member"]

[workspace.dependencies]
tauri = { version = "2", features = ["macos-private-api"] }
"#;
            let member_cargo = r#"[package]
name = "ws-member"
version = "0.1.0"
edition = "2024"

[dependencies]
tauri = { workspace = true, features = ["protocol-asset"] }
"#;
            write_file(&work.join("Cargo.toml"), ws_cargo);
            let member = work.join("member");
            let out = setup_base_project(&member, &base_conf("com.example.wsmem"), member_cargo);
            env::set_current_dir(&member).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "cargo_malformed_features_string" => {
            let cargo = r#"[package]
name = "bad-feat"
version = "0.1.0"
edition = "2024"

[build-dependencies]
tauri-build = { version = "2", features = "isolation" }
"#;
            let out = setup_base_project(work, &base_conf("com.example.badfeat"), cargo);
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        "cargo_workspace_false_rejected" => {
            let cargo = r#"[package]
name = "bad-ws"
version = "0.1.0"
edition = "2024"

[build-dependencies]
tauri-build = { workspace = false }
"#;
            let out = setup_base_project(work, &base_conf("com.example.badws"), cargo);
            env::set_current_dir(work).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        s if s.starts_with("gen_res_") => {
            // 24 generated resource pattern cases covering slice/map, globs, empty dest,
            // nested dirs, ../, and missing patterns.
            let idx: usize = s.strip_prefix("gen_res_").unwrap().parse().unwrap();
            let member = work.join("app");
            write_file(&work.join("shared").join("up.txt"), "up");
            write_file(&member.join("a").join("one.txt"), "one");
            write_file(&member.join("a").join("two.log"), "two");
            write_file(&member.join("a").join("sub").join("three.txt"), "three");
            write_file(&member.join("a").join("sub").join("deep").join("four.txt"), "four");
            write_file(&member.join("empty"), "placeholder");
            let _ = fs::remove_file(member.join("empty"));
            fs::create_dir_all(member.join("empty")).unwrap();
            write_file(&member.join("root.cfg"), "cfg");
            let res_json = match idx {
                0 => r#"["a/*.txt"]"#,
                1 => r#"["a/*.log"]"#,
                2 => r#"["a/**/*.txt"]"#,
                3 => r#"["a/sub/*.txt"]"#,
                4 => r#"["a/sub"]"#,
                5 => r#"["a"]"#,
                6 => r#"["empty"]"#,
                7 => r#"["*.cfg"]"#,
                8 => r#"["../shared/up.txt"]"#,
                9 => r#"["../shared"]"#,
                10 => r#"["../shared/*.txt"]"#,
                11 => r#"["./a/one.txt"]"#,
                12 => r#"{"a/*.txt": "out"}"#,
                13 => r#"{"a/*.txt": ""}"#,
                14 => r#"{"a/**/*.txt": "deep"}"#,
                15 => r#"{"a/one.txt": ""}"#,
                16 => r#"{"a/one.txt": "renamed.dat"}"#,
                17 => r#"{"a/sub": "s"}"#,
                18 => r#"{"a/sub": ""}"#,
                19 => r#"{"../shared/up.txt": ""}"#,
                20 => r#"{"../shared/up.txt": "sh/u.txt"}"#,
                21 => r#"{"./a/": "copied/"}"#,
                22 => r#"["a/*.nope"]"#,
                23 => r#"{"a/sub/*.nope": "x"}"#,
                _ => panic!("bad gen_res idx"),
            };
            let conf = format!(
                r#"{{"productName":"Demo App","version":"1.2.3","identifier":"com.example.gen{idx}","bundle":{{"resources":{res_json}}}}}"#
            );
            let out = setup_base_project(&member, &conf, &base_cargo("", ""));
            env::set_current_dir(&member).unwrap();
            unsafe {
                env::set_var("CARGO_CFG_TARGET_OS", "linux");
                env::set_var("TARGET", "x86_64-unknown-linux-gnu");
                env::set_var("DEP_TAURI_DEV", "true");
                env::set_var("OUT_DIR", &out);
            }
            out
        }
        other => panic!("unknown scenario: {other}"),
    };
    let _ = out_dir;

    let res = tauri_build::try_build(attrs);
    let (ok, error) = match res {
        Ok(()) => (true, None),
        Err(e) => (false, Some(format!("{e:#}"))),
    };
    let mut files = collect_relative_files(work, &files_to_collect);
    if scenario.starts_with("gen_res_") {
        let target_debug = work.join("app").join("target").join("debug");
        if target_debug.is_dir() {
            fn walk(root: &Path, dir: &Path, out: &mut BTreeMap<String, String>) {
                for ent in fs::read_dir(dir).unwrap() {
                    let p = ent.unwrap().path();
                    if p.is_dir() {
                        walk(root, &p, out);
                    } else if let Ok(rel) = p.strip_prefix(root) {
                        if let Ok(c) = fs::read_to_string(&p) {
                            out.insert(format!("target/debug/{}", rel.to_string_lossy()), c);
                        }
                    }
                }
            }
            walk(&target_debug, &target_debug, &mut files);
        }
    }
    if scenario == "resource_glob_star_literal_sep" {
        let nested = work.join("target/debug/assets/nested/b.txt");
        if nested.exists() {
            files.insert("target/debug/assets/nested/b.txt".to_string(), "nested".to_string());
        }
    }
    if scenario == "resource_abs_source_slice" {
        let abs_src = work.join("abs").join("x.txt");
        let dst = work.join("target/debug").join(format!("_root_{}", abs_src.to_string_lossy()));
        if let Ok(c) = fs::read_to_string(&dst) {
            files.insert(format!("target/debug/_root_{}", abs_src.to_string_lossy()), c);
        }
    }
    Record {
        scenario: scenario.to_string(),
        ok,
        error,
        directives: Vec::new(),
        files,
    }
}

fn main() {
    let args: Vec<String> = env::args().collect();
    if args.len() == 4 && args[1] == "--run-one" {
        let scenario = &args[2];
        let work = PathBuf::from(&args[3]);
        // Clear inherited env vars that could interfere with scenario isolation.
        for key in [
            "TAURI_CONFIG",
            "STATIC_VCRUNTIME",
            "TAURI_ANDROID_PROJECT_PATH",
            "TAURI_ENV_TARGET_TRIPLE",
            "CARGO_PKG_NAME",
            "REMOVE_UNUSED_COMMANDS",
        ] {
            unsafe { env::remove_var(key) };
        }
        for (k, _) in env::vars() {
            if k.starts_with("DEP_") {
                unsafe { env::remove_var(&k) };
            }
        }
        let rec = run_single_scenario(scenario, &work);
        eprintln!("__ORACLE_RECORD__{}", serde_json::to_string(&rec).unwrap());
        return;
    }

    let out_root = if args.len() >= 2 {
        PathBuf::from(&args[1])
    } else {
        env::current_dir().unwrap().join("oracle-out")
    };
    let scenarios_dir = out_root.join("scenarios");
    let _ = fs::remove_dir_all(&scenarios_dir);
    fs::create_dir_all(&scenarios_dir).unwrap();

    let scenarios = [
        "linux_minimal_dev",
        "darwin_release_min_sys",
        "ios_deployment_target",
        "android_gradle_generation",
        "static_vcruntime_env_warning",
        "tauri_config_merge_override",
        "manifest_mismatch_isolation",
        "manifest_mismatch_tauri_features",
        "windows_missing_default_icon",
        "windows_missing_explicit_icon",
        "acl_app_and_inlined_plugin_ok",
        "acl_typo_suggestion",
        "acl_missing_allow_prefix_suggestion",
        "copy_resources_and_sidecar",
        "sidecar_same_as_package_name",
        "config_path_with_spaces_and_parent",
        "out_dir_missing_build_ancestor",
        "global_api_script_env",
        "remove_unused_commands_project_dir",
        "remove_unused_commands_nonexistent_true",
        "manifest_error_before_acl_error",
        "resource_map_relative_watch",
        "resource_glob_star_literal_sep",
        "resource_glob_no_match",
        "resource_map_empty_dest",
        "resource_abs_source_slice",
        "cargo_workspace_root_inherited_isolation",
        "cargo_workspace_member_inherited_feature",
        "cargo_malformed_features_string",
        "cargo_workspace_false_rejected",
        "gen_res_0", "gen_res_1", "gen_res_2", "gen_res_3", "gen_res_4", "gen_res_5",
        "gen_res_6", "gen_res_7", "gen_res_8", "gen_res_9", "gen_res_10", "gen_res_11",
        "gen_res_12", "gen_res_13", "gen_res_14", "gen_res_15", "gen_res_16", "gen_res_17",
        "gen_res_18", "gen_res_19", "gen_res_20", "gen_res_21", "gen_res_22", "gen_res_23",
    ];

    let exe = env::current_exe().unwrap();
    let mut lines = Vec::new();
    for s in scenarios {
        let work = scenarios_dir.join(s);
        fs::create_dir_all(&work).unwrap();
        let output = Command::new(&exe)
            .args(["--run-one", s, work.to_str().unwrap()])
            .output()
            .expect("spawn child");
        let stdout = String::from_utf8_lossy(&output.stdout);
        let stderr = String::from_utf8_lossy(&output.stderr);
        let directives: Vec<String> = stdout
            .lines()
            .filter(|l| l.starts_with("cargo:"))
            .map(|l| l.to_string())
            .collect();
        let rec_line = stderr
            .lines()
            .find_map(|l| l.strip_prefix("__ORACLE_RECORD__"))
            .unwrap_or_else(|| panic!("scenario {s} failed to emit record; stderr={stderr}"));
        let mut rec: Record = serde_json::from_str(rec_line).unwrap();
        rec.directives = directives;
        // Normalize temp workdir path so committed JSONL is portable and free of local paths.
        let work_str = work.to_string_lossy().into_owned();
        let norm = |v: String| v.replace(&work_str, "<WORK>");
        rec.error = rec.error.map(norm);
        rec.directives = rec.directives.into_iter().map(norm).collect();
        rec.files = rec
            .files
            .into_iter()
            .map(|(k, v)| (norm(k), norm(v)))
            .collect();
        lines.push(serde_json::to_string(&rec).unwrap());
    }
    let out_file = out_root.join("recordings.jsonl");
    fs::write(&out_file, lines.join("\n") + "\n").unwrap();
    println!("wrote {} scenarios to {}", lines.len(), out_file.display());
}
