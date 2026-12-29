package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSerdeDefaultsAcrossModules(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{
		"lib.rs": `mod defaults;
        use defaults::sync as is_enabled;
        #[derive(Default, Deserialize)]
        #[serde(default,deny_unknown_fields,rename="WirePrefs")]
        struct Settings {
            #[serde(alias="old",alias="with,comma",default="is_enabled")]
            enabled: bool,
            #[serde(default = "defaults::count")] limit: u64,
            #[serde(default = "defaults::name")] title: String,
            #[serde(default = "self::ratio")] ratio: f64,
            tags: Vec<String>
        }
        fn ratio() -> f64 { 0.75 }
        const COUNT: u64 = 3;
        `,
		"defaults.rs": `const COUNT:u64=40_000;
        const TITLE: &str="첫 화면";
        pub fn sync() -> bool { return true; }
        pub fn count() -> u64 { COUNT }
        pub fn name() -> String { TITLE.to_owned() }`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := ScanRustProject(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Structs) != 1 || len(scan.Warnings) != 0 {
		t.Fatalf("%+v", scan)
	}
	s := scan.Structs[0]
	if !s.Default || !s.DenyUnknownFields || s.SerdeName != "WirePrefs" || len(s.Fields) != 5 || !slices.Equal(s.Fields[0].Aliases, []string{"old", "with,comma"}) {
		t.Fatalf("%+v", s)
	}
	for i, want := range []string{"true", "40000", `"첫 화면"`, "0.75", ""} {
		if f := s.Fields[i]; !f.Default || f.DefaultJSON != want {
			t.Errorf("%s: default %q, want %q", f.RustName, f.DefaultJSON, want)
		}
	}
}

func TestUnresolvedSerdeDefaultsWarn(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        #[derive(Deserialize)]
        struct Flags {
            #[serde(default="read_preferences")] stored: bool,
            #[serde(default="os_value")] platform: u32,
            #[serde(default="looping")] cycle: u32,
        }
        fn read_preferences() -> bool { read_file().unwrap_or(true) }
        #[cfg(unix)]
        fn os_value() -> u32 { 3 }
        #[cfg(windows)]
        fn os_value() -> u32 { 4 }
        const X:u32=Y;
        const Y:u32=X;
        fn looping() -> u32 { X }
    `, false)
	if len(scan.Structs) != 1 || len(scan.Structs[0].Fields) != 3 {
		t.Fatalf("%+v", scan)
	}
	for _, f := range scan.Structs[0].Fields {
		if f.DefaultJSON != "" || !strings.Contains(strings.Join(scan.Warnings, "\n"), "manual translation of serde default "+`"`+f.DefaultFunc+`"`) {
			t.Errorf("%+v: %v", f, scan.Warnings)
		}
	}
}
