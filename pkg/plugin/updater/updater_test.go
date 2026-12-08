package updater_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/updater"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"0.10.0", "0.2.0", 1},
		{"v1.2.3", "1.2.3", 0},
		{"1.2.3-rc.1", "1.2.3", -1},
		{"1.2.3", "1.2.3-rc.1", 1},
		{"1.2.3-alpha.1", "1.2.3-alpha.2", -1},
		{"2.0.0", "1.99.99", 1},
	}
	for _, tc := range cases {
		if got := updater.CompareVersions(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestUpdaterCheckDownloadVerifyInstallAndClose(t *testing.T) {
	artifactBytes := bytes.Repeat([]byte("GOURI-RELEASE-PAYLOAD-"), 4096) // ~90 KiB -> multiple streaming chunks
	sum := sha256.Sum256(artifactBytes)
	validSHA := hex.EncodeToString(sum[:])

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/bad-endpoint", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Header") != "ok" {
			http.Error(w, "missing header", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(updater.Manifest{
			Version: "1.5.0",
			Notes:   "Performance improvements",
			PubDate: "2026-12-01T00:00:00Z",
			Platforms: map[string]updater.PlatformArtifact{
				"darwin-aarch64": {
					URL:    srvURL + "/release.tar.gz",
					SHA256: validSHA,
				},
			},
		})
	})
	mux.HandleFunc("/manifest-bad-sha.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(updater.Manifest{
			Version: "1.5.0",
			URL:     srvURL + "/release.tar.gz",
			SHA256:  strings.Repeat("0", 64),
		})
	})
	mux.HandleFunc("/release.tar.gz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(artifactBytes)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	var progressMu sync.Mutex
	var progressEvents []updater.DownloadEvent
	var channelCalls []string
	var installedPath string
	var installedVersion string

	p := updater.New(
		updater.WithCurrentVersion("1.0.0"),
		updater.WithTarget("darwin-aarch64"),
		updater.WithEndpoints(srv.URL+"/bad-endpoint", srv.URL+"/manifest.json"),
		updater.WithHeaders(map[string]string{"X-Test-Header": "ok"}),
		updater.WithDownloadDir(t.TempDir()),
		updater.WithRequireSHA256(true),
		// This test covers streaming, checksum and IPC plumbing; signature
		// verification is covered by the minisign tests.
		updater.WithoutSignatureVerification(),
		updater.WithProgressCallback(func(ev updater.DownloadEvent) {
			progressMu.Lock()
			progressEvents = append(progressEvents, ev)
			progressMu.Unlock()
		}),
		updater.WithChannelSenderResolver(func(_ context.Context) ipc.ChannelSender {
			return ipc.ChannelSenderFunc(func(js string) error {
				channelCalls = append(channelCalls, js)
				return nil
			})
		}),
		updater.WithInstaller(func(_ context.Context, artifactPath string, info updater.UpdateInfo) error {
			data, err := os.ReadFile(artifactPath)
			if err != nil {
				return err
			}
			if !bytes.Equal(data, artifactBytes) {
				t.Errorf("installed artifact bytes mismatch")
			}
			installedPath = artifactPath
			installedVersion = info.Version
			return nil
		}),
	)
	defer p.CloseAll()

	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}

	// 1. Check finds update 1.5.0 via fallback endpoint.
	checkResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:  "1",
		Cmd: updater.CmdCheck,
	})
	if !checkResp.OK {
		t.Fatalf("check failed: %+v", checkResp)
	}
	info, ok := checkResp.Data.(*updater.UpdateInfo)
	if !ok || info == nil || !info.Available || info.Version != "1.5.0" || info.RID == 0 {
		t.Fatalf("unexpected check result: %#v", checkResp.Data)
	}

	// 2. Install before download must fail.
	prematureInstall := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "2",
		Cmd:  updater.CmdInstall,
		Args: mustMarshalJSON(t, map[string]any{"rid": info.RID}),
	})
	if prematureInstall.OK {
		t.Fatalf("expected install before download to fail")
	}

	// 3. Download streams progress to both Go callback and __CHANNEL__:11.
	dlResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "3",
		Cmd:  updater.CmdDownload,
		Args: mustMarshalJSON(t, map[string]any{"rid": info.RID, "onEvent": "__CHANNEL__:11"}),
	})
	if !dlResp.OK {
		t.Fatalf("download failed: %+v", dlResp)
	}

	progressMu.Lock()
	evCount := len(progressEvents)
	firstEv := progressEvents[0].Event
	lastEv := progressEvents[evCount-1].Event
	progressMu.Unlock()
	if evCount < 3 || firstEv != "Started" || lastEv != "Finished" {
		t.Fatalf("unexpected progress sequence: count=%d first=%q last=%q", evCount, firstEv, lastEv)
	}
	// One {message, index} per event plus Tauri's end-of-channel message.
	if len(channelCalls) != evCount+1 {
		t.Fatalf("expected %d channel calls, got %d", evCount+1, len(channelCalls))
	}
	if !strings.Contains(channelCalls[0], `runCallback(11,{message:`) || !strings.Contains(channelCalls[0], `,index:0}`) {
		t.Fatalf("unexpected channel JS: %s", channelCalls[0])
	}
	if want := fmt.Sprintf("runCallback(11,{end:true,index:%d})", evCount); !strings.Contains(channelCalls[evCount], want) {
		t.Fatalf("last channel JS = %s, want %s", channelCalls[evCount], want)
	}

	// 4. Install succeeds on verified artifact.
	instResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "4",
		Cmd:  updater.CmdInstall,
		Args: mustMarshalJSON(t, map[string]any{"rid": info.RID}),
	})
	if !instResp.OK {
		t.Fatalf("install failed: %+v", instResp)
	}
	if installedVersion != "1.5.0" || installedPath == "" {
		t.Fatalf("installer not invoked properly: path=%q ver=%q", installedPath, installedVersion)
	}

	// 5. Close removes temporary artifact and clears rid.
	closeResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "5",
		Cmd:  updater.CmdClose,
		Args: mustMarshalJSON(t, map[string]any{"rid": info.RID}),
	})
	if !closeResp.OK {
		t.Fatalf("close failed: %+v", closeResp)
	}
	if _, err := os.Stat(installedPath); !os.IsNotExist(err) {
		t.Fatalf("expected temp artifact %q to be deleted on close, stat err=%v", installedPath, err)
	}

	// 6. SHA-256 mismatch rejects corrupted download and cleans up temp file.
	badInfo, err := p.Check(context.Background(), updater.CheckOptions{
		Endpoints: []string{srv.URL + "/manifest-bad-sha.json"},
	})
	if err != nil || badInfo == nil {
		t.Fatalf("Check(bad-sha) = (%v, %v)", badInfo, err)
	}
	dlAndInstResp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "6",
		Cmd:  updater.CmdDownloadAndInstall,
		Args: mustMarshalJSON(t, map[string]any{"rid": badInfo.RID}),
	})
	if dlAndInstResp.OK || !strings.Contains(dlAndInstResp.Error, updater.ErrCodeChecksumMismatch) {
		t.Fatalf("expected ERR_CHECKSUM_MISMATCH, got %+v", dlAndInstResp)
	}

	// 7. Up-to-date check returns nil.
	upToDate := updater.New(
		updater.WithCurrentVersion("2.0.0"),
		updater.WithEndpoints(srv.URL+"/manifest.json"),
		updater.WithHeaders(map[string]string{"X-Test-Header": "ok"}),
	)
	none, err := upToDate.Check(context.Background(), updater.CheckOptions{})
	if err != nil || none != nil {
		t.Fatalf("up-to-date Check() = (%+v, %v), want (nil, nil)", none, err)
	}
}

func mustMarshalJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}

func TestAddPendingAndRegisterPending(t *testing.T) {
	payload := []byte("custom-check-update-binary")
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	var installedVer string
	p := updater.New(
		updater.WithCurrentVersion("1.0.0"),
		updater.WithDownloadDir(t.TempDir()),
		updater.WithoutSignatureVerification(),
		updater.WithInstaller(func(_ context.Context, _ string, info updater.UpdateInfo) error {
			installedVer = info.Version
			return nil
		}),
	)
	defer p.CloseAll()

	rid := p.AddPending(updater.UpdateInfo{
		Version:     "2.1.0",
		DownloadURL: srv.URL + "/pkg.bin",
		SHA256:      wantSHA,
	})
	if rid == 0 {
		t.Fatal("AddPending() returned zero RID")
	}

	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "up_pending",
		Cmd:  updater.CmdDownloadAndInstall,
		Args: mustMarshalJSON(t, map[string]any{"rid": rid}),
	})
	if !resp.OK || installedVer != "2.1.0" {
		t.Fatalf("download_and_install via AddPending failed: resp=%+v installedVer=%q", resp, installedVer)
	}

	reg := p.RegisterPending(updater.UpdateInfo{
		Version:     "2.2.0",
		DownloadURL: srv.URL + "/pkg.bin",
		SHA256:      wantSHA,
	})
	if reg == nil || reg.RID <= rid || !reg.Available || reg.CurrentVersion != "1.0.0" {
		t.Fatalf("RegisterPending() unexpected result: %+v", reg)
	}
}

