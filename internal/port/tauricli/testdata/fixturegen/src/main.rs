// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Fixture generator for slice C1 byte-for-byte parity tests.
// Uses the exact locked crates from tauri-cli 2.12.6 (cargo-mobile2 0.22.5,
// handlebars 6.3.0, heck 0.5.0) and mirrors src/mobile/init.rs,
// src/helpers/template.rs, and the template context construction in
// src/mobile/{android,ios}/project.rs.

use cargo_mobile2::{
    android::{
        config::{AssetPackInfo, Config as AndroidConfig, Metadata as AndroidMetadata, Raw as RawAndroidConfig},
        target::Target as AndroidTarget,
    },
    apple::config::{
        BuildScript, Config as AppleConfig, Metadata as AppleMetadata, PListPair, Platform as ApplePlatform,
        Raw as RawAppleConfig,
    },
    config::app::{identifier, lib_name, name, App, Raw as RawAppConfig},
    reserved_names::KOTLIN_ONLY_KEYWORDS,
    target::TargetTrait as _,
    util,
};
use handlebars::{
    Context, Handlebars, Helper, HelperResult, Output, RenderContext, RenderError, RenderErrorReason,
    to_json,
};
use heck::ToSnekCase;
use serde::Serialize;
use serde_json::value::{Map, Value as JsonValue};
use std::{
    fs,
    path::{Component, Path, PathBuf},
};

const LIB_OUTPUT_FILE_NAME: &str = "libapp.a";

struct JsonMap(Map<String, JsonValue>);

impl JsonMap {
    fn new() -> Self {
        Self(Map::new())
    }
    fn insert(&mut self, name: &str, value: impl Serialize) {
        self.0.insert(name.to_owned(), to_json(value));
    }
    fn inner(&self) -> &Map<String, JsonValue> {
        &self.0
    }
}

fn handlebars(app: &App) -> (Handlebars<'static>, JsonMap) {
    let mut h = Handlebars::new();
    h.register_escape_fn(handlebars::no_escape);

    h.register_helper("html-escape", Box::new(html_escape));
    h.register_helper("join", Box::new(join));
    h.register_helper("quote-and-join", Box::new(quote_and_join));
    h.register_helper("quote-and-join-colon-prefix", Box::new(quote_and_join_colon_prefix));
    h.register_helper("shell-escape", Box::new(shell_escape_helper));
    h.register_helper("snake-case", Box::new(snake_case));
    h.register_helper("escape-kotlin-keyword", Box::new(escape_kotlin_keyword));
    h.register_helper("prefix-path", Box::new(prefix_path));
    h.register_helper("unprefix-path", Box::new(unprefix_path));

    let mut map = JsonMap::new();
    map.insert("app", app);
    (h, map)
}

fn get_str<'a>(helper: &'a Helper) -> &'a str {
    helper.param(0).and_then(|v| v.value().as_str()).unwrap_or("")
}

fn get_str_array(helper: &Helper, formatter: impl Fn(&str) -> String) -> Option<Vec<String>> {
    helper.param(0).and_then(|v| {
        v.value()
            .as_array()
            .and_then(|arr| arr.iter().map(|val| val.as_str().map(&formatter)).collect())
    })
}

fn html_escape(h: &Helper, _: &Handlebars, _: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(&handlebars::html_escape(get_str(h))).map_err(Into::into)
}

fn shell_escape(s: &str) -> String {
    if !s.is_empty() && s.chars().all(|c| c.is_ascii_alphanumeric() || "-_./:@%+=,".contains(c)) {
        s.to_string()
    } else {
        format!("'{}'", s.replace('\'', r"'\''"))
    }
}

fn shell_escape_helper(h: &Helper, _: &Handlebars, _: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(&shell_escape(get_str(h))).map_err(Into::into)
}

fn join(h: &Helper, _: &Handlebars, _: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(
        &get_str_array(h, |s| s.to_string())
            .ok_or_else(|| RenderErrorReason::ParamTypeMismatchForName("join", "0".to_owned(), "array".to_owned()))?
            .join(", "),
    )
    .map_err(Into::into)
}

