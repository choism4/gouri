package config

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type fakeRunner struct {
	fn func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	out, err := f.fn(cmd)
	return util.CheckExitCode(cmd, out, err)
}

func makeCert(t *testing.T, org, cn, ou string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subj := pkix.Name{CommonName: cn, OrganizationalUnit: []string{ou}}
	if org != "" {
		subj.Organization = []string{org}
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      subj,
		NotBefore:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestRawDetectAndPrompt(t *testing.T) {
	cert1 := makeCert(t, "Example Org A", "Apple Development: A (TESTTEAM01)", "TESTTEAM01")
	cert2 := makeCert(t, "Example Org B", "Apple Development: B (TESTTEAM02)", "TESTTEAM02")
	both := append(append([]byte(nil), cert1...), cert2...)

	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if len(cmd.Args) == 5 && cmd.Args[4] == "Development:" {
			return util.CommandOutput{Stdout: both}, nil
		}
		return util.CommandOutput{}, nil
	}}

	raw, err := Detect(r)
	if err != nil {
		t.Fatalf("Detect error: %v", err)
	}
	if raw.DevelopmentTeam == nil || *raw.DevelopmentTeam != "TESTTEAM01" {
		t.Fatalf("Detect team = %v, want TESTTEAM01", raw.DevelopmentTeam)
	}

	var out bytes.Buffer
	rawPrompt, err := Prompt(r, util.NewPrompter(strings.NewReader("1\n"), &out), util.DefaultTextWrapper())
	if err != nil {
		t.Fatalf("Prompt index error: %v", err)
	}
	if rawPrompt.DevelopmentTeam == nil || *rawPrompt.DevelopmentTeam != "TESTTEAM02" {
		t.Fatalf("Prompt team = %v, want TESTTEAM02", rawPrompt.DevelopmentTeam)
	}

	rawPromptZero, err := Prompt(r, util.NewPrompter(strings.NewReader("0\n"), &out), util.DefaultTextWrapper())
	if err != nil {
		t.Fatalf("Prompt index 0 error: %v", err)
	}
	if rawPromptZero.DevelopmentTeam == nil || *rawPromptZero.DevelopmentTeam != "TESTTEAM01" {
		t.Fatalf("Prompt team[0] = %v, want TESTTEAM01", rawPromptZero.DevelopmentTeam)
	}

	rawPromptOOB, err := Prompt(r, util.NewPrompter(strings.NewReader("2\n"), &out), util.DefaultTextWrapper())
	if err != nil {
		t.Fatalf("Prompt out-of-bounds index error: %v", err)
	}
	if rawPromptOOB.DevelopmentTeam == nil || *rawPromptOOB.DevelopmentTeam != "2" {
		t.Fatalf("Prompt team[2] = %v, want literal \"2\"", rawPromptOOB.DevelopmentTeam)
	}

	// Empty list + empty first line then manual team ID.
	rEmpty := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, nil
	}}
	out.Reset()
	rawManual, err := Prompt(rEmpty, util.NewPrompter(strings.NewReader("\nMANUALTEAM\n"), &out), util.DefaultTextWrapper())
	if err != nil {
		t.Fatalf("Prompt manual error: %v", err)
	}
	if rawManual.DevelopmentTeam == nil || *rawManual.DevelopmentTeam != "MANUALTEAM" {
		t.Fatalf("manual team = %v, want MANUALTEAM", rawManual.DevelopmentTeam)
	}
	if !strings.Contains(out.String(), "-- none --") || !strings.Contains(out.String(), "Uh-oh, you need to specify a development team ID.") {
		t.Fatalf("unexpected prompt output: %s", out.String())
	}

	// Lookup errors
	rErr := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, errors.New("sec fail")
	}}
	if _, err := Detect(rErr); err == nil || !strings.Contains(err.Error(), "Failed to find Apple developer teams") {
		t.Fatalf("Detect err = %v", err)
	}
	if _, err := Prompt(rErr, util.NewPrompter(strings.NewReader(""), &out), util.DefaultTextWrapper()); err == nil || !strings.Contains(err.Error(), "Failed to find Apple developer teams") {
		t.Fatalf("Prompt err = %v", err)
	}
}

func TestConfigIpaAndAppPaths(t *testing.T) {
	root := t.TempDir()
	stylized := "Demo App"
	a, err := app.FromRaw(root, app.Raw{
		Name:         "demo_app",
		StylizedName: &stylized,
		Identifier:   "com.example.demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	team := "TESTTEAM01"
	cfg, err := FromRaw(a, &Raw{DevelopmentTeam: &team})
	if err != nil {
		t.Fatal(err)
	}
	wantApp := filepath.Join(cfg.ExportDir(), "Payload", "Demo App.app")
	if got := cfg.AppPath(); got != wantApp {
		t.Fatalf("AppPath = %q, want %q", got, wantApp)
	}
	if _, err := cfg.IpaPath(); err == nil || !strings.Contains(err.Error(), "demo_app_iOS.ipa") || !strings.Contains(err.Error(), "Demo App.ipa") {
		t.Fatalf("missing IpaPath err = %v", err)
	}
	if err := os.MkdirAll(cfg.ExportDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	newIPA := filepath.Join(cfg.ExportDir(), "Demo App.ipa")
	if err := os.WriteFile(newIPA, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := cfg.IpaPath()
	if err != nil || got != newIPA {
		t.Fatalf("IpaPath new = (%q, %v), want %q", got, err, newIPA)
	}
	oldIPA := filepath.Join(cfg.ExportDir(), "demo_app_iOS.ipa")
	if err := os.WriteFile(oldIPA, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = cfg.IpaPath()
	if err != nil || got != oldIPA {
		t.Fatalf("IpaPath old precedence = (%q, %v), want %q", got, err, oldIPA)
	}
}
