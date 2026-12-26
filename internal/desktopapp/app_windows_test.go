package desktopapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
)

func TestDataDirectory(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("LocalAppData", cache)
	var app desktopadapter.Application
	for _, c := range []struct{ identifier, product, want string }{
		{"com.example.my-app", "My App", "com.example.my-app"},
		{"", "내 앱 2", "2"},
		{"", "", "gouri-app"},
	} {
		app.Config.Identifier, app.Package.Name = c.identifier, c.product
		if got, err := new(App).dataDirectory(app); err != nil || got != filepath.Join(cache, "Gouri", c.want, "WebView2") {
			t.Errorf("%+v: %q, %v", c, got, err)
		}
	}
	app.UseTauriOrigin = true
	if got, err := new(App).dataDirectory(app); err != nil || got != "" {
		t.Errorf("an application from Tauri: %q, %v", got, err)
	}
	smoke := new(App)
	smoke.set.settings.SmokeTest = true
	got, err := smoke.dataDirectory(app)
	if err != nil || got == "" || got != smoke.scratch {
		t.Errorf("a smoke test: %q, %v", got, err)
	}
	if err := os.Remove(got); err != nil {
		t.Error(err)
	}
}