fn quote_and_join(h: &Helper, _: &Handlebars, _: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(
        &get_str_array(h, |s| format!("{s:?}"))
            .ok_or_else(|| RenderErrorReason::ParamTypeMismatchForName("quote-and-join", "0".to_owned(), "array".to_owned()))?
            .join(", "),
    )
    .map_err(Into::into)
}

fn quote_and_join_colon_prefix(h: &Helper, _: &Handlebars, _: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(
        &get_str_array(h, |s| format!("{:?}", format!(":{s}")))
            .ok_or_else(|| RenderErrorReason::ParamTypeMismatchForName("quote-and-join-colon-prefix", "0".to_owned(), "array".to_owned()))?
            .join(", "),
    )
    .map_err(Into::into)
}

fn snake_case(h: &Helper, _: &Handlebars, _: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(&get_str(h).to_snek_case()).map_err(Into::into)
}

fn escape_kotlin_keyword(h: &Helper, _: &Handlebars, _: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    let escaped = get_str(h)
        .split('.')
        .map(|s| {
            if KOTLIN_ONLY_KEYWORDS.contains(&s) {
                format!("`{s}`")
            } else {
                s.to_string()
            }
        })
        .collect::<Vec<_>>()
        .join(".");
    out.write(&escaped).map_err(Into::into)
}

fn app_root(ctx: &Context) -> Result<&str, RenderError> {
    let app_root = ctx
        .data()
        .get("app")
        .ok_or_else(|| RenderErrorReason::Other("`app` missing from template data.".to_owned()))?
        .get("root-dir")
        .ok_or_else(|| RenderErrorReason::Other("`app.root-dir` missing from template data.".to_owned()))?;
    app_root
        .as_str()
        .ok_or_else(|| RenderErrorReason::Other("`app.root-dir` contained invalid UTF-8.".to_owned()).into())
}

fn prefix_path(h: &Helper, _: &Handlebars, ctx: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(
        util::prefix_path(app_root(ctx)?, get_str(h))
            .to_str()
            .ok_or_else(|| RenderErrorReason::Other("invalid UTF-8".to_owned()))?,
    )
    .map_err(Into::into)
}

fn unprefix_path(h: &Helper, _: &Handlebars, ctx: &Context, _: &mut RenderContext, out: &mut dyn Output) -> HelperResult {
    out.write(
        util::unprefix_path(app_root(ctx)?, get_str(h))
            .map_err(|_| RenderErrorReason::Other("Attempted to unprefix a path that wasn't in the app root dir.".to_owned()))?
            .to_str()
            .ok_or_else(|| RenderErrorReason::Other("invalid UTF-8".to_owned()))?,
    )
    .map_err(Into::into)
}

fn collect_files(dir: &Path, base: &Path, out: &mut Vec<PathBuf>) {
    let mut entries: Vec<_> = fs::read_dir(dir).unwrap().map(|e| e.unwrap()).collect();
    entries.sort_by_key(|e| e.file_name());
    let mut files = Vec::new();
    let mut dirs = Vec::new();
    for e in entries {
        let p = e.path();
        if p.is_dir() {
            dirs.push(p);
        } else {
            files.push(p);
        }
    }
    for f in files {
        out.push(f.strip_prefix(base).unwrap().to_path_buf());
    }
    for d in dirs {
        collect_files(&d, base, out);
    }
}

fn render_dir(
    hbs: &Handlebars,
    data: &Map<String, JsonValue>,
    src_dir: &Path,
    out_dir: &Path,
    mapper: impl Fn(&Path) -> PathBuf,
) {
    let mut rel_files = Vec::new();
    collect_files(src_dir, src_dir, &mut rel_files);
    for rel in rel_files {
        let src = src_dir.join(&rel);
        let bytes = fs::read(&src).unwrap();
        let Ok(utf8) = String::from_utf8(bytes) else {
            // Binary assets (PNG, jar) are copied verbatim and verified separately.
            continue;
        };
        let mapped = mapper(&rel);
        let dest = out_dir.join(&mapped);
        fs::create_dir_all(dest.parent().unwrap()).unwrap();
        let rendered = hbs.render_template(&utf8, data).unwrap_or_else(|e| {
            panic!("failed to render {}: {e}", rel.display());
        });
        fs::write(&dest, rendered.as_bytes()).unwrap();
    }
}

