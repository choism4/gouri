// Package minisign creates and checks minisign keys and signatures in the exact encodings
// the Tauri CLI (`tauri signer`) and tauri-plugin-updater use: rust-minisign key boxes,
// prehashed Ed25519 signatures ("ED") whose trusted comment is covered by the global
// signature, and the base64 wrapping Tauri applies to whole key and signature files.
package minisign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	untrustedPrefix = "untrusted comment: "
	trustedPrefix   = "trusted comment: "

	// DefaultUntrustedComment is the untrusted comment the Tauri CLI writes into signatures.
	DefaultUntrustedComment = "signature from tauri secret key"
	secretKeyComment        = "rsign encrypted secret key"

	keyNumLen = 8
	// Defaults of rust-minisign (OPSLIMIT, MEMLIMIT) used for newly generated keys.
	defaultOpsLimit = 1048576
	defaultMemLimit = 33554432
)

var (
	sigAlgEd       = [2]byte{'E', 'd'} // legacy: signs the data itself
	sigAlgPrehash  = [2]byte{'E', 'D'} // signs BLAKE2b-512(data)
	kdfAlgScrypt   = [2]byte{'S', 'c'}
	kdfAlgNone     = [2]byte{0, 0}
	chkAlgBlake2b  = [2]byte{'B', '2'}
	errBadPassword = errors.New("minisign: wrong password for the secret key (checksum mismatch)")
)

// PublicKey is a minisign Ed25519 public key with its 8-byte key number.
type PublicKey struct {
	KeyNum [keyNumLen]byte
	Key    ed25519.PublicKey
}

// SecretKey is a decrypted minisign secret key.
type SecretKey struct {
	KeyNum [keyNumLen]byte
	Key    ed25519.PrivateKey
}

// Public returns the public half of sk.
func (sk *SecretKey) Public() *PublicKey {
	return &PublicKey{KeyNum: sk.KeyNum, Key: sk.Key.Public().(ed25519.PublicKey)}
}

// KeyID renders the key number the way minisign prints it ("%X" of the little-endian u64).
func (pk *PublicKey) KeyID() string {
	return fmt.Sprintf("%X", binary.LittleEndian.Uint64(pk.KeyNum[:]))
}

// GenerateKeyPair creates a key pair whose secret key is encrypted with password (an empty
// password still encrypts, as `tauri signer generate` does since minisign 0.7.7).
func GenerateKeyPair(password string) (*PublicKey, *SecretKey, []byte, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	sk := &SecretKey{Key: priv}
	if _, err := rand.Read(sk.KeyNum[:]); err != nil {
		return nil, nil, nil, err
	}
	box, err := sk.encryptedBox(password, defaultOpsLimit, defaultMemLimit)
	if err != nil {
		return nil, nil, nil, err
	}
	return &PublicKey{KeyNum: sk.KeyNum, Key: pub}, sk, box, nil
}

// PublicKeyBox renders the minisign public key file ("untrusted comment: minisign public
// key: <ID>" plus the base64 key line).
func (pk *PublicKey) PublicKeyBox() []byte {
	raw := make([]byte, 0, 2+keyNumLen+ed25519.PublicKeySize)
	raw = append(raw, sigAlgEd[:]...)
	raw = append(raw, pk.KeyNum[:]...)
	raw = append(raw, pk.Key...)
	return []byte(untrustedPrefix + "minisign public key: " + pk.KeyID() + "\n" + base64.StdEncoding.EncodeToString(raw) + "\n")
}

// TauriString returns the public key as Tauri stores it in plugins.updater.pubkey: the
// whole key box, base64 encoded.
func (pk *PublicKey) TauriString() string {
	return base64.StdEncoding.EncodeToString(pk.PublicKeyBox())
}

func (sk *SecretKey) checksum() []byte {
	h := newBlake2b(32)
	h.Write(sigAlgEd[:])
	h.Write(sk.KeyNum[:])
	h.Write(sk.Key)
	return h.Sum()
}

// encryptedBox renders the rust-minisign secret key box encrypted with password.
func (sk *SecretKey) encryptedBox(password string, opsLimit, memLimit uint64) ([]byte, error) {
	var salt [32]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return nil, err
	}
	plain := make([]byte, 0, keyNumLen+ed25519.PrivateKeySize+32)
	plain = append(plain, sk.KeyNum[:]...)
	plain = append(plain, sk.Key...)
	plain = append(plain, sk.checksum()...)
	logN, r, p := scryptParamsFromLimits(opsLimit, memLimit)
	stream, err := scrypt([]byte(password), salt[:], logN, r, p, len(plain))
	if err != nil {
		return nil, err
	}
	for i := range plain {
		plain[i] ^= stream[i]
	}
	raw := make([]byte, 0, 6+32+16+len(plain))
	raw = append(raw, sigAlgEd[:]...)
	raw = append(raw, kdfAlgScrypt[:]...)
	raw = append(raw, chkAlgBlake2b[:]...)
	raw = append(raw, salt[:]...)
	raw = binary.LittleEndian.AppendUint64(raw, opsLimit)
	raw = binary.LittleEndian.AppendUint64(raw, memLimit)
	raw = append(raw, plain...)
	return []byte(untrustedPrefix + secretKeyComment + "\n" + base64.StdEncoding.EncodeToString(raw) + "\n"), nil
}

