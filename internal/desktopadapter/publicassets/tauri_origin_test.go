package publicassets

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/desktopadapter"
)

func TestUseTauriOriginSkipsGouriHandlerAndKeepsStaticAssets(t *testing.T) {
	assets := fstest.MapFS{
		"index.html": {Data: []byte("<html>tauri</html>")},
	}
	o := Options{
		Handler: func(_ context.Context, _, _ string, _ map[string]string, _ []byte) (int, map[string]string, []byte) {
			return 200, nil, []byte("legacy")
		},
	}
	s, _, err := o.schemes(desktopadapter.Application{
		Assets:         assets,
		UseTauriOrigin: true,
		GOOS:           "darwin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, hasGouri := s.Handlers["gouri"]; hasGouri {
		t.Fatal("expected no gouri scheme handler when UseTauriOrigin=true")
	}
	if _, hasTauri := s.Handlers["tauri"]; hasTauri {
		t.Fatal("expected no custom tauri scheme handler overriding staticAssets")
	}
	if s.Static == nil {
		t.Fatal("expected static assets provider to remain populated for tauri://")
	}
	data, _, err := s.Static.ServeAsset("index.html")
	if err != nil || string(data) != "<html>tauri</html>" {
		t.Fatalf("unexpected static asset result: data=%q err=%v", data, err)
	}
}