fn android_mapper(rel: &Path, package_path: &str) -> PathBuf {
    let mut iter = rel.iter();
    let root = iter.next().unwrap().to_str().unwrap();
    let path_without_root: PathBuf = iter.collect();
    match (
        root,
        rel.extension().and_then(|o| o.to_str()),
        path_without_root.strip_prefix("src/main"),
    ) {
        ("app" | "buildSrc", Some("kt"), Ok(rest)) => {
            let parent = rest.parent().unwrap();
            let file_name = rest.file_name().unwrap();
            Path::new(root)
                .join("src/main")
                .join(package_path)
                .join(parent)
                .join(file_name)
        }
        _ => rel.to_path_buf(),
    }
}

fn ios_mapper(rel: &Path, app_name: &str) -> PathBuf {
    let mut out = PathBuf::new();
    for c in rel.components() {
        if let Component::Normal(s) = c {
            let s = s.to_string_lossy();
            if s.contains("{{app.name}}") {
                out.push(s.replace("{{app.name}}", app_name));
            } else {
                out.push(s.as_ref());
            }
        } else {
            out.push(c);
        }
    }
    out
}

fn insert_binary_args(map: &mut JsonMap, binary: &str, build_args: Vec<&str>) {
    map.insert("tauri-binary", binary);
    map.insert("tauri-binary-args", &build_args);
    map.insert(
        "tauri-binary-args-str",
        build_args.iter().map(|a| shell_escape(a)).collect::<Vec<_>>().join(" "),
    );
}

fn render_android_case(
    tmpl_root: &Path,
    out_root: &Path,
    case_name: &str,
    root_dir: &str,
    app_name: &str,
    stylized: &str,
    identifier_in: &str,
    min_sdk: u32,
    debug_suffix: Option<&str>,
    binary: &str,
    build_args: Vec<&str>,
    metadata: &AndroidMetadata,
) {
    let identifier = identifier_in.replace('-', "_");
    let raw_app = RawAppConfig {
        name: app_name.to_owned(),
        lib_name: Some(app_name.to_snek_case()),
        stylized_name: Some(stylized.to_owned()),
        identifier,
        asset_dir: None,
        template_pack: None,
    };
    let app = App::from_raw(PathBuf::from(root_dir), raw_app).unwrap();
    let config = AndroidConfig::from_raw(
        app.clone(),
        Some(RawAndroidConfig {
            min_sdk_version: Some(min_sdk),
            ..Default::default()
        }),
    )
    .unwrap();
    let (hbs, mut map) = handlebars(&app);
    insert_binary_args(&mut map, binary, build_args);
    map.insert("android", &config);
    if let Some(suffix) = debug_suffix {
        map.insert("android-debug-application-id-suffix", suffix);
    }

    let asset_packs = metadata.asset_packs().unwrap_or_default();
    map.insert(
        "root-dir-rel",
        Path::new(&util::relativize_path(
            config.app().root_dir(),
            config.project_dir().join(config.app().name_snake()),
        )),
    );
    map.insert("root-dir", config.app().root_dir());
    map.insert("abi-list", AndroidTarget::all().values().map(|t| t.abi).collect::<Vec<_>>());
    map.insert("target-list", AndroidTarget::all().keys().collect::<Vec<_>>());
    map.insert("arch-list", AndroidTarget::all().values().map(|t| t.arch).collect::<Vec<_>>());
    map.insert("android-app-plugins", metadata.app_plugins());
    map.insert("android-project-dependencies", metadata.project_dependencies());
    map.insert("android-app-dependencies", metadata.app_dependencies());
    map.insert("android-app-dependencies-platform", metadata.app_dependencies_platform());
    map.insert(
        "has-code",
        metadata.project_dependencies().is_some()
            || metadata.app_dependencies().is_some()
            || metadata.app_dependencies_platform().is_some(),
    );
    map.insert("has-asset-packs", !asset_packs.is_empty());
    map.insert("asset-packs", asset_packs.iter().map(|p| p.name.as_str()).collect::<Vec<_>>());
    map.insert("windows", false);

    let package_path = format!("java/{}", config.app().identifier().replace('.', "/"));
    map.insert("package-path", &package_path);

    let out_dir = out_root.join(case_name);
    if out_dir.exists() {
        fs::remove_dir_all(&out_dir).unwrap();
    }
    render_dir(&hbs, map.inner(), &tmpl_root.join("android"), &out_dir, |rel| {
        android_mapper(rel, &package_path)
    });
}

