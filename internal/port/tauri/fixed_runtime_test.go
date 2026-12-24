package tauri

import "testing"

func TestFixedRuntimeFolder(t *testing.T) {
	const exe = `\\?\C:\Program Files\Demo\demo.exe`
	for path, want := range map[string]string{
		"runtime":        `\\?\C:\Program Files\Demo\runtime`,
		"./a/../runtime": `\\?\C:\Program Files\Demo\runtime`, // a verbatim path has no . and .. and no slash
		`D:\runtime`:     `D:\runtime`,
	} {
		if got, ok := besideExe(exe, path); got != want || !ok {
			t.Errorf("%s: %q %t, want %q", path, got, ok, want)
		}
	}
	if got, ok := besideExe(`C:\`, "runtime"); ok {
		t.Errorf("a path without a parent gives %q", got)
	}
}
