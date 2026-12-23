// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/teams.rs.
// Pure Go PEM/X.509 parsing (CGO_ENABLED=0). All external commands go through util.RunCommand.

package teams

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var appleDevelopRe = regexp.MustCompile(`Apple Develop\w+: (.*) \(.+\)`)

// GetPEMListCommand mirrors cargo_mobile2::apple::teams::get_pem_list.
func GetPEMListCommand(nameSubstr string) util.Command {
	cmd := util.Cmd(util.AddEnv(nil), "security", "find-certificate", "-p", "-a", "-c", nameSubstr)
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	return cmd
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
// Keeps empty and absent attributes distinct (matching Rust's Option<&str>).
func TeamFromX509(cert *x509.Certificate) (Team, error) {
	if cert == nil {
		return Team{}, &FromX509Error{Kind: ErrCommonNameMissing}
	}
	hasCN := false
	commonName := ""
	for _, atv := range cert.Subject.Names {
		if atv.Type.Equal([]int{2, 5, 4, 3}) { // CN
			if s, ok := atv.Value.(string); ok {
				hasCN = true
				commonName = s
				break
			}
		}
	}
	if !hasCN {
		return Team{}, &FromX509Error{Kind: ErrCommonNameMissing}
	}

	hasOrg := false
	organization := ""
	for _, atv := range cert.Subject.Names {
		if atv.Type.Equal([]int{2, 5, 4, 10}) { // O
			if s, ok := atv.Value.(string); ok {
				hasOrg = true
				organization = s
				break
			}
		}
	}

	var name string
	if hasOrg {
		slog.Debug("found cert with organization", "common_name", commonName, "organization", organization)
		name = organization
	} else {
		slog.Debug("found cert but failed to get organization; falling back to displaying common name", "common_name", commonName)
		if caps := appleDevelopRe.FindStringSubmatch(commonName); caps != nil {
			name = caps[1]
		} else {
			slog.Debug("regex failed to capture nice part of name in cert; falling back to displaying full name", "common_name", commonName)
			name = commonName
		}
	}

	hasOU := false
	id := ""
	for _, atv := range cert.Subject.Names {
		if atv.Type.Equal([]int{2, 5, 4, 11}) { // OU
			if s, ok := atv.Value.(string); ok {
				hasOU = true
				id = s
				break
			}
		}
	}
	if !hasOU {
		return Team{}, &FromX509Error{
			Kind:       ErrOrganizationalUnitMissing,
			CommonName: commonName,
		}
	}

	return Team{Name: name, ID: id}, nil
}

// ParsePEMCertificates parses zero or more PEM-encoded X.509 CERTIFICATE blocks.
// Mirrors pem 3.0.6 src/parser.rs and x509-certificate 0.24.0 certificate.rs:107-125:
//   - matches each `-----BEGIN <tag>-----` with the next `-----END <endtag>-----`
//     and fails immediately on mismatched tags (MismatchedTags)
//   - ignores well-formed non-CERTIFICATE PEM blocks (e.g. OTHER, PRIVATE KEY)
//   - rejects invalid base64 in any parsed PEM block (unlike encoding/pem.Decode)
func ParsePEMCertificates(data []byte) ([]*x509.Certificate, error) {
	const beginPrefix = "-----BEGIN "
	const endPrefix = "-----END "
	const dashes = "-----"

	skipWS := func(b []byte) []byte {
		for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\n' || b[0] == '\r') {
			b = b[1:]
		}
		return b
	}

	var certs []*x509.Certificate
	rest := data
	for len(rest) > 0 {
		start := bytes.Index(rest, []byte(beginPrefix))
		if start < 0 {
			break
		}
		afterBegin := rest[start+len(beginPrefix):]
		labelEnd := bytes.Index(afterBegin, []byte(dashes))
		if labelEnd < 0 {
			break
		}
		beginTag := string(afterBegin[:labelEnd])
		afterHeader := skipWS(afterBegin[labelEnd+len(dashes):])

		endStart := bytes.Index(afterHeader, []byte(endPrefix))
		if endStart < 0 {
			break
		}
		payload := afterHeader[:endStart]
		afterEndPrefix := afterHeader[endStart+len(endPrefix):]
		endTagEnd := bytes.Index(afterEndPrefix, []byte(dashes))
		if endTagEnd < 0 {
			break
		}
		endTag := string(afterEndPrefix[:endTagEnd])
		rest = skipWS(afterEndPrefix[endTagEnd+len(dashes):])

		if beginTag != endTag {
			return nil, fmt.Errorf("mismatched PEM tags: BEGIN %q, END %q", beginTag, endTag)
		}

		// Strip optional RFC 7468 / OpenSSL header section (`\n\n` or `\r\n\r\n`).
		rawBody := payload
		if idx := bytes.Index(payload, []byte("\n\n")); idx >= 0 {
			rawBody = payload[idx+2:]
		} else if idx := bytes.Index(payload, []byte("\r\n\r\n")); idx >= 0 {
			rawBody = payload[idx+4:]
		}

		// Strip ASCII whitespace before base64 decoding (matching pem crate).
		var clean strings.Builder
		clean.Grow(len(rawBody))
		for _, b := range rawBody {
			if b != ' ' && b != '\t' && b != '\r' && b != '\n' {
				clean.WriteByte(b)
			}
		}
		decoded, err := base64.StdEncoding.DecodeString(clean.String())
		if err != nil {
			return nil, fmt.Errorf("invalid base64 in PEM block %q: %w", beginTag, err)
		}
		if beginTag != "CERTIFICATE" {
			// Well-formed non-CERTIFICATE PEM block: ignore.
			continue
		}
		cert, err := x509.ParseCertificate(decoded)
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
	return teamsFromCerts(certs), nil
}

func teamsFromCerts(certs []*x509.Certificate) []Team {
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
	return out
}

// FindDevelopmentTeams mirrors cargo_mobile2::apple::teams::find_development_teams.
// Parses the new ("Development:") certificates before invoking the old ("Developer:")
// command so a parse failure on the first result is not obscured by the second command.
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
	certs, err := ParsePEMCertificates(newOut.Stdout)
	if err != nil {
		return nil, &Error{Kind: ErrX509ParseFailed, Cause: err}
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
	oldCerts, err := ParsePEMCertificates(oldOut.Stdout)
	if err != nil {
		return nil, &Error{Kind: ErrX509ParseFailed, Cause: err}
	}
	certs = append(certs, oldCerts...)
	return teamsFromCerts(certs), nil
}