// ParseSecretKeyBox decrypts a minisign secret key box with password.
func ParseSecretKeyBox(box []byte, password string) (*SecretKey, error) {
	lines := nonEmptyLines(string(box))
	if len(lines) < 2 || !strings.HasPrefix(lines[0], untrustedPrefix) {
		return nil, errors.New("minisign: not a secret key box (missing untrusted comment line)")
	}
	raw, err := base64.StdEncoding.DecodeString(lines[1])
	if err != nil {
		return nil, fmt.Errorf("minisign: secret key: %w", err)
	}
	const want = 2 + 2 + 2 + 32 + 8 + 8 + keyNumLen + ed25519.PrivateKeySize + 32
	if len(raw) != want {
		return nil, fmt.Errorf("minisign: secret key is %d bytes, want %d", len(raw), want)
	}
	if !bytes.Equal(raw[0:2], sigAlgEd[:]) {
		return nil, fmt.Errorf("minisign: unsupported secret key algorithm %q", raw[0:2])
	}
	if !bytes.Equal(raw[4:6], chkAlgBlake2b[:]) {
		return nil, fmt.Errorf("minisign: unsupported secret key checksum algorithm %q", raw[4:6])
	}
	salt := raw[6:38]
	opsLimit := binary.LittleEndian.Uint64(raw[38:46])
	memLimit := binary.LittleEndian.Uint64(raw[46:54])
	keynumSK := append([]byte(nil), raw[54:]...)
	switch {
	case bytes.Equal(raw[2:4], kdfAlgScrypt[:]):
		logN, r, p := scryptParamsFromLimits(opsLimit, memLimit)
		if logN > 24 || uint64(r)*uint64(p) > 1024 {
			return nil, fmt.Errorf("minisign: refusing scrypt parameters N=2^%d r=%d p=%d", logN, r, p)
		}
		stream, err := scrypt([]byte(password), salt, logN, r, p, len(keynumSK))
		if err != nil {
			return nil, err
		}
		for i := range keynumSK {
			keynumSK[i] ^= stream[i]
		}
	case bytes.Equal(raw[2:4], kdfAlgNone[:]):
	default:
		return nil, fmt.Errorf("minisign: unsupported key derivation algorithm %q", raw[2:4])
	}
	sk := &SecretKey{Key: ed25519.PrivateKey(append([]byte(nil), keynumSK[keyNumLen:keyNumLen+ed25519.PrivateKeySize]...))}
	copy(sk.KeyNum[:], keynumSK[:keyNumLen])
	if subtle.ConstantTimeCompare(sk.checksum(), keynumSK[keyNumLen+ed25519.PrivateKeySize:]) != 1 {
		return nil, errBadPassword
	}
	return sk, nil
}

// ParseTauriSecretKey decodes a secret key the way the Tauri CLI reads
// TAURI_SIGNING_PRIVATE_KEY: base64 of the key box. A raw key box is accepted too.
func ParseTauriSecretKey(encoded, password string) (*SecretKey, error) {
	box, err := decodeTauriBox(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode secret key: %w", err)
	}
	return ParseSecretKeyBox(box, password)
}

// ParsePublicKeyBox parses a minisign public key box.
func ParsePublicKeyBox(box []byte) (*PublicKey, error) {
	lines := nonEmptyLines(string(box))
	if len(lines) == 0 {
		return nil, errors.New("minisign: empty public key")
	}
	line := lines[0]
	if strings.HasPrefix(line, untrustedPrefix) {
		if len(lines) < 2 {
			return nil, errors.New("minisign: public key box has no key line")
		}
		line = lines[1]
	}
	raw, err := base64.StdEncoding.DecodeString(line)
	if err != nil {
		return nil, fmt.Errorf("minisign: public key: %w", err)
	}
	if len(raw) != 2+keyNumLen+ed25519.PublicKeySize || !bytes.Equal(raw[:2], sigAlgEd[:]) {
		return nil, errors.New("minisign: malformed public key")
	}
	pk := &PublicKey{Key: ed25519.PublicKey(append([]byte(nil), raw[2+keyNumLen:]...))}
	copy(pk.KeyNum[:], raw[2:2+keyNumLen])
	return pk, nil
}

// ParseTauriPublicKey decodes plugins.updater.pubkey (base64 of the key box); a raw key box
// or bare key line is accepted too.
func ParseTauriPublicKey(encoded string) (*PublicKey, error) {
	box, err := decodeTauriBox(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	return ParsePublicKeyBox(box)
}

// decodeTauriBox undoes Tauri's base64 wrapping of a key or signature box.
func decodeTauriBox(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, untrustedPrefix) {
		return []byte(s), nil
	}
	return base64.StdEncoding.DecodeString(s)
}