fn render_ios_case(
    tmpl_root: &Path,
    out_root: &Path,
    case_name: &str,
    root_dir: &str,
    app_name: &str,
    stylized: &str,
    identifier_in: &str,
    raw_apple: RawAppleConfig,
    binary: &str,
    build_args: Vec<&str>,
    metadata: &AppleMetadata,
) {
    let identifier = identifier_in.replace('_', "-");
    let raw_app = RawAppConfig {
        name: app_name.to_owned(),
        lib_name: Some(app_name.to_snek_case()),
        stylized_name: Some(stylized.to_owned()),
        identifier,
        asset_dir: None,
        template_pack: None,
    };
    let app = App::from_raw(PathBuf::from(root_dir), raw_app).unwrap();
    let config = AppleConfig::from_raw(app.clone(), Some(raw_apple)).unwrap();
    let (hbs, mut map) = handlebars(&app);
    insert_binary_args(&mut map, binary, build_args);
    map.insert("apple", &config);

    let rel_prefix = util::relativize_path(config.app().root_dir(), &config.project_dir());
    let source_dirs = vec![rel_prefix.join("src")];
    let asset_catalogs = metadata.ios().asset_catalogs().unwrap_or_default();
    let ios_pods = metadata.ios().pods().unwrap_or_default();
    let macos_pods = metadata.macos().pods().unwrap_or_default();
    let default_archs = ["arm64"];

    map.insert("lib-output-file-name", LIB_OUTPUT_FILE_NAME);
    map.insert("file-groups", &source_dirs);
    map.insert("ios-frameworks", metadata.ios().frameworks());
    map.insert("ios-valid-archs", default_archs);
    map.insert("ios-vendor-frameworks", metadata.ios().vendor_frameworks());
    map.insert("ios-vendor-sdks", metadata.ios().vendor_sdks());
    map.insert("macos-frameworks", metadata.macos().frameworks());
    map.insert("macos-vendor-frameworks", metadata.macos().vendor_frameworks());
    map.insert("macos-vendor-sdks", metadata.macos().vendor_frameworks());
    map.insert("asset-catalogs", asset_catalogs);
    map.insert("ios-pods", ios_pods);
    map.insert("macos-pods", macos_pods);
    map.insert("ios-additional-targets", metadata.ios().additional_targets());
    map.insert("macos-additional-targets", metadata.macos().additional_targets());
    map.insert("ios-pre-build-scripts", metadata.ios().pre_build_scripts());
    map.insert("ios-post-compile-scripts", metadata.ios().post_compile_scripts());
    map.insert("ios-post-build-scripts", metadata.ios().post_build_scripts());
    map.insert("macos-pre-build-scripts", metadata.macos().pre_build_scripts());
    map.insert("macos-post-compile-scripts", metadata.macos().post_compile_scripts());
    map.insert("macos-post-build-scripts", metadata.macos().post_build_scripts());
    map.insert("ios-command-line-arguments", metadata.ios().command_line_arguments());
    map.insert("macos-command-line-arguments", metadata.macos().command_line_arguments());

    let out_dir = out_root.join(case_name);
    if out_dir.exists() {
        fs::remove_dir_all(&out_dir).unwrap();
    }
    render_dir(&hbs, map.inner(), &tmpl_root.join("ios"), &out_dir, |rel| {
        ios_mapper(rel, config.app().name())
    });
}

