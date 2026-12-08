package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With WithoutSignatureVerification and no WithInstaller, Install used to fall back
// to the built-in bundle installer and replace the running app with an archive nobody
// verified. It must refuse instead.
func TestUnsignedDownloadIsNotInstalledByTheBuiltInInstaller(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()

	called := false
	prev := defaultInstallerFunc
	defaultInstallerFunc = func(*Plugin) InstallerFunc {
		return func(context.Context, string, UpdateInfo) error {
			called = true
			return nil
		}
	}
	defer func() { defaultInstallerFunc = prev }()

	p := New(WithCurrentVersion("1.0.0"), WithDownloadDir(t.TempDir()), WithoutSignatureVerification())
	defer p.CloseAll()
	rid := p.AddPending(UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL + "/pkg"})
	if _, err := p.Download(context.Background(), rid, nil, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	err := p.Install(context.Background(), rid)
	if called {
		t.Fatal("the built-in installer ran on an update that was not signature-verified")
	}
	if err == nil || !strings.Contains(err.Error(), "ERR_UNSUPPORTED") || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("Install = %v, want ERR_UNSUPPORTED about the missing signature verification", err)
	}

	// A custom installer is the documented way to use the unsafe option.
	custom := false
	p2 := New(WithCurrentVersion("1.0.0"), WithDownloadDir(t.TempDir()), WithoutSignatureVerification(),
		WithInstaller(func(context.Context, string, UpdateInfo) error { custom = true; return nil }))
	defer p2.CloseAll()
	rid2 := p2.AddPending(UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL + "/pkg"})
	if _, err := p2.Download(context.Background(), rid2, nil, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if err := p2.Install(context.Background(), rid2); err != nil || !custom {
		t.Fatalf("Install with a custom installer = %v (called %v), want it to run", err, custom)
	}
}