// Signature is a parsed minisign signature box.
type Signature struct {
	UntrustedComment string
	Algorithm        [2]byte
	KeyNum           [keyNumLen]byte
	Sig              []byte
	TrustedComment   string
	GlobalSig        []byte
}

// Sign signs the data read from r with a prehashed ("ED") signature, as rust-minisign's
// sign() does, and covers trustedComment with the global signature.
func Sign(sk *SecretKey, r io.Reader, trustedComment, untrustedComment string) (*Signature, error) {
	if strings.ContainsAny(trustedComment, "\r\n") || strings.ContainsAny(untrustedComment, "\r\n") {
		return nil, errors.New("minisign: comments must be a single line")
	}
	h := newBlake2b(64)
	if _, err := io.Copy(h, r); err != nil {
		return nil, err
	}
	sig := ed25519.Sign(sk.Key, h.Sum())
	global := ed25519.Sign(sk.Key, append(append([]byte(nil), sig...), trustedComment...))
	return &Signature{
		UntrustedComment: untrustedComment,
		Algorithm:        sigAlgPrehash,
		KeyNum:           sk.KeyNum,
		Sig:              sig,
		TrustedComment:   trustedComment,
		GlobalSig:        global,
	}, nil
}

// Box renders the signature file as rust-minisign's SignatureBox::to_string does.
func (s *Signature) Box() []byte {
	raw := make([]byte, 0, 2+keyNumLen+len(s.Sig))
	raw = append(raw, s.Algorithm[:]...)
	raw = append(raw, s.KeyNum[:]...)
	raw = append(raw, s.Sig...)
	var b strings.Builder
	b.WriteString(untrustedPrefix + s.UntrustedComment + "\n")
	b.WriteString(base64.StdEncoding.EncodeToString(raw) + "\n")
	b.WriteString(trustedPrefix + s.TrustedComment + "\n")
	b.WriteString(base64.StdEncoding.EncodeToString(s.GlobalSig) + "\n")
	return []byte(b.String())
}

// TauriString returns the content of a Tauri `.sig` file and of the `signature` field in an
// updater manifest: the signature box, base64 encoded on one line.
func (s *Signature) TauriString() string {
	return base64.StdEncoding.EncodeToString(s.Box())
}

// ParseSignatureBox parses a minisign signature box.
func ParseSignatureBox(box []byte) (*Signature, error) {
	lines := nonEmptyLines(string(box))
	if len(lines) != 4 || !strings.HasPrefix(lines[0], untrustedPrefix) || !strings.HasPrefix(lines[2], trustedPrefix) {
		return nil, errors.New("minisign: malformed signature box")
	}
	raw, err := base64.StdEncoding.DecodeString(lines[1])
	if err != nil || len(raw) != 2+keyNumLen+ed25519.SignatureSize {
		return nil, errors.New("minisign: malformed signature line")
	}
	global, err := base64.StdEncoding.DecodeString(lines[3])
	if err != nil || len(global) != ed25519.SignatureSize {
		return nil, errors.New("minisign: malformed global signature")
	}
	s := &Signature{
		UntrustedComment: strings.TrimPrefix(lines[0], untrustedPrefix),
		Sig:              raw[2+keyNumLen:],
		TrustedComment:   strings.TrimPrefix(lines[2], trustedPrefix),
		GlobalSig:        global,
	}
	copy(s.Algorithm[:], raw[:2])
	copy(s.KeyNum[:], raw[2:2+keyNumLen])
	return s, nil
}

// ParseTauriSignature decodes a Tauri `.sig` file / manifest signature (base64 of the box).
func ParseTauriSignature(encoded string) (*Signature, error) {
	box, err := decodeTauriBox(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode signature: %w", err)
	}
	return ParseSignatureBox(box)
}

// Verify checks sig over the data in r and the trusted comment, like minisign-verify's
// PublicKey::verify with legacy signatures allowed.
func (pk *PublicKey) Verify(r io.Reader, sig *Signature) error {
	if sig.KeyNum != pk.KeyNum {
		return fmt.Errorf("minisign: signature key ID %X does not match public key %s",
			binary.LittleEndian.Uint64(sig.KeyNum[:]), pk.KeyID())
	}
	var msg []byte
	switch sig.Algorithm {
	case sigAlgPrehash:
		h := newBlake2b(64)
		if _, err := io.Copy(h, r); err != nil {
			return err
		}
		msg = h.Sum()
	case sigAlgEd:
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		msg = data
	default:
		return fmt.Errorf("minisign: unsupported signature algorithm %q", sig.Algorithm[:])
	}
	if !ed25519.Verify(pk.Key, msg, sig.Sig) {
		return errors.New("minisign: signature verification failed")
	}
	if !ed25519.Verify(pk.Key, append(append([]byte(nil), sig.Sig...), sig.TrustedComment...), sig.GlobalSig) {
		return errors.New("minisign: trusted comment verification failed")
	}
	return nil
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
