// SPDX-License-Identifier: MIT
//
// Translated from minisign-verify 0.3.2, src/lib.rs and src/base64.rs.

// Package minisignverify translates minisign-verify 0.3.2: it accepts what that crate accepts and refuses the
// rest with the same errors. pkg/minisign and pkg/plugin/updater read keys and signatures more loosely, so the
// port of the updater does not use them.
//
// The verification of a stream is not here, as the updater holds the whole package in memory.
package minisignverify

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"strings"
)

var (
	ErrInvalidEncoding      = errors.New("Invalid encoding in minisign data")
	ErrInvalidSignature     = errors.New("The signature verification failed")
	ErrUnexpectedAlgorithm  = errors.New("Unexpected signature algorithm")
	ErrUnexpectedKeyID      = errors.New("The signature was created with a different key than the one provided")
	ErrUnsupportedAlgorithm = errors.New("This signature algorithm is not supported by this implementation")
)

const (
	sigAlg          = "Ed"
	sigAlgPrehashed = "ED"
	sigAlgSLHDSA    = "SL"
	slhDSAContext   = "minisign"

	trustedCommentPrefix = "trusted comment: "
)

// PublicKey is PublicKey.
type PublicKey struct {
	UntrustedComment   string
	signatureAlgorithm string
	keyID              [8]byte
	key                [32]byte
}

// Signature is Signature.
type Signature struct {
	UntrustedComment string
	// TrustedComment is covered by the signature: read it only after Verify.
	TrustedComment string

	keyID           [8]byte
	algorithm       string
	signature       []byte
	globalSignature []byte // Ed25519 only
}

// lines is str::lines.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	out := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, line := range out {
		if i < len(out)-1 || strings.HasSuffix(s, "\n") {
			out[i] = strings.TrimSuffix(line, "\r")
		}
	}
	return out
}

// DecodeSignature is Signature::decode.
func DecodeSignature(text string) (*Signature, error) {
	l := lines(text)
	if len(l) < 2 {
		return nil, ErrInvalidEncoding
	}
	bin, err := decodeBase64(l[1])
	if err != nil {
		return nil, err
	}
	if len(bin) < 10 || len(bin) > 10+slhDSASignatureBytes {
		return nil, ErrInvalidEncoding
	}
	s := &Signature{UntrustedComment: l[0], algorithm: string(bin[:2]), keyID: [8]byte(bin[2:10]), signature: bin[10:]}
	size := ed25519.SignatureSize
	switch s.algorithm {
	case sigAlg, sigAlgPrehashed:
	case sigAlgSLHDSA:
		size = slhDSASignatureBytes
	default:
		return nil, ErrUnsupportedAlgorithm
	}
	if len(s.signature) != size || len(l) < 3 || !strings.HasPrefix(l[2], trustedCommentPrefix) {
		return nil, ErrInvalidEncoding
	}
	s.TrustedComment = l[2][len(trustedCommentPrefix):]
	if s.algorithm == sigAlgSLHDSA {
		return s, nil
	}
	if len(l) < 4 {
		return nil, ErrInvalidEncoding
	}
	if s.globalSignature, err = decodeBase64(l[3]); err != nil {
		return nil, err
	}
	if len(s.globalSignature) != ed25519.SignatureSize {
		return nil, ErrInvalidEncoding
	}
	return s, nil
}

// PublicKeyFromBase64 is PublicKey::from_base64.
func PublicKeyFromBase64(text string) (*PublicKey, error) {
	bin, err := decodeBase64(text)
	if err != nil {
		return nil, err
	}
	if len(bin) != 42 {
		return nil, ErrInvalidEncoding
	}
	k := &PublicKey{signatureAlgorithm: string(bin[:2]), keyID: [8]byte(bin[2:10]), key: [32]byte(bin[10:])}
	switch k.signatureAlgorithm {
	case sigAlg, sigAlgPrehashed, sigAlgSLHDSA:
		return k, nil
	}
	return nil, ErrUnsupportedAlgorithm
}

// DecodePublicKey is PublicKey::decode.
func DecodePublicKey(text string) (*PublicKey, error) {
	l := lines(text)
	if len(l) < 2 {
		return nil, ErrInvalidEncoding
	}
	k, err := PublicKeyFromBase64(l[1])
	if err != nil {
		return nil, err
	}
	k.UntrustedComment = l[0]
	return k, nil
}

// Verify is PublicKey::verify.
func (k *PublicKey) Verify(data []byte, s *Signature, allowLegacy bool) error {
	if (k.signatureAlgorithm == sigAlgSLHDSA) != (s.algorithm == sigAlgSLHDSA) {
		return ErrUnexpectedAlgorithm
	}
	if k.keyID != s.keyID {
		return ErrUnexpectedKeyID
	}
	switch s.algorithm {
	case sigAlgSLHDSA:
		digest := sha256.Sum256(data)
		if !verifySLHDSA(k.key[:], append(digest[:], s.TrustedComment...), []byte(slhDSAContext), s.signature) {
			return ErrInvalidSignature
		}
		return nil
	case sigAlgPrehashed:
		digest := blake2b512(data)
		data = digest[:]
	default:
		if !allowLegacy {
			return ErrUnexpectedAlgorithm
		}
	}
	if !k.verifyEd25519(data, s.signature) ||
		!k.verifyEd25519(append(bytes.Clone(s.signature), s.TrustedComment...), s.globalSignature) {
		return ErrInvalidSignature
	}
	return nil
}

// verifyEd25519 is crypto::ed25519::verify. Both it and crypto/ed25519 refuse an S that is not reduced and
// compare the encoding of R without a cofactor. The crate refuses two weak keys on top of that: the identity,
// with either sign, and the one that is all zeros.
func (k *PublicKey) verifyEd25519(message, signature []byte) bool {
	identity := k.key
	identity[31] &= 0x7f
	if identity == [32]byte{1} || k.key == [32]byte{} {
		return false
	}
	return ed25519.Verify(k.key[:], message, signature)
}

func base64Digit(c byte) (uint16, bool) {
	switch {
	case c >= 'A' && c <= 'Z':
		return uint16(c - 'A'), true
	case c >= 'a' && c <= 'z':
		return uint16(c-'a') + 26, true
	case c >= '0' && c <= '9':
		return uint16(c-'0') + 52, true
	case c == '+':
		return 62, true
	case c == '/':
		return 63, true
	}
	return 0, false
}

// decodeBase64 is Base64Impl::decode: padding is required, and bits that are left over must be zero.
// encoding/base64 would skip line endings.
func decodeBase64(text string) ([]byte, error) {
	var out []byte
	var acc uint16
	bits, end := 0, len(text)
	for i := 0; i < len(text); i++ {
		d, ok := base64Digit(text[i])
		if !ok {
			end = i
			break
		}
		acc = acc<<6 + d
		if bits += 6; bits >= 8 {
			bits -= 8
			out = append(out, byte(acc>>bits))
		}
	}
	if bits > 4 || acc&(1<<bits-1) != 0 || text[end:] != strings.Repeat("=", bits/2) {
		return nil, ErrInvalidEncoding
	}
	return out, nil
}
