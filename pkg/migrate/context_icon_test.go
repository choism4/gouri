package migrate

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextDefaultWindowIcon(t *testing.T) {
	const src = `use tauri::image::Image as Pic;
 fn main(){
    let mut c=tauri::generate_context!();
    BODY
    tauri::Builder::default().run(c).unwrap();
 }`
	const image = `Pic::new_owned(vec![2,3,4,5],1,1)`
	const clear = `c.set_default_window_icon(None);`
	const set = `c.set_default_window_icon(Some(ICON));`
	for _, tc := range []struct {
		name, body, want string
	}{
		{"clear", clear, "nil"},
		{"pixels", set, "gourirt.NewImage([]byte{2, 3, 4, 5}, 1, 1)"},
		{"borrowed", `c.set_default_window_icon(Some(Pic::new(&[10,11,12,13],1,1)));`, "gourirt.NewImage([]byte{10, 11, 12, 13}, 1, 1)"},
		{"local", `let i=ICON;c.set_default_window_icon(Some(i));`, "gourirt.NewImage([]byte{2, 3, 4, 5}, 1, 1)"},
		{"last", set + clear, "nil"},
		{"replaced", clear + set, "gourirt.NewImage([]byte{2, 3, 4, 5}, 1, 1)"},
		{"unknown", clear + `c.set_default_window_icon(load());`, ""},
		{"escape", `let i=ICON;consume(i);c.set_default_window_icon(Some(i));`, ""},
		{"path", `c.set_default_window_icon(Some(Pic::from_bytes(include_bytes!("../../outside.png")).unwrap()));`, ""},
		{"unknown action", set + `do_something(&mut c);`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := strings.Replace(src, "BODY", strings.ReplaceAll(tc.body, "ICON", image), 1)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, code)
			warn := strings.Contains(strings.Join(r.Warnings, " "), "config_mut")
			const call = "gourirt.WithDefaultWindowIcon("
			if tc.want == "" {
				if !warn || strings.Contains(main, call) {
					t.Fatalf("partial icon change: %v", r.Warnings)
				}
			} else if warn || !strings.Contains(main, call+tc.want+")") || strings.Count(main, call) != 1 {
				t.Fatalf("expected %s: %v", tc.want, r.Warnings)
			}
			if tc.name == "local" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}

func TestIncludedContextIcons(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.png", "src/local.png"} {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 2, 1))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	b := pluginBuilder{scope: &rustModule{path: "crate", imports: map[string]string{"asset": "tauri::include_image"}}, project: dir, file: "src/lib.rs"}
	for _, e := range []string{
		`tauri::include_image!("app.png")`, `asset!("app.png")`,
		`tauri::image::Image::from_bytes(include_bytes!("local.png")).unwrap()`,
		`tauri::image::Image::from_bytes(include_bytes!("../app.png")).expect("image")`,
	} {
		if value := b.contextImage(e); !strings.HasSuffix(value, ",2,1)") {
			t.Errorf("missing %s: %s", e, value)
		}
	}
	for _, e := range []string{`other::include_image!("app.png")`, `tauri::include_image!("local.png")`, `tauri::image::Image::from_bytes(include_bytes!("app.png")).unwrap()`} {
		if value := b.contextImage(e); value != "" {
			t.Errorf("used wrong base for %s", e)
		}
	}
}
