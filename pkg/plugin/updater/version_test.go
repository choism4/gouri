package updater_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/pkg/plugin/updater"
)

func manifestServer(t *testing.T, version string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var downloads atomic.Int32
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"version":%q,"url":%q,"signature":"sig"}`, version, srv.URL+"/pkg")
	})
	mux.HandleFunc("/pkg", func(w http.ResponseWriter, _ *http.Request) {
		downloads.Add(1)
		_, _ = w.Write([]byte("payload"))
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &downloads
}

// Like tauri-plugin-updater's default version_comparator, check only reports an
// update that is strictly newer; an older or equal release (even a validly signed
// one replayed by the server) is "no update".
func TestCheckRefusesOlderOrEqualVersions(t *testing.T) {
	for _, version := range []string{"1.0.0", "0.9.0", "1.0.0-rc.1", "v0.1.0"} {
		srv, _ := manifestServer(t, version)
		p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithEndpoints(srv.URL+"/latest.json"))
		info, err := p.Check(context.Background(), updater.CheckOptions{})
		if err != nil || info != nil {
			t.Errorf("Check with manifest %q over 1.0.0 = %+v, %v; want no update", version, info, err)
		}
	}
	srv, _ := manifestServer(t, "1.0.1")
	p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithEndpoints(srv.URL+"/latest.json"))
	if info, err := p.Check(context.Background(), updater.CheckOptions{}); err != nil || info == nil || info.Version != "1.0.1" {
		t.Fatalf("Check with newer manifest = %+v, %v", info, err)
	}
}

// tauri-plugin-updater deserializes the manifest version as semver::Version, so a
// version that does not parse is an error rather than a guess like "1.2" -> 1.2.0.
func TestCheckRejectsInvalidManifestVersion(t *testing.T) {
	for _, version := range []string{"1.2", "2.0.0.1", "01.0.0", "latest", "2.0.0-", "2.0.0-01"} {
		srv, _ := manifestServer(t, version)
		p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithEndpoints(srv.URL+"/latest.json"))
		info, err := p.Check(context.Background(), updater.CheckOptions{})
		if err == nil {
			t.Errorf("Check with manifest version %q = %+v, want an error", version, info)
		}
	}
}

// check({ allowDowngrades: true }) in tauri-plugin-updater swaps the comparator for
// update.version != current: older releases are offered, the running one is not.
func TestCheckAllowDowngrades(t *testing.T) {
	older, _ := manifestServer(t, "0.9.0")
	p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithEndpoints(older.URL+"/latest.json"))
	raw, err := json.Marshal(map[string]any{"allowDowngrades": true})
	if err != nil {
		t.Fatal(err)
	}
	var opts updater.CheckOptions
	if err := json.Unmarshal(raw, &opts); err != nil || !opts.AllowDowngrades {
		t.Fatalf("allowDowngrades did not decode: %+v, %v", opts, err)
	}
	info, err := p.Check(context.Background(), opts)
	if err != nil || info == nil || info.Version != "0.9.0" {
		t.Fatalf("Check allowDowngrades with 0.9.0 = %+v, %v", info, err)
	}

	same, _ := manifestServer(t, "1.0.0")
	p = updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithEndpoints(same.URL+"/latest.json"))
	if info, err := p.Check(context.Background(), opts); err != nil || info != nil {
		t.Fatalf("Check allowDowngrades with the running version = %+v, %v; want no update", info, err)
	}
}

// A pending update registered with AddPending skips Check, so Download must apply the
// version rule itself; otherwise an old signed release could be installed over a newer app.
func TestDownloadRefusesPendingDowngrade(t *testing.T) {
	srv, downloads := manifestServer(t, "")
	for _, version := range []string{"0.9.0", "1.0.0", "not-a-version"} {
		installed := false
		p := updater.New(
			updater.WithCurrentVersion("1.0.0"),
			updater.WithDownloadDir(t.TempDir()),
			updater.WithoutSignatureVerification(),
			updater.WithInstaller(func(context.Context, string, updater.UpdateInfo) error {
				installed = true
				return nil
			}),
		)
		rid := p.AddPending(updater.UpdateInfo{Version: version, CurrentVersion: "0.1.0", DownloadURL: srv.URL + "/pkg"})
		err := p.DownloadAndInstall(context.Background(), rid, nil, nil)
		if err == nil || !strings.Contains(err.Error(), updater.ErrCodeVersionRejected) {
			t.Errorf("DownloadAndInstall of pending %q over 1.0.0 = %v, want %s", version, err, updater.ErrCodeVersionRejected)
		}
		if installed {
			t.Errorf("pending %q was installed over 1.0.0", version)
		}
		p.CloseAll()
	}
	if n := downloads.Load(); n != 0 {
		t.Fatalf("refused updates were downloaded %d times", n)
	}
}

func TestVersionComparatorOverridesDefault(t *testing.T) {
	srv, _ := manifestServer(t, "0.9.0")
	var gotCurrent, gotUpdate string
	p := updater.New(
		updater.WithCurrentVersion("1.0.0"),
		updater.WithEndpoints(srv.URL+"/latest.json"),
		updater.WithVersionComparator(func(current string, update updater.UpdateInfo) bool {
			gotCurrent, gotUpdate = current, update.Version
			return true
		}),
	)
	info, err := p.Check(context.Background(), updater.CheckOptions{})
	if err != nil || info == nil || info.Version != "0.9.0" {
		t.Fatalf("Check with an accept-all comparator = %+v, %v", info, err)
	}
	if gotCurrent != "1.0.0" || gotUpdate != "0.9.0" {
		t.Fatalf("comparator got (%q, %q), want (1.0.0, 0.9.0)", gotCurrent, gotUpdate)
	}
}

func TestCheckRejectsInvalidRunningVersion(t *testing.T) {
	srv, _ := manifestServer(t, "2.0.0")
	p := updater.New(updater.WithCurrentVersion("dev"), updater.WithEndpoints(srv.URL+"/latest.json"))
	_, err := p.Check(context.Background(), updater.CheckOptions{})
	if err == nil || !strings.Contains(err.Error(), updater.ErrCodeVersionRejected) {
		t.Fatalf("Check with running version %q = %v, want %s", "dev", err, updater.ErrCodeVersionRejected)
	}
}

func TestValidateVersion(t *testing.T) {
	for _, v := range []string{"1.0.0", "v1.2.3", "0.0.0", "1.2.3-rc.1", "1.2.3-alpha-beta.0.x", "1.2.3+build.01", "1.2.3-rc.1+sha.abc"} {
		if err := updater.ValidateVersion(v); err != nil {
			t.Errorf("ValidateVersion(%q) = %v", v, err)
		}
	}
	for _, v := range []string{"", "1", "1.2", "1.2.3.4", "1.02.3", "a.b.c", "1.2.3-", "1.2.3-rc..1", "1.2.3-01", "1.2.3+", "1.2.3_rc", "-1.2.3"} {
		if err := updater.ValidateVersion(v); err == nil {
			t.Errorf("ValidateVersion(%q) = nil, want an error", v)
		}
	}
}

// ValidateVersion and CompareVersions read the same version: both strip leading "v"s
// like tauri-plugin-updater's trim_start_matches('v'), and neither strips "V".
func TestVersionPrefixIsTrimmedConsistently(t *testing.T) {
	if updater.ValidateVersion("vv1.2.3") != nil || updater.CompareVersions("vv1.2.3", "1.2.3") != 0 {
		t.Fatal(`"vv1.2.3" must validate and equal 1.2.3`)
	}
	if updater.ValidateVersion("V1.2.3") == nil {
		t.Fatal(`"V1.2.3" must not validate`)
	}
}

func TestConfiguredDowngradesRespectComparator(t *testing.T) {
	srv, _ := manifestServer(t, "0.9.0")
	p := updater.New(
		updater.WithCurrentVersion("1.0.0"),
		updater.WithEndpoints(srv.URL+"/latest.json"),
		updater.WithConfig(updater.Config{AllowDowngrades: true}),
		updater.WithVersionComparator(func(string, updater.UpdateInfo) bool { return false }),
	)
	defer p.CloseAll()
	for _, opts := range []updater.CheckOptions{{}, {AllowDowngrades: true}} {
		got, err := p.Check(context.Background(), opts)
		if err != nil || got != nil {
			t.Fatalf("rejected release offered: %+v, %v", got, err)
		}
	}
}

func TestNumericPrereleaseCannotDowngradeAlphanumeric(t *testing.T) {
	srv, _ := manifestServer(t, "2.0.0-2")
	p := updater.New(updater.WithCurrentVersion("2.0.0-1beta"), updater.WithEndpoints(srv.URL+"/latest.json"))
	defer p.CloseAll()
	got, err := p.Check(context.Background(), updater.CheckOptions{})
	if err != nil || got != nil {
		t.Errorf("older prerelease offered: %+v, %v", got, err)
	}
	for _, pair := range [][2]string{
		{"2.0.0-2", "2.0.0-1beta"},
		{"2.0.0-rc.99999999999999999999", "2.0.0-rc.100000000000000000000"},
		{"2.0.0-2", "2.0.0--1"},
	} {
		a, b := pair[0], pair[1]
		if updater.CompareVersions(a, b) != -1 || updater.CompareVersions(b, a) != 1 {
			t.Errorf("want %q before %q", a, b)
		}
	}
}
