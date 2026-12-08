package updater

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// ErrCodeSignatureInvalid indicates a missing, malformed, or cryptographically invalid signature.
	ErrCodeSignatureInvalid = "ERR_SIGNATURE_INVALID"

	minisignPubKeyPacketLen = 2 + 8 + ed25519.PublicKeySize // 42 bytes
	minisignSigPacketLen    = 2 + 8 + ed25519.SignatureSize // 74 bytes

	minisignUntrustedPrefix = "untrusted comment:"
	minisignTrustedPrefix   = "trusted comment:"
)

// MinisignPublicKey holds a parsed Ed25519 minisign public key and its 8-byte key ID.
type MinisignPublicKey struct {
	KeyID     [8]byte
	PublicKey ed25519.PublicKey
}

// KeyIDHex returns the uppercase hex representation of the 8-byte key ID.
func (k MinisignPublicKey) KeyIDHex() string {
	return strings.ToUpper(hex.EncodeToString(k.KeyID[:]))
}

// MinisignSignature holds a parsed Tauri/Minisign signature file or manifest signature entry.
type MinisignSignature struct {
	UntrustedComment string
	Algorithm        [2]byte // "Ed" (legacy Ed25519) or "ED" (BLAKE2b-512 prehashed Ed25519)
	KeyID            [8]byte
	Signature        []byte // 64 bytes
	TrustedComment   string
	GlobalSignature  []byte // 64 bytes
}

// ParseMinisignPublicKey parses a Tauri/Minisign public key from:
//   - raw base64-encoded 42-byte public key packet (e.g. "RW..."),
//   - multiline minisign .pub text ("untrusted comment: ...\nRW..."), or
//   - base64-encoded multiline .pub text (the default format produced by `tauri signer generate`).
func ParseMinisignPublicKey(raw string) (*MinisignPublicKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%s: empty minisign public key", ErrCodeSignatureInvalid)
	}

	// If single-line base64, decode once to check whether it is a raw 42-byte packet
	// or Tauri's base64-wrapped multiline .pub text.
	if !strings.ContainsAny(trimmed, "\r\n") {
		decoded, err := decodeBase64Flexible(trimmed)
		if err != nil {
			return nil, fmt.Errorf("%s: decode minisign public key: %w", ErrCodeSignatureInvalid, err)
		}
		if len(decoded) == minisignPubKeyPacketLen && decoded[0] == 'E' && decoded[1] == 'd' {
			return parseMinisignPubKeyPacket(decoded)
		}
		// Check if decoded bytes represent multiline minisign .pub text.
		asText := strings.TrimSpace(string(decoded))
		if strings.ContainsAny(asText, "\r\n") || strings.HasPrefix(strings.ToLower(asText), minisignUntrustedPrefix) {
			return parseMultilineMinisignPubKey(asText)
		}
		return nil, fmt.Errorf("%s: invalid minisign public key packet length %d", ErrCodeSignatureInvalid, len(decoded))
	}

	return parseMultilineMinisignPubKey(trimmed)
}

func parseMultilineMinisignPubKey(text string) (*MinisignPublicKey, error) {
	lines := splitNonEmptyLines(text)
	if len(lines) == 0 {
		return nil, fmt.Errorf("%s: empty minisign public key", ErrCodeSignatureInvalid)
	}

	var b64Line string
	if len(lines) == 1 {
		b64Line = lines[0]
	} else {
		if !strings.HasPrefix(strings.ToLower(lines[0]), minisignUntrustedPrefix) {
			return nil, fmt.Errorf("%s: expected %q header line in minisign public key", ErrCodeSignatureInvalid, minisignUntrustedPrefix)
		}
		b64Line = lines[1]
	}

	pkt, err := decodeBase64Flexible(strings.TrimSpace(b64Line))
	if err != nil {
		return nil, fmt.Errorf("%s: decode minisign public key line: %w", ErrCodeSignatureInvalid, err)
	}
	return parseMinisignPubKeyPacket(pkt)
}

func parseMinisignPubKeyPacket(pkt []byte) (*MinisignPublicKey, error) {
	if len(pkt) != minisignPubKeyPacketLen {
		return nil, fmt.Errorf("%s: invalid minisign public key length %d, want %d", ErrCodeSignatureInvalid, len(pkt), minisignPubKeyPacketLen)
	}
	if pkt[0] != 'E' || pkt[1] != 'd' {
		return nil, fmt.Errorf("%s: unsupported minisign public key algorithm %q", ErrCodeSignatureInvalid, string(pkt[0:2]))
	}
	pub := &MinisignPublicKey{
		PublicKey: make(ed25519.PublicKey, ed25519.PublicKeySize),
	}
	copy(pub.KeyID[:], pkt[2:10])
	copy(pub.PublicKey, pkt[10:42])
	return pub, nil
}

