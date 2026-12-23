package teams

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type fakeRunner struct {
	calls []util.Command
	fn    func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	out, err := f.fn(cmd)
	return util.CheckExitCode(cmd, out, err)
}

func makeSyntheticCertPEM(t *testing.T, subject pkix.Name) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      subject,
		NotBefore:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestFindDevelopmentTeams(t *testing.T) {
	certOrg := makeSyntheticCertPEM(t, pkix.Name{
		CommonName:         "Apple Development: Example User (TESTTEAM01)",
		Organization:       []string{"Example Org"},
		OrganizationalUnit: []string{"TESTTEAM01"},
	})
	certCNNew := makeSyntheticCertPEM(t, pkix.Name{
		CommonName:         "Apple Development: Beta User (TESTTEAM02)",
		OrganizationalUnit: []string{"TESTTEAM02"},
	})
	certCNOld := makeSyntheticCertPEM(t, pkix.Name{
		CommonName:         "Apple Developer: Alpha User (TESTTEAM03)",
		OrganizationalUnit: []string{"TESTTEAM03"},
	})
	certRaw := makeSyntheticCertPEM(t, pkix.Name{
		CommonName:         "Custom Cert Name",
		OrganizationalUnit: []string{"TESTTEAM04"},
	})
	certNoCN := makeSyntheticCertPEM(t, pkix.Name{
		OrganizationalUnit: []string{"TESTTEAM05"},
	})
	certNoOU := makeSyntheticCertPEM(t, pkix.Name{
		CommonName: "No OU Cert",
	})
	dupOrg := append([]byte(nil), certOrg...)

	newPEM := append(append(append([]byte(nil), certOrg...), certCNNew...), certNoCN...)
	oldPEM := append(append(append(append([]byte(nil), certCNOld...), certRaw...), certNoOU...), dupOrg...)

	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if len(cmd.Args) == 5 && cmd.Args[4] == "Development:" {
			return util.CommandOutput{Stdout: newPEM}, nil
		}
		if len(cmd.Args) == 5 && cmd.Args[4] == "Developer:" {
			return util.CommandOutput{Stdout: oldPEM}, nil
		}
		return util.CommandOutput{}, errors.New("unexpected command")
	}}

	teams, err := FindDevelopmentTeams(r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(r.calls) != 2 || r.calls[0].Args[4] != "Development:" || r.calls[1].Args[4] != "Developer:" {
		t.Fatalf("unexpected call order: %+v", r.calls)
	}
	want := []Team{
		{Name: "Alpha User", ID: "TESTTEAM03"},
		{Name: "Beta User", ID: "TESTTEAM02"},
		{Name: "Custom Cert Name", ID: "TESTTEAM04"},
		{Name: "Example Org", ID: "TESTTEAM01"},
	}
	if len(teams) != len(want) {
		t.Fatalf("got %+v, want %+v", teams, want)
	}
	for i := range want {
		if teams[i] != want[i] {
			t.Fatalf("teams[%d] = %+v, want %+v", i, teams[i], want[i])
		}
	}
}

func TestTeamsErrors(t *testing.T) {
	if _, err := TeamFromX509(nil); err == nil || err.Error() != "skipping cert, missing common name" {
		t.Fatalf("nil cert err = %v", err)
	}
	// Well-formed non-CERTIFICATE PEM blocks are ignored (matching x509-certificate 0.24.0).
	if got, err := TeamsFromPEM([]byte("-----BEGIN OTHER-----\nAAAA\n-----END OTHER-----\n")); err != nil || len(got) != 0 {
		t.Fatalf("well-formed OTHER PEM = (%+v, %v), want ([], nil)", got, err)
	}
	if got, err := TeamsFromPEM([]byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")); err != nil || len(got) != 0 {
		t.Fatalf("well-formed PRIVATE KEY PEM = (%+v, %v), want ([], nil)", got, err)
	}
	// Invalid base64 inside a CERTIFICATE block must return ErrX509ParseFailed.
	if _, err := TeamsFromPEM([]byte("-----BEGIN CERTIFICATE-----\n@@@\n-----END CERTIFICATE-----\n")); err == nil || !strings.Contains(err.Error(), "Failed to parse X509 cert") {
		t.Fatalf("invalid base64 PEM err = %v", err)
	}
	if _, err := TeamsFromPEM([]byte("-----BEGIN CERTIFICATE-----\nAQID\n-----END CERTIFICATE-----\n")); err == nil || !strings.Contains(err.Error(), "Failed to parse X509 cert") {
		t.Fatalf("corrupt DER err = %v", err)
	}

	// Empty Organization and OrganizationalUnit attributes remain distinct from absent.
	certEmptyOrgOU, err := ParsePEMCertificates(makeSyntheticCertPEM(t, pkix.Name{
		CommonName:         "Apple Development: Example (TEAM)",
		Organization:       []string{""},
		OrganizationalUnit: []string{""},
	}))
	if err != nil || len(certEmptyOrgOU) != 1 {
		t.Fatalf("ParsePEMCertificates empty attrs = (%v, %v)", certEmptyOrgOU, err)
	}
	tm, err := TeamFromX509(certEmptyOrgOU[0])
	if err != nil || tm.Name != "" || tm.ID != "" {
		t.Fatalf("empty O/OU should be preserved, got (%+v, %v)", tm, err)
	}

	r1 := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, errors.New("denied")
	}}
	if _, err := FindDevelopmentTeams(r1); err == nil || !strings.Contains(err.Error(), "Failed to run `security` command") {
		t.Fatalf("first command error = %v", err)
	}

	// Failure order: malformed Development: cert fails BEFORE Developer: is queried.
	rOrder := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if len(cmd.Args) == 5 && cmd.Args[4] == "Development:" {
			return util.CommandOutput{Stdout: []byte("-----BEGIN CERTIFICATE-----\nAQID\n-----END CERTIFICATE-----\n")}, nil
		}
		return util.CommandOutput{}, errors.New("second should not run")
	}}
	if _, err := FindDevelopmentTeams(rOrder); err == nil || !strings.Contains(err.Error(), "Failed to parse X509 cert") {
		t.Fatalf("expected parse error before second command, got %v", err)
	}
	if len(rOrder.calls) != 1 {
		t.Fatalf("expected Developer: lookup to be skipped after Development: parse failure, calls=%+v", rOrder.calls)
	}

	// Mismatched PEM tags fail immediately before the second security command.
	rMismatch := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if len(cmd.Args) == 5 && cmd.Args[4] == "Development:" {
			return util.CommandOutput{Stdout: []byte("-----BEGIN OTHER-----\nAAAA\n-----END ELSE-----\n")}, nil
		}
		return util.CommandOutput{}, errors.New("second should not run")
	}}
	if _, err := FindDevelopmentTeams(rMismatch); err == nil || !strings.Contains(err.Error(), "mismatched PEM tags") {
		t.Fatalf("expected mismatched PEM tags error, got %v", err)
	}
	if len(rMismatch.calls) != 1 {
		t.Fatalf("expected Developer: lookup skipped on mismatched PEM tags, calls=%+v", rMismatch.calls)
	}

	call := 0
	r2 := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		call++
		if call == 1 {
			return util.CommandOutput{}, nil
		}
		return util.CommandOutput{}, errors.New("second failed")
	}}
	if _, err := FindDevelopmentTeams(r2); err == nil || !strings.Contains(err.Error(), "second failed") {
		t.Fatalf("second command error = %v", err)
	}
}
