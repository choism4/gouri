// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/teams.rs.
// Pure Go PEM/X.509 parsing (CGO_ENABLED=0). All external commands go through util.Runner.

package teams

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"regexp"
	"sort"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var appleDevelopRe = regexp.MustCompile(`Apple Develop\w+: (.*) \(.+\)`)

// GetPEMListCommand mirrors cargo_mobile2::apple::teams::get_pem_list.
func GetPEMListCommand(nameSubstr string) util.Command {
	return util.Command{
		Program: "security",
		Args:    []string{"find-certificate", "-p", "-a", "-c", nameSubstr},
	}
}

// GetPEMListOldNameSchemeCommand mirrors get_pem_list_old_name_scheme.
func GetPEMListOldNameSchemeCommand() util.Command {
	return GetPEMListCommand("Developer:")
}

// GetPEMListNewNameSchemeCommand mirrors get_pem_list_new_name_scheme.
func GetPEMListNewNameSchemeCommand() util.Command {
	return GetPEMListCommand("Development:")
}

// ErrorKind tags Error.
type ErrorKind int

const (
	ErrSecurityCommandFailed ErrorKind = iota
	ErrX509ParseFailed
)

// Error mirrors cargo_mobile2::apple::teams::Error.
type Error struct {
	Kind    ErrorKind
	Command string
	Cause   error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrSecurityCommandFailed:
		return fmt.Sprintf("Failed to run `security` command: %s: %v", e.Command, e.Cause)
	case ErrX509ParseFailed:
		return fmt.Sprintf("Failed to parse X509 cert: %v", e.Cause)
	default:
		return "teams error"
	}
}

func (e *Error) Unwrap() error { return e.Cause }

// FromX509ErrorKind tags FromX509Error.
type FromX509ErrorKind int

const (
	ErrCommonNameMissing FromX509ErrorKind = iota
	ErrOrganizationalUnitMissing
)

// FromX509Error mirrors cargo_mobile2::apple::teams::FromX509Error.
type FromX509Error struct {
	Kind       FromX509ErrorKind
	CommonName string
}

func (e *FromX509Error) Error() string {
	switch e.Kind {
	case ErrCommonNameMissing:
		return "skipping cert, missing common name"
	case ErrOrganizationalUnitMissing:
		return fmt.Sprintf("skipping cert %s: missing Organization Unit", e.CommonName)
	default:
		return "invalid certificate"
	}
}

// Team mirrors cargo_mobile2::apple::teams::Team.
type Team struct {
	Name string
	ID   string
}

// TeamFromX509 mirrors Team::from_x509.
func TeamFromX509(cert *x509.Certificate) (Team, error) {
	if cert == nil || cert.Subject.CommonName == "" {
		return Team{}, &FromX509Error{Kind: ErrCommonNameMissing}
	}
	commonName := cert.Subject.CommonName

	var name string
	if len(cert.Subject.Organization) > 0 && cert.Subject.Organization[0] != "" {
		org := cert.Subject.Organization[0]
		slog.Debug("found cert with organization", "common_name", commonName, "organization", org)
		name = org
	} else {
		slog.Debug("found cert but failed to get organization; falling back to displaying common name", "common_name", commonName)
		if caps := appleDevelopRe.FindStringSubmatch(commonName); caps != nil {
			name = caps[1]
		} else {
			slog.Debug("regex failed to capture nice part of name in cert; falling back to displaying full name", "common_name", commonName)
			name = commonName
		}
	}

	if len(cert.Subject.OrganizationalUnit) == 0 || cert.Subject.OrganizationalUnit[0] == "" {
		return Team{}, &FromX509Error{
			Kind:       ErrOrganizationalUnitMissing,
			CommonName: commonName,
		}
	}
	id := cert.Subject.OrganizationalUnit[0]

	return Team{Name: name, ID: id}, nil
}

// ParsePEMCertificates parses zero or more PEM-encoded X.509 CERTIFICATE blocks.
func ParsePEMCertificates(data []byte) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	rest := data
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("unexpected PEM block type %q", block.Type)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		certs = append(certs, cert)
	}
	return certs, nil
}

// TeamsFromPEM parses PEM certificate blobs and returns sorted, deduplicated Teams.
func TeamsFromPEM(pemBlobs ...[]byte) ([]Team, error) {
	var certs []*x509.Certificate
	for _, blob := range pemBlobs {
		parsed, err := ParsePEMCertificates(blob)
		if err != nil {
			return nil, &Error{Kind: ErrX509ParseFailed, Cause: err}
		}
		certs = append(certs, parsed...)
	}
	seen := make(map[Team]struct{}, len(certs))
	out := make([]Team, 0, len(certs))
	for _, cert := range certs {
		t, err := TeamFromX509(cert)
		if err != nil {
			slog.Error(err.Error())
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// FindDevelopmentTeams mirrors cargo_mobile2::apple::teams::find_development_teams.
// Queries the new ("Development:") and old ("Developer:") certificate name schemes
// in that exact order via runner.
func FindDevelopmentTeams(runner util.Runner) ([]Team, error) {
	newCmd := GetPEMListNewNameSchemeCommand()
	newOut, err := util.RunCommand(runner, newCmd)
	if err != nil {
		return nil, &Error{
			Kind:    ErrSecurityCommandFailed,
			Command: fmt.Sprintf("%s %v", newCmd.Program, newCmd.Args),
			Cause:   err,
		}
	}
	oldCmd := GetPEMListOldNameSchemeCommand()
	oldOut, err := util.RunCommand(runner, oldCmd)
	if err != nil {
		return nil, &Error{
			Kind:    ErrSecurityCommandFailed,
			Command: fmt.Sprintf("%s %v", oldCmd.Program, oldCmd.Args),
			Cause:   err,
		}
	}
	return TeamsFromPEM(newOut.Stdout, oldOut.Stdout)
}
