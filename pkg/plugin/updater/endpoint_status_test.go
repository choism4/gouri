package updater_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/updater"
)

// endpointReply describes how one test endpoint answers a manifest request.
type endpointReply struct {
	status  int    // HTTP status; 0 means 200
	version string // manifest version for a 2xx reply other than 204
	body    string // raw body, used instead of a manifest when set
}

// TestCheckEndpointStatusFallback matches tauri-plugin-updater v2's endpoint loop:
// 204 ends the check with no update, while transport errors, non-2xx statuses and
// unusable manifests move on to the next endpoint.
func TestCheckEndpointStatusFallback(t *testing.T) {
	cases := []struct {
		name        string
		replies     []endpointReply
		wantVersion string // "" means no update
		wantErr     string // substring; "" means no error
		wantHits    []int64
	}{
		{
			name:     "single 204",
			replies:  []endpointReply{{status: http.StatusNoContent}},
			wantHits: []int64{1},
		},
		{
			name:     "204 on primary skips newer fallback",
			replies:  []endpointReply{{status: http.StatusNoContent}, {version: "2.0.0"}},
			wantHits: []int64{1, 0},
		},
		{
			name:        "503 then fallback",
			replies:     []endpointReply{{status: http.StatusServiceUnavailable}, {version: "1.5.0"}},
			wantVersion: "1.5.0",
			wantHits:    []int64{1, 1},
		},
		{
			name:     "503 then 204",
			replies:  []endpointReply{{status: http.StatusServiceUnavailable}, {status: http.StatusNoContent}},
			wantHits: []int64{1, 1},
		},
		{
			name:        "newer release on primary skips fallback",
			replies:     []endpointReply{{version: "1.5.0"}, {version: "2.0.0"}},
			wantVersion: "1.5.0",
			wantHits:    []int64{1, 0},
		},
		{
			name:     "same version is no update",
			replies:  []endpointReply{{version: "1.0.0"}},
			wantHits: []int64{1},
		},
		{
			name:        "malformed manifest then fallback",
			replies:     []endpointReply{{body: "not json"}, {version: "1.5.0"}},
			wantVersion: "1.5.0",
			wantHits:    []int64{1, 1},
		},
		{
			name:     "missing version is an error",
			replies:  []endpointReply{{body: "{}"}},
			wantErr:  "missing version",
			wantHits: []int64{1},
		},
		{
			name:     "every endpoint fails",
			replies:  []endpointReply{{status: http.StatusServiceUnavailable}, {status: http.StatusNotFound}},
			wantErr:  "HTTP 404",
			wantHits: []int64{1, 1},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := make([]int64, len(tc.replies))
			endpoints := make([]string, len(tc.replies))
			for i, reply := range tc.replies {
				i, reply := i, reply
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					atomic.AddInt64(&hits[i], 1)
					serveReply(w, reply)
				}))
				t.Cleanup(srv.Close)
				endpoints[i] = srv.URL
			}

			client := updater.New(
				updater.WithCurrentVersion("1.0.0"),
				updater.WithEndpoints(endpoints...),
				updater.WithoutSignatureVerification(),
			)
			defer client.CloseAll()

			info, err := client.Check(context.Background(), updater.CheckOptions{})
			switch {
			case tc.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Check() error = %v, want it to contain %q", err, tc.wantErr)
				}
			case err != nil:
				t.Fatalf("Check() error = %v", err)
			case tc.wantVersion == "":
				if info != nil {
					t.Fatalf("Check() = %+v, want no update", info)
				}
			default:
				if info == nil || !info.Available || info.Version != tc.wantVersion {
					t.Fatalf("Check() = %+v, want update %s", info, tc.wantVersion)
				}
			}
			for i, want := range tc.wantHits {
				if got := atomic.LoadInt64(&hits[i]); got != want {
					t.Fatalf("endpoint %d requests = %d, want %d", i, got, want)
				}
			}
		})
	}
}

// TestCheckCommandReturnsNullOn204 pins the IPC result the JS check() reads: a 204
// endpoint yields a successful response whose data serializes to null.
func TestCheckCommandReturnsNullOn204(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithEndpoints(srv.URL))
	defer p.CloseAll()
	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	resp := r.Handle(context.Background(), core.InvokeRequest{ID: "no-update", Cmd: updater.CmdCheck})
	if !resp.OK {
		t.Fatalf("check failed: %+v", resp)
	}
	data, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("marshal data: %v", err)
	}
	if string(data) != "null" {
		t.Fatalf("check data = %s, want null", data)
	}
}

func serveReply(w http.ResponseWriter, reply endpointReply) {
	status := reply.status
	if status == 0 {
		status = http.StatusOK
	}
	if status < 200 || status >= 300 || status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if reply.body != "" {
		_, _ = w.Write([]byte(reply.body))
		return
	}
	_ = json.NewEncoder(w).Encode(updater.Manifest{
		Version: reply.version,
		URL:     "https://example.invalid/pkg.bin",
		SHA256:  strings.Repeat("a", 64),
	})
}
