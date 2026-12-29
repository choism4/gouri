package migrate

import (
	"strings"
	"testing"
)

func migratedLog(t *testing.T, source string) (Report, string) {
	t.Helper()
	return pluginApp(t, `{"identifier":"org.example.editor"}`, `[package]
name="editor"
version="1.0.0"
[dependencies]
tauri-plugin-log="2"
log="0.4"
`, source)
}

func TestMigrateLogTargets(t *testing.T) {
	report, main := migratedLog(t, `
    use tauri_plugin_log::{Target, TargetKind};
    fn run() {
        b.plugin(tauri_plugin_log::Builder::new()
            .targets([
                Target::new(TargetKind::LogDir {file_name:None}),
                Target::new(TargetKind::Stdout),
            ])
            .build());
    }`)
	if !strings.Contains(main, `tauriplugin.Log(tauriplugin.LogTargets(tauriplugin.LogDir(""), tauriplugin.LogStdout()))`) || strings.Contains(strings.Join(report.Warnings, " "), "tauri_plugin_log with a Builder") {
		t.Fatalf("missing explicit targets, got warnings %q", report.Warnings)
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateLogPolicy(t *testing.T) {
	report, main := migratedLog(t, `
    use tauri_plugin_log::{Builder as Log,Target as T,TargetKind as K,RotationStrategy,TimezoneStrategy,FileOpenStrategy};
    use log::LevelFilter as L;
    const FILE: &str="session";
    fn run(){
        b.plugin(Log::default()
            .clear_targets()
            .target(T::new(K::LogDir {file_name:Some(FILE.into()),}))
            .target(T::new(K::Folder { file_name:Some("old".to_string()), path: "history".into() }))
            .target(T::new(K::Stderr))
            .target(T::new(K::Webview))
            .level(L::Warn)
            .level_for("webview", L::Trace)
            .level_for("other", log::LevelFilter::Off)
            .timezone_strategy(TimezoneStrategy::UseUtc)
            .rotation_strategy(RotationStrategy::KeepSome(12))
            .file_open_strategy(FileOpenStrategy::Rotate)
            .max_file_size(1_000_000u128)
            .build());
    }`)
	last := -1
	for _, want := range []string{
		"tauriplugin.LogTargets()", `tauriplugin.AddLogTarget(tauriplugin.LogDir("session"))`,
		`tauriplugin.AddLogTarget(tauriplugin.LogFolder("history", "old"))`,
		"tauriplugin.AddLogTarget(tauriplugin.LogStderr())", "tauriplugin.AddLogTarget(tauriplugin.LogWebview())",
		"tauriplugin.LogLevel(slog.LevelWarn)", `tauriplugin.LogLevelFor("webview", tauriplugin.LogLevelTrace)`,
		`tauriplugin.LogLevelFor("other", tauriplugin.LogLevelOff)`,
		"tauriplugin.LogUTC()", "tauriplugin.KeepLogs(12)", "tauriplugin.NewLogOnStart()", "tauriplugin.LogMaxFileSize(1000000)",
	} {
		i := strings.Index(main, want)
		if i <= last {
			t.Fatalf("missing or out of order %s, warnings %q", want, report.Warnings)
		}
		last = i
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateLogClearFormat(t *testing.T) {
	r, main := migratedLog(t, `use tauri_plugin_log::{Target,TargetKind,TimezoneStrategy};
	fn run(){ b.plugin(tauri_plugin_log::Builder::new().clear_targets()
	.target(Target::new(TargetKind::Webview)).clear_format().level(log::LevelFilter::Error)
	.timezone_strategy(TimezoneStrategy::UseLocal).level(log::LevelFilter::Info)
	.clear_format().build()); }`)
	for _, want := range []string{"LogTargets()", "AddLogTarget(tauriplugin.LogWebview())", "LogClearFormat()", "LogLevel(slog.LevelError)", "LogLocalTime()", "LogLevel(slog.LevelInfo)", "LogClearFormat()"} {
		_, after, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
		main = after
	}
	vetGenerated(t, r.OutputDir)
}

func TestMigrateLogUnresolved(t *testing.T) {
	for _, arg := range []string{
		`.target(Target::new(TargetKind::LogDir { file_name: Some(compute()) }))`,
		`.target(Target::new(TargetKind::Stdout).filter(important))`,
		`.targets([Target::new(TargetKind::Stdout), dynamic])`,
		`.target(Target::new(TargetKind::Folder {path: compute(), file_name:None}))`,
		`.target(Target::new(TargetKind::LogDir { file_name: Some("first".to_string() + suffix + "last") }))`,
		`.level(if cfg!(debug_assertions) {log::LevelFilter::Trace} else {log::LevelFilter::Warn})`,
		`.filter(|m| m.level() == log::Level::Info && custom(m))`,
		`.target(Target::new(TargetKind::Webview).filter(|m| m.module_path().is_some()))`,
		`.targets([Target::new(TargetKind::Stdout), Target::new(TargetKind::Stderr).filter(test)])`,
		`.format(my_format)`, `.max_file_size(settings.max)`,
	} {
		report, main := migratedLog(t, `use tauri_plugin_log::{Target,TargetKind};
        fn run(){ b.plugin(tauri_plugin_log::Builder::new().clear_targets()`+arg+`.build()); }`)
		if !strings.Contains(strings.Join(report.Warnings, " "), "tauri_plugin_log with a Builder") || !strings.Contains(main, "tauriplugin.Log()") {
			t.Errorf("did not flag %s", arg)
		}
	}
}

func TestMigrateLogFormats(t *testing.T) {
	report, main := migratedLog(t, `
 use tauri_plugin_log::{Target, TargetKind};
 fn run(){
  b.plugin(tauri_plugin_log::Builder::new()
   .targets([Target::new(TargetKind::Webview)
    .filter(|r| r.level() <= log::Level::Info)
    .format(|out,line,rec|out.finish(format_args!("{} {line}",rec.target())))])
   .format(|out,m,_|out.finish(format_args!("old {m}")))
   .clear_format()
   .format(move |out,msg,r| {
    out.finish(format_args!(r#"{{{msg}}} 50% {1}/{0}/{} {severity}"#,r.target(),msg,severity=r.level(),));
   })
   .build());
 }`)
	for _, part := range []string{
		`tauriplugin.LogWebview().Filter(`, `.Format(func(r tauriplugin.LogRecord) string`,
		`r.Target + " " + r.Message`,
		`"{" + r.Message + "} 50% " + r.Message + "/" + r.Target + "/" + r.Target + " " + r.LevelName()`,
	} {
		if !strings.Contains(main, part) {
			t.Fatalf("missing %q in generated formatter, warnings %q", part, report.Warnings)
		}
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateLogSource(t *testing.T) {
	report, main := migratedLog(t, `
 use tauri_plugin_log::{Target, TargetKind};
 fn run() {
  b.plugin(tauri_plugin_log::Builder::new()
   .targets([Target::new(TargetKind::Webview).format(|out,msg,r|out.finish(format_args!("{} {msg}",r.module_path().unwrap_or_default())))])
   .format(|out,msg,r|out.finish(format_args!("{}:{} {msg}", r.file().unwrap_or("unknown"),r.line().unwrap_or(12_345u32))))
   .build());
 }`)
	for _, part := range []string{`.FormatWithSource(func(`, `tauriplugin.LogFormatWithSource(`, `source.ModulePathOr("")`, `source.FileOr("unknown")`, `fmt.Sprint(source.LineOr(12345))`} {
		if !strings.Contains(main, part) {
			t.Fatalf("missing %q, warnings %q", part, report.Warnings)
		}
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateLogKeyValues(t *testing.T) {
	report, main := migratedLog(t, `
 use log::kv::Key;
 use tauri_plugin_log::{Target,TargetKind};
 fn run(){
  b.plugin(tauri_plugin_log::Builder::new()
   .targets([Target::new(TargetKind::Webview)
    .format(|out,m,r|out.finish(format_args!("{} {m}", r.key_values().get(Key::from("tag")).map(|v| v.to_string()).unwrap_or_default())))])
   .format(|out,msg,record|out.finish(format_args!("[{}, {}] {msg}",record.key_values().count(),
    record.key_values().get(Key::from_str("kind, .x")).and_then(|item|item.to_borrowed_str()).unwrap_or("none"))))
   .build());
 }`)
	for _, part := range []string{`source.KeyValueOr("tag", "")`, `source.KeyValueOr("kind, .x", "none")`, `fmt.Sprint(source.KeyCount())`} {
		if !strings.Contains(main, part) {
			t.Fatalf("missing %q, warnings %q", part, report.Warnings)
		}
	}
	vetGenerated(t, report.OutputDir)
}

func TestLogFormatRejectsPartialCallbacks(t *testing.T) {
	b := pluginBuilder{scope: newRustModule("crate")}
	for _, s := range []string{
		`|o,m,r|o.finish(format_args!("{}",other.target()))`,
		`|o,m,r|o.finish(format_args!("{}",r.key_values().count()+1))`,
		`|o,m,r|o.finish(format_args!("{}",r.key_values().get(log::kv::Key::from("x")).map(|v|other.to_string()).unwrap_or_default()))`,
		`|o,m,r|o.finish(format_args!("{}",r.key_values().get(log::kv::Key::from("x")).map(|v|v.to_string()).unwrap_or_default().to_uppercase()))`,
		`|o,m,r|o.finish(format_args!("{}",r.line().unwrap_or(4294967296)))`,
		`|o,m,r|o.finish(format_args!("{}",r.file().unwrap_or(config.name)))`,
		`|o,m,r|o.finish(format_args!("{}",r.file().unwrap()))`,
		`|o,m,r|o.finish(format_args!("{m:?}"))`,
		`|o,m,r|o.finish(format_args!("{1}",m))`,
		`|o,m,r|o.finish(format_args!("}"))`,
		`|o,m,r|o.finish(format_args!("{{}} {"))`,
		`|o,m,r|o.finish(format_args!("{missing}"))`,
		`|o,m,r|{audit();o.finish(format_args!("{m}"));}`,
		`|o,m,r|other.finish(format_args!("{}",m))`,
		`|o,m,r|o.finish(format_args!("{}",m.to_uppercase()))`,
	} {
		if got := b.logFormat(s); got != "" {
			t.Errorf("translated %q as %q", s, got)
		}
	}
}

func TestMigrateLogWebviewTarget(t *testing.T) {
	report, main := migratedLog(t, `
 use tauri_plugin_log::{Target,TargetKind,WEBVIEW_TARGET as FRONT};
 fn run(){
  b.plugin(tauri_plugin_log::Builder::new()
   .level_for(FRONT, log::LevelFilter::Info)
   .targets([Target::new(TargetKind::Webview)
    .filter(|m|m.target().starts_with(tauri_plugin_log::WEBVIEW_TARGET))])
   .filter(|m|m.target()!=FRONT).build());
 }`)
	for _, want := range []string{`tauriplugin.LogLevelFor("webview", slog.LevelInfo)`, `strings.HasPrefix(target, "webview")`, `target != "webview"`} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q in generated app, warnings %q", want, report.Warnings)
		}
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateLogFilters(t *testing.T) {
	report, main := migratedLog(t, `
	use tauri_plugin_log::{Target, TargetKind};
	use log::Level as Severity;
	fn run(){
		b.plugin(tauri_plugin_log::Builder::new()
			.targets([
				Target::new(TargetKind::Webview)
					.filter(|m| m.level() <= Severity::Warn)
					.filter(|m| !m.target().contains("private")),
				Target::new(TargetKind::Stderr)
					.filter(|m| m.level() > Severity::Warn || m.target() == "system"),
			])
			.filter(move |md| { md.target().starts_with("webview") && md.level() >= Severity::Error })
			.build());
	}`)
	for _, part := range []string{
		"tauriplugin.LogWebview().Filter(", "tauriplugin.LogStderr().Filter(",
		"tauriplugin.LogFilter(", "level >= slog.LevelWarn", "level < slog.LevelWarn",
		"level <= slog.LevelError", `target == "system"`,
		`strings.HasPrefix(target, "webview")`, `strings.Contains(target, "private")`,
	} {
		if !strings.Contains(main, part) {
			t.Fatalf("missing %s in generated log options, warnings %q", part, report.Warnings)
		}
	}
	vetGenerated(t, report.OutputDir)
}

func TestLogLiteralLimits(t *testing.T) {
	cases := []struct{ arg, suffix, want string }{
		{"9_876u128", "u128", "9876"},
		{"18446744073709551616", "u128", "18446744073709551615"},
		{"340282366920938463463374607431768211456", "u128", ""},
		{"12usize", "usize", "12"},
		{"_128", "u128", ""},
		{"2147483648", "usize", ""},
		{"get_bytes()", "u128", ""},
	}
	for _, tc := range cases {
		if got := logNumber(tc.arg, tc.suffix); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.arg, got, tc.want)
		}
	}
}