// ParseMinisignSignature parses a standard 4-line minisign .sig payload or a
// base64-encoded 4-line signature string (as embedded in Tauri update manifests).
func ParseMinisignSignature(raw string) (*MinisignSignature, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%s: empty minisign signature", ErrCodeSignatureInvalid)
	}

	text := trimmed
	if !strings.ContainsAny(trimmed, "\r\n") {
		decoded, err := decodeBase64Flexible(trimmed)
		if err != nil {
			return nil, fmt.Errorf("%s: decode base64 minisign signature: %w", ErrCodeSignatureInvalid, err)
		}
		text = strings.TrimSpace(string(decoded))
	}

	lines := splitSigLines(text)
	if len(lines) < 4 {
		return nil, fmt.Errorf("%s: minisign signature must contain 4 lines, got %d", ErrCodeSignatureInvalid, len(lines))
	}

	if !strings.HasPrefix(strings.ToLower(lines[0]), minisignUntrustedPrefix) {
		return nil, fmt.Errorf("%s: signature line 1 missing %q prefix", ErrCodeSignatureInvalid, minisignUntrustedPrefix)
	}
	untrustedComment := strings.TrimSpace(lines[0][len(minisignUntrustedPrefix):])

	sigPacket, err := decodeBase64Flexible(strings.TrimSpace(lines[1]))
	if err != nil {
		return nil, fmt.Errorf("%s: decode signature packet: %w", ErrCodeSignatureInvalid, err)
	}
	if len(sigPacket) != minisignSigPacketLen {
		return nil, fmt.Errorf("%s: invalid signature packet length %d, want %d", ErrCodeSignatureInvalid, len(sigPacket), minisignSigPacketLen)
	}

	alg := [2]byte{sigPacket[0], sigPacket[1]}
	if alg != [2]byte{'E', 'd'} && alg != [2]byte{'E', 'D'} {
		return nil, fmt.Errorf("%s: unsupported minisign signature algorithm %q", ErrCodeSignatureInvalid, string(alg[:]))
	}

	trustedLine := lines[2]
	if !strings.HasPrefix(trustedLine, minisignTrustedPrefix) {
		return nil, fmt.Errorf("%s: signature line 3 missing %q prefix", ErrCodeSignatureInvalid, minisignTrustedPrefix)
	}
	trustedComment := trustedLine[len(minisignTrustedPrefix):]
	if strings.HasPrefix(trustedComment, " ") || strings.HasPrefix(trustedComment, "\t") {
		trustedComment = trustedComment[1:]
	}

	globalSig, err := decodeBase64Flexible(strings.TrimSpace(lines[3]))
	if err != nil {
		return nil, fmt.Errorf("%s: decode global signature: %w", ErrCodeSignatureInvalid, err)
	}
	if len(globalSig) != ed25519.SignatureSize {
		return nil, fmt.Errorf("%s: invalid global signature length %d, want %d", ErrCodeSignatureInvalid, len(globalSig), ed25519.SignatureSize)
	}

	sig := &MinisignSignature{
		UntrustedComment: untrustedComment,
		Algorithm:        alg,
		Signature:        make([]byte, ed25519.SignatureSize),
		TrustedComment:   trustedComment,
		GlobalSignature:  make([]byte, ed25519.SignatureSize),
	}
	copy(sig.KeyID[:], sigPacket[2:10])
	copy(sig.Signature, sigPacket[10:74])
	copy(sig.GlobalSignature, globalSig)
	return sig, nil
}

// Verify verifies payload against sig using public key k.
// Both legacy Ed25519 ("Ed") and BLAKE2b-512 prehashed ("ED") signatures are supported,
// along with key-ID matching and global trusted-comment signature verification.
func (k *MinisignPublicKey) Verify(payload []byte, sig *MinisignSignature) error {
	if k == nil || len(k.PublicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%s: invalid minisign public key", ErrCodeSignatureInvalid)
	}
	if sig == nil || len(sig.Signature) != ed25519.SignatureSize || len(sig.GlobalSignature) != ed25519.SignatureSize {
		return fmt.Errorf("%s: invalid minisign signature", ErrCodeSignatureInvalid)
	}
	if subtle.ConstantTimeCompare(k.KeyID[:], sig.KeyID[:]) != 1 {
		return fmt.Errorf("%s: key ID mismatch (expected %s, got %s)", ErrCodeSignatureInvalid, k.KeyIDHex(), strings.ToUpper(hex.EncodeToString(sig.KeyID[:])))
	}

	var signedMsg []byte
	switch sig.Algorithm {
	case [2]byte{'E', 'd'}:
		signedMsg = payload
	case [2]byte{'E', 'D'}:
		digest := blake2bSum512(payload)
		signedMsg = digest[:]
	default:
		return fmt.Errorf("%s: unsupported minisign algorithm %q", ErrCodeSignatureInvalid, string(sig.Algorithm[:]))
	}

	if !ed25519.Verify(k.PublicKey, signedMsg, sig.Signature) {
		return fmt.Errorf("%s: payload Ed25519 signature verification failed", ErrCodeSignatureInvalid)
	}

	return k.verifyGlobalSignature(sig)
}