#[derive(Serialize)]
struct ValidationCase {
    input: String,
    ok: bool,
    error: String,
}

#[derive(Serialize)]
struct ValidationReport {
    identifiers: Vec<ValidationCase>,
    app_names: Vec<ValidationCase>,
    lib_names: Vec<ValidationCase>,
    quote_and_join: Vec<(String, String)>,
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    if args.len() != 3 {
        eprintln!("usage: fixturegen <templates_mobile_dir> <out_fixtures_dir>");
        std::process::exit(2);
    }
    let tmpl_root = Path::new(&args[1]);
    let out_root = Path::new(&args[2]);
    fs::create_dir_all(out_root).unwrap();

    // Case 1: android-basic
    render_android_case(
        tmpl_root,
        out_root,
        "android-basic",
        "/work/my-app/src-tauri",
        "my-app",
        "My App",
        "com.example.my-app",
        24,
        None,
        "cargo",
        vec!["tauri", "android", "android-studio-script"],
        &AndroidMetadata::default(),
    );

    // Case 2: android-nonascii-and-plugins
    render_android_case(
        tmpl_root,
        out_root,
        "android-nonascii-and-plugins",
        "/work/sample app/src-tauri",
        "DemoApp",
        "こんにちは & <My> \"App's\" = `x`",
        "com.in.object.val.demo-app",
        26,
        Some(".debug"),
        "pnpm",
        vec!["tauri", "android", "android-studio-script"],
        &AndroidMetadata {
            app_plugins: Some(vec!["com.example.plugin".into()]),
            project_dependencies: Some(vec!["com.example:gradle-plugin:1.0.0".into()]),
            app_dependencies: Some(vec!["com.example:lib:2.0.0".into()]),
            app_dependencies_platform: Some(vec!["com.example:bom:3.0.0".into()]),
            asset_packs: Some(vec![AssetPackInfo {
                name: "pack_one".into(),
                delivery_type: "install-time".into(),
            }]),
            ..Default::default()
        },
    );

    // Case 3: ios-basic
    render_ios_case(
        tmpl_root,
        out_root,
        "ios-basic",
        "/work/my-app/src-tauri",
        "my-app",
        "My App",
        "com.example.my_app",
        RawAppleConfig {
            development_team: Some("ABCDE12345".into()),
            ..Default::default()
        },
        "cargo",
        vec!["tauri", "ios", "xcode-script"],
        &AppleMetadata::default(),
    );