// Tauri's updater config requires a pubkey and always verifies the signature. Gouri
// used to skip verification silently when no key was configured, installing whatever
// the update server returned.
func TestDownloadRefusesUnverifiableUpdateWithoutPublicKey(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte("tampered-payload"))
	}))
	defer srv.Close()

	installed := false
	p := updater.New(
		updater.WithCurrentVersion("1.0.0"),
		updater.WithDownloadDir(t.TempDir()),
		updater.WithInstaller(func(context.Context, string, updater.UpdateInfo) error {
			installed = true
			return nil
		}),
	)
	defer p.CloseAll()
	rid := p.AddPending(updater.UpdateInfo{Version: "9.9.9", DownloadURL: srv.URL + "/pkg"})

	err := p.DownloadAndInstall(context.Background(), rid, nil, nil)
	if err == nil || !strings.Contains(err.Error(), updater.ErrCodeSignatureInvalid) {
		t.Fatalf("DownloadAndInstall without a public key = %v, want %s", err, updater.ErrCodeSignatureInvalid)
	}
	if installed || hits != 0 {
		t.Fatalf("unverifiable update was fetched (%d requests) or installed (%v)", hits, installed)
	}
}

// Install used to report success without doing anything when no installer was set.
func TestInstallWithoutInstallerIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()

	p := updater.New(
		updater.WithCurrentVersion("1.0.0"),
		updater.WithDownloadDir(t.TempDir()),
		updater.WithoutSignatureVerification(),
	)
	defer p.CloseAll()
	rid := p.AddPending(updater.UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL + "/pkg"})
	if _, err := p.Download(context.Background(), rid, nil, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	// An unverified download never reaches a built-in installer (and outside a .app
	// bundle macOS has none), so this is ERR_UNSUPPORTED on every OS.
	err := p.Install(context.Background(), rid)
	if err == nil || !strings.Contains(err.Error(), "ERR_UNSUPPORTED") {
		t.Fatalf("Install without an installer = %v, want ERR_UNSUPPORTED", err)
	}
}

func TestWithoutSignatureVerificationLogsWarning(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	updater.New(updater.WithCurrentVersion("1.0.0"))
	if buf.Len() != 0 {
		t.Fatalf("unexpected log output for a verifying updater: %s", buf.String())
	}
	updater.New(updater.WithoutSignatureVerification())
	if out := buf.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "updater_signature_verification_disabled") {
		t.Fatalf("WithoutSignatureVerification did not log a warning, got %q", out)
	}
}
