// SPDX-License-Identifier: MIT
//
// The tests and their vectors are those of minisign-verify 0.3.2, src/lib.rs and src/crypto/slh_dsa.rs.

package minisignverify

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/minisign"
)

//go:embed testdata/slh-dsa-sha2-128s.minisig
var slhDSASig string

//go:embed testdata/acvp-sigver.txt
var acvpCases string

const (
	slhDSAKey  = "U0wBI0VniavN7yAhIiMkJSYnKCkqKywtLi+ZDOYph5KxKIRqjko6aJVM"
	ed25519Key = "RWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3"
	legacySig  = "untrusted comment: signature from minisign secret key\n" +
		"RWQf6LRCGA9i59SLOFxz6NxvASXDJeRtuZykwQepbDEGt87ig1BNpWaVWuNrm73YiIiJbq71Wi+dP9eKL8OC351vwIasSSbXxwA=\n" +
		"trusted comment: timestamp:1555779966\tfile:test\n" +
		"QtKMXWyYcwdpZAlPF7tE2ENJkRd1ujvKjlj1m9RtHTBnZPa5WKU5uWRs5GoP5M/VqE81QFuMKI5k/SfNQUaOAA=="
	prehashedSig = "untrusted comment: signature from minisign secret key\n" +
		"RUQf6LRCGA9i559r3g7V1qNyJDApGip8MfqcadIgT9CuhV3EMhHoN1mGTkUidF/z7SrlQgXdy8ofjb7bNJJylDOocrCo8KLzZwo=\n" +
		"trusted comment: timestamp:1556193335\tfile:test\n" +
		"y/rUw2y8/hOUYjZU71eHp/Wo1KZ40fGy2VJEDl34XMJM+TX48Ss/17u3IvIfbVR1FkZZSNCisQbuQY+bHwhEBg=="
)

func verify(t *testing.T, key, data, sig string, allowLegacy bool) error {
	t.Helper()
	k, err := PublicKeyFromBase64(key)
	if err != nil {
		t.Fatal(err)
	}
	s, err := DecodeSignature(sig)
	if err != nil {
		t.Fatal(err)
	}
	return k.Verify([]byte(data), s, allowLegacy)
}

func TestVerify(t *testing.T) {
	for _, tc := range []struct {
		name, key, data, sig string
		allowLegacy          bool
		want                 error
	}{
		{"legacy", ed25519Key, "test", legacySig, true, nil},
		{"legacy, other data", ed25519Key, "Test", legacySig, true, ErrInvalidSignature},
		{"legacy is not allowed", ed25519Key, "test", legacySig, false, ErrUnexpectedAlgorithm},
		{"prehashed", ed25519Key, "test", prehashedSig, false, nil},
		{"prehashed, other data", ed25519Key, "Test", prehashedSig, true, ErrInvalidSignature},
		{"prehashed, other comment", ed25519Key, "test", strings.Replace(prehashedSig, "file:test", "file:Test", 1), true, ErrInvalidSignature},
		{"SLH-DSA", slhDSAKey, "test", slhDSASig, false, nil},
		{"SLH-DSA with \\r\\n", slhDSAKey, "test", strings.ReplaceAll(slhDSASig, "\n", "\r\n"), true, nil},
		{"SLH-DSA with more lines", slhDSAKey, "test", slhDSASig + "extra line\nanother one\n", true, nil},
		{"SLH-DSA, other data", slhDSAKey, "Test", slhDSASig, true, ErrInvalidSignature},
		{"SLH-DSA, other comment", slhDSAKey, "test", strings.Replace(slhDSASig, "file:test", "file:Test", 1), true, ErrInvalidSignature},
		{"key of the other algorithm", slhDSAKey, "test", prehashedSig, true, ErrUnexpectedAlgorithm},
		{"signature of the other algorithm", ed25519Key, "test", slhDSASig, true, ErrUnexpectedAlgorithm},
	} {
		if err := verify(t, tc.key, tc.data, tc.sig, tc.allowLegacy); err != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}

	k, err := DecodePublicKey("untrusted comment: minisign public key E7620F1842B4E81F\n" + ed25519Key)
	if err != nil || k.UntrustedComment != "untrusted comment: minisign public key E7620F1842B4E81F" {
		t.Fatalf("key %+v, %v", k, err)
	}
	s, err := DecodeSignature(legacySig)
	if err != nil || s.UntrustedComment != "untrusted comment: signature from minisign secret key" || s.TrustedComment != "timestamp:1555779966\tfile:test" {
		t.Fatalf("signature %+v, %v", s, err)
	}
	k.keyID[0]++
	if err := k.Verify([]byte("test"), s, true); err != ErrUnexpectedKeyID {
		t.Errorf("another key ID: %v", err)
	}
}

// TestWeakKeys has signatures that hold for every message as far as the equation of Ed25519 is concerned.
func TestWeakKeys(t *testing.T) {
	identity := [32]byte{1}
	sig := append(identity[:], make([]byte, 32)...) // R is the identity and S is zero
	if !ed25519.Verify(identity[:], []byte("anything"), sig) {
		t.Fatal("crypto/ed25519 refuses the identity by itself now")
	}
	negative := identity
	negative[31] = 0x80
	for _, key := range [][32]byte{identity, negative, {}} {
		if (&PublicKey{key: key}).verifyEd25519([]byte("anything"), sig) {
			t.Errorf("a key %x verifies", key)
		}
	}
}