// VerifyFile verifies the file at filePath against sig using public key k.
// Prehashed ("ED") signatures stream the file in constant memory.
func (k *MinisignPublicKey) VerifyFile(filePath string, sig *MinisignSignature) error {
	if k == nil || len(k.PublicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%s: invalid minisign public key", ErrCodeSignatureInvalid)
	}
	if sig == nil || len(sig.Signature) != ed25519.SignatureSize || len(sig.GlobalSignature) != ed25519.SignatureSize {
		return fmt.Errorf("%s: invalid minisign signature", ErrCodeSignatureInvalid)
	}
	if subtle.ConstantTimeCompare(k.KeyID[:], sig.KeyID[:]) != 1 {
		return fmt.Errorf("%s: key ID mismatch (expected %s, got %s)", ErrCodeSignatureInvalid, k.KeyIDHex(), strings.ToUpper(hex.EncodeToString(sig.KeyID[:])))
	}

	switch sig.Algorithm {
	case [2]byte{'E', 'D'}:
		f, err := os.Open(filePath)
		if err != nil {
			return fmt.Errorf("%s: open artifact for signature verification: %w", ErrCodeSignatureInvalid, err)
		}
		defer f.Close()

		h := newBlake2b512()
		if _, err := io.Copy(h, f); err != nil {
			return fmt.Errorf("%s: hash artifact for signature verification: %w", ErrCodeSignatureInvalid, err)
		}
		digest := h.Sum(nil)
		if !ed25519.Verify(k.PublicKey, digest, sig.Signature) {
			return fmt.Errorf("%s: payload Ed25519 signature verification failed", ErrCodeSignatureInvalid)
		}
		return k.verifyGlobalSignature(sig)
	case [2]byte{'E', 'd'}:
		data, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("%s: read artifact for signature verification: %w", ErrCodeSignatureInvalid, err)
		}
		if !ed25519.Verify(k.PublicKey, data, sig.Signature) {
			return fmt.Errorf("%s: payload Ed25519 signature verification failed", ErrCodeSignatureInvalid)
		}
		return k.verifyGlobalSignature(sig)
	default:
		return fmt.Errorf("%s: unsupported minisign algorithm %q", ErrCodeSignatureInvalid, string(sig.Algorithm[:]))
	}
}

func (k *MinisignPublicKey) verifyGlobalSignature(sig *MinisignSignature) error {
	globalMsg := make([]byte, 0, len(sig.Signature)+len(sig.TrustedComment))
	globalMsg = append(globalMsg, sig.Signature...)
	globalMsg = append(globalMsg, sig.TrustedComment...)
	if !ed25519.Verify(k.PublicKey, globalMsg, sig.GlobalSignature) {
		return fmt.Errorf("%s: trusted comment global signature verification failed", ErrCodeSignatureInvalid)
	}
	return nil
}

// VerifyMinisign parses publicKey and signature and verifies payload against them.
func VerifyMinisign(publicKey string, payload []byte, signature string) error {
	pub, err := ParseMinisignPublicKey(publicKey)
	if err != nil {
		return err
	}
	sig, err := ParseMinisignSignature(signature)
	if err != nil {
		return err
	}
	return pub.Verify(payload, sig)
}

// VerifyMinisignFile parses publicKey and signature and verifies the file at filePath against them.
func VerifyMinisignFile(publicKey, filePath, signature string) error {
	pub, err := ParseMinisignPublicKey(publicKey)
	if err != nil {
		return err
	}
	sig, err := ParseMinisignSignature(signature)
	if err != nil {
		return err
	}
	return pub.VerifyFile(filePath, sig)
}

func decodeBase64Flexible(s string) ([]byte, error) {
	cleaned := strings.TrimSpace(s)
	if b, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(cleaned)
}

func splitNonEmptyLines(text string) []string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	raw := strings.Split(normalized, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func splitSigLines(text string) []string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	normalized = strings.TrimRight(normalized, "\n")
	if normalized == "" {
		return nil
	}
	return strings.Split(normalized, "\n")
}