    // Case 4: ios-full (exercises non-ASCII, plist pairs, pods, scripts & upstream template quirks)
    let build_script: BuildScript = serde_json::from_value(serde_json::json!({
        "script": "echo hi",
        "name": "Custom Step",
        "input-files": ["in.txt"],
        "output-files": ["out.txt"],
        "input-file-lists": ["in.xcfilelist"],
        "output-file-lists": ["out.xcfilelist"],
        "shell": "/bin/sh",
        "show-env-vars": true,
        "run-only-when-installing": false,
        "based-on-dependency-analysis": false,
        "discovered-dependency-file": "deps.d"
    }))
    .unwrap();
    let ios_meta = AppleMetadata {
        supported: true,
        ios: ApplePlatform {
            libraries: Some(vec!["libextra.a".into()]),
            frameworks: Some(vec!["AudioToolbox".into()]),
            vendor_frameworks: Some(vec!["Vendor.xcframework".into()]),
            vendor_sdks: Some(vec!["vendor/Custom.framework".into()]),
            asset_catalogs: Some(vec![PathBuf::from("extra/Assets.xcassets")]),
            pods: Some(vec![
                serde_json::from_value(serde_json::json!({"name": "PodA"})).unwrap(),
                serde_json::from_value(serde_json::json!({"name": "PodB", "version": "~> 1.0"})).unwrap(),
            ]),
            additional_targets: Some(vec![PathBuf::from("widgets/Widget")]),
            pre_build_scripts: Some(vec![serde_json::from_value(serde_json::to_value(&build_script).unwrap()).unwrap()]),
            post_compile_scripts: Some(vec![serde_json::from_value(serde_json::to_value(&build_script).unwrap()).unwrap()]),
            post_build_scripts: Some(vec![build_script]),
            command_line_arguments: Some(vec!["-FIRDebugEnabled".into()]),
            ..Default::default()
        },
        macos: ApplePlatform {
            pods: Some(vec![
                serde_json::from_value(serde_json::json!({"name": "MacPod", "version": "2.0"})).unwrap(),
            ]),
            ..Default::default()
        },
    };
    let plist_pairs: Vec<PListPair> = serde_json::from_value(serde_json::json!([
        {"key": "NSCameraUsageDescription", "value": "Camera access"},
        {"key": "ITSAppUsesNonExemptEncryption", "value": false},
        {"key": "LSApplicationQueriesSchemes", "value": ["https", "mailto"]},
        {"key": "NestedDict", "value": {"dictionary": [{"key": "k", "value": "v"}]}}
    ]))
    .unwrap();
    render_ios_case(
        tmpl_root,
        out_root,
        "ios-full",
        "/work/my app/src-tauri",
        "demo-app",
        "アプリ & <App>",
        "com.example.demo_app",
        RawAppleConfig {
            development_team: Some("XYZ9876543".into()),
            ios_version: Some("15.0".into()),
            macos_version: Some("13".into()),
            bundle_version: Some("2.3.4.5".into()),
            use_legacy_build_system: Some(false),
            plist_pairs: Some(plist_pairs),
            ..Default::default()
        },
        "/opt/My Tools/it's tauri/tauri",
        vec!["tauri", "ios", "xcode-script"],
        &ios_meta,
    );

    // Validation & helper report
    let id_inputs = vec![
        "com.example",
        "com.tauri-apps.dev",
        "com-tauri.apps_demo.core",
        "com.mykotlin",
        "com.kotlin",
        "com.java",
        "",
        ".bad.dot.syntax",
        "bad.dot.",
        "com..empty.label",
        "test.digits.87",
        "some.identifier.catch.com",
        "ラスト.テスト",
        "com.example.a!b@",
    ];
    let name_inputs = vec!["my-app", "my_app", "valid123", "", "fn", "con", "deps"];
    let lib_inputs = vec!["my_lib", "valid123", "", "fn", "con", "build", "my-lib"];
    let q_inputs = vec![
        "plain",
        "has \"quote\" and \\slash",
        "tabs\t\r\nnewline",
        "ctrl\x00\x07\x1b\x7f",
        "日本語",
        "it's ok",
    ];
    let report = ValidationReport {
        identifiers: id_inputs
            .into_iter()
            .map(|s| match identifier::check_identifier_syntax(s) {
                Ok(()) => ValidationCase { input: s.into(), ok: true, error: String::new() },
                Err(e) => ValidationCase { input: s.into(), ok: false, error: e.to_string() },
            })
            .collect(),
        app_names: name_inputs
            .into_iter()
            .map(|s| match name::validate(s) {
                Ok(_) => ValidationCase { input: s.into(), ok: true, error: String::new() },
                Err(e) => ValidationCase { input: s.into(), ok: false, error: e.to_string() },
            })
            .collect(),
        lib_names: lib_inputs
            .into_iter()
            .map(|s| match lib_name::validate(s) {
                Ok(_) => ValidationCase { input: s.into(), ok: true, error: String::new() },
                Err(e) => ValidationCase { input: s.into(), ok: false, error: e.to_string() },
            })
            .collect(),
        quote_and_join: q_inputs
            .into_iter()
            .map(|s| (s.into(), format!("{s:?}")))
            .collect(),
    };
    fs::write(
        out_root.join("validation.json"),
        serde_json::to_string_pretty(&report).unwrap() + "\n",
    )
    .unwrap();
}