func TestMalformed(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	bin := func(line string) []byte {
		data, err := base64.StdEncoding.DecodeString(line)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	key := bin(ed25519Key)
	copy(key, "XX")
	if _, err := PublicKeyFromBase64(b64(key)); err != ErrUnsupportedAlgorithm {
		t.Errorf("a key of an unknown algorithm: %v", err)
	}
	for _, text := range []string{"", "untrusted comment: only", "comment\nRW", "comment\n" + b64(key[:41])} {
		if _, err := DecodePublicKey(text); err != ErrInvalidEncoding {
			t.Errorf("key %q: %v", text, err)
		}
	}

	ed, slh := strings.Split(prehashedSig, "\n"), strings.Split(slhDSASig, "\n")
	edBin, slhBin := bin(ed[1]), bin(slh[1])
	for _, file := range [][]string{ed, slh} {
		data := bin(file[1])
		copy(data, "XX")
		if _, err := DecodeSignature(strings.Join([]string{file[0], b64(data), file[2], "AA=="}, "\n")); err != ErrUnsupportedAlgorithm {
			t.Errorf("a signature of an unknown algorithm: %v", err)
		}
	}
	for i, l := range [][]string{
		{},
		{ed[0]},
		{ed[0], b64(edBin[:9]), ed[2], ed[3]},
		{ed[0], b64(edBin[:73]), ed[2], ed[3]},
		{ed[0], b64(append(edBin, 0)), ed[2], ed[3]},
		{slh[0], b64(slhBin[:len(slhBin)-1]), slh[2]},
		{slh[0], b64(append(slhBin, 0)), slh[2]},
		ed[:3],
		{ed[0], ed[1], ed[2], b64(make([]byte, 63))},
		{ed[0], ed[1], ed[2], b64(make([]byte, 65))},
		slh[:2],
		{slh[0], slh[1], "timestamp:1770197043"},
		{ed[0], strings.TrimSuffix(ed[1], "="), ed[2], ed[3]},
		{ed[0], " " + ed[1], ed[2], ed[3]},
	} {
		if _, err := DecodeSignature(strings.Join(l, "\n")); err != ErrInvalidEncoding {
			t.Errorf("signature %d: %v", i, err)
		}
	}
	for line, want := range map[string]string{trustedCommentPrefix: "", trustedCommentPrefix + " \tspaces and tabs\t ": " \tspaces and tabs\t "} {
		if s, err := DecodeSignature(strings.Join([]string{slh[0], slh[1], line}, "\n")); err != nil || s.TrustedComment != want {
			t.Errorf("%q: %+v, %v", line, s, err)
		}
	}
	for text, want := range map[string]string{"AA==": "\x00", "": "", "AAAA": "\x00\x00\x00"} {
		if got, err := decodeBase64(text); err != nil || string(got) != want {
			t.Errorf("%q = %q, %v", text, got, err)
		}
	}
	for _, text := range []string{"AA", "AAA", "AA=", "AA===", "A", "AB==", "AA==A", "AA\n=="} {
		if _, err := decodeBase64(text); !errors.Is(err, ErrInvalidEncoding) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestSLHDSAVectors(t *testing.T) {
	cases := 0
	for _, line := range strings.Split(strings.TrimSpace(acvpCases), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		cases++
		f := strings.Split(line, " ")
		field := func(i int) []byte {
			data, err := hex.DecodeString(strings.TrimPrefix(f[i], "-"))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		pk, msg, ctx, sig := field(2), field(3), field(4), field(5)
		if got := verifySLHDSA(pk, msg, ctx, sig); got != (f[1] == "1") {
			t.Errorf("tcId %s: %v", f[0], got)
		}
		if f[0] != "258" {
			continue
		}
		flipped := func(b []byte, i int) []byte { b = bytes.Clone(b); b[i] ^= 1; return b }
		if verifySLHDSA(pk, flipped(msg, 0), ctx, sig) || verifySLHDSA(pk, msg, nil, sig) || verifySLHDSA(flipped(pk, 31), msg, ctx, sig) ||
			verifySLHDSA(pk, msg, ctx, sig[1:]) || verifySLHDSA(pk, msg, ctx, append(bytes.Clone(sig), 0)) ||
			verifySLHDSA(pk, msg[256:], append(bytes.Clone(ctx), msg[:256]...), sig) {
			t.Error("verified with something changed")
		}
		for _, i := range []int{0, slhN, 2 * slhN, htSigOffset, slhDSASignatureBytes - 1} {
			if verifySLHDSA(pk, msg, ctx, flipped(sig, i)) {
				t.Errorf("verified with byte %d of the signature changed", i)
			}
		}
	}
	if cases != 3 {
		t.Errorf("%d cases", cases)
	}
}

// TestSignedByOurCLI checks payloads around the block size of BLAKE2b, with what gouri signs updates with.
func TestSignedByOurCLI(t *testing.T) {
	pub, secret, _, err := minisign.GenerateKeyPair("")
	if err != nil {
		t.Fatal(err)
	}
	text := func(s string) string {
		data, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	key, err := DecodePublicKey(text(pub.TauriString()))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 1, 127, 128, 129, 256, 1000} {
		data := make([]byte, n)
		_, _ = rand.Read(data)
		signed, err := minisign.Sign(secret, bytes.NewReader(data), "timestamp:1\tversion:2.0.0", "")
		if err != nil {
			t.Fatal(err)
		}
		s, err := DecodeSignature(text(signed.TauriString()))
		if err != nil {
			t.Fatal(err)
		}
		if err := key.Verify(data, s, false); err != nil {
			t.Errorf("%d bytes: %v", n, err)
		}
		if err := key.Verify(append(data, 0), s, false); err != ErrInvalidSignature {
			t.Errorf("%d bytes and one more: %v", n, err)
		}
	}
}
