package updater

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// signedRelease serves a manifest announcing version for an artifact whose signature
// carries trustedComment, and reports whether the installer ran.
func runSignedRelease(t *testing.T, announced, trustedComment string, opts ...Option) (bool, error) {
	t.Helper()
	kp := generateTestMinisignKeypair(t, [8]byte{9, 8, 7, 6, 5, 4, 3, 2})
	payload := bytes.Repeat([]byte("OLD-BUT-GENUINE-RELEASE-"), 64)
	sig := base64.StdEncoding.EncodeToString([]byte(kp.sign(payload, true, trustedComment)))

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{Version: announced, URL: srvURL + "/app.tar.gz", Signature: sig})
	})
	mux.HandleFunc("/app.tar.gz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(payload) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	srvURL = srv.URL

	installed := false
	all := append([]Option{
		WithCurrentVersion("1.0.0"),
		WithEndpoints(srv.URL + "/latest.json"),
		WithPublicKey(kp.tauriBase64PubKey()),
		WithDownloadDir(t.TempDir()),
		WithInstaller(func(context.Context, string, UpdateInfo) error {
			installed = true
			return nil
		}),
	}, opts...)
	p := New(all...)
	t.Cleanup(p.CloseAll)
	info, err := p.Check(context.Background(), CheckOptions{})
	if err != nil || info == nil {
		t.Fatalf("Check announcing %q = %+v, %v", announced, info, err)
	}
	err = p.DownloadAndInstall(context.Background(), info.RID, nil, nil)
	return installed, err
}

// The manifest is unsigned: an endpoint can announce 2.0.0 for a genuine 1.5.0 artifact.
// Like tauri-plugin-updater's verify_signed_version, a version recorded in the signed
// trusted comment must match the announced one, whether or not it is required.
func TestSignedVersionMustMatchAnnouncedVersion(t *testing.T) {
	installed, err := runSignedRelease(t, "2.0.0", "timestamp:1765000000\tfile:app.tar.gz\tversion:1.5.0")
	if err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) || !strings.Contains(err.Error(), `"1.5.0"`) {
		t.Fatalf("artifact signed for 1.5.0 announced as 2.0.0: err = %v, want %s naming 1.5.0", err, ErrCodeSignatureInvalid)
	}
	if installed {
		t.Fatal("artifact signed for 1.5.0 was installed as 2.0.0")
	}
}

func TestSignedVersionMatchesEquivalentSpelling(t *testing.T) {
	installed, err := runSignedRelease(t, "2.0.0", "timestamp:1765000000\tfile:app.tar.gz\tversion:v2.0.0")
	if err != nil || !installed {
		t.Fatalf("artifact signed for v2.0.0 announced as 2.0.0: installed=%v err=%v", installed, err)
	}
}

// Signatures made before signers recorded the version carry none; Tauri accepts them
// unless requireSignedVersion is set.
func TestUnversionedSignatureNeedsRequireSignedVersionOff(t *testing.T) {
	const legacy = "timestamp:1765000000\tfile:app.tar.gz"
	if installed, err := runSignedRelease(t, "2.0.0", legacy); err != nil || !installed {
		t.Fatalf("unversioned signature with requireSignedVersion off: installed=%v err=%v", installed, err)
	}
	installed, err := runSignedRelease(t, "2.0.0", legacy, WithRequireSignedVersion(true))
	if err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) || installed {
		t.Fatalf("unversioned signature with requireSignedVersion on: installed=%v err=%v", installed, err)
	}
	installed, err = runSignedRelease(t, "2.0.0", legacy, WithConfig(Config{RequireSignedVersion: true}))
	if err == nil || installed {
		t.Fatalf("Config.RequireSignedVersion did not apply: installed=%v err=%v", installed, err)
	}
}

// AddPending metadata did not come from a check, so (like restore_update) it always
// needs a signed version.
func TestAddPendingRequiresSignedVersion(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{1, 1, 2, 3, 5, 8, 13, 21})
	payload := []byte("genuine release bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(payload) }))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		comment string
		ok      bool
	}{
		{"timestamp:1765000000\tfile:app.tar.gz", false},
		{"timestamp:1765000000\tfile:app.tar.gz\tversion:1.5.0", false},
		{"timestamp:1765000000\tfile:app.tar.gz\tversion:2.0.0", true},
	} {
		installed := false
		p := New(
			WithCurrentVersion("1.0.0"),
			WithPublicKey(kp.tauriBase64PubKey()),
			WithDownloadDir(t.TempDir()),
			WithInstaller(func(context.Context, string, UpdateInfo) error {
				installed = true
				return nil
			}),
		)
		sig := base64.StdEncoding.EncodeToString([]byte(kp.sign(payload, true, tc.comment)))
		rid := p.AddPending(UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL, Signature: sig})
		err := p.DownloadAndInstall(context.Background(), rid, nil, nil)
		if (err == nil) != tc.ok || installed != tc.ok {
			t.Errorf("AddPending 2.0.0 with trusted comment %q: installed=%v err=%v, want ok=%v", tc.comment, installed, err, tc.ok)
		}
		p.CloseAll()
	}
}

func TestSignedVersionParsing(t *testing.T) {
	for comment, want := range map[string]string{
		"timestamp:1\tfile:a.tar.gz\tversion:1.2.3": "1.2.3",
		"version:0.1.0":                             "0.1.0",
		"timestamp:1\tfile:version:9.9.9":           "",
		"timestamp:1\tfile:a.tar.gz":                "",
	} {
		got, ok := SignedVersion(comment)
		if got != want || ok != (want != "") {
			t.Errorf("SignedVersion(%q) = %q, %v; want %q", comment, got, ok, want)
		}
	}
}
