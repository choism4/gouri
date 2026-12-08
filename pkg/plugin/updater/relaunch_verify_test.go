package updater

import (
	"encoding/base64"
	"testing"
)

// signedFor returns the options that let InstallAndRelaunch verify data: the public
// key and data's minisign signature, as the update manifest carries them.
func signedFor(t *testing.T, data []byte) []SwapOption {
	t.Helper()
	kp := generateTestMinisignKeypair(t, [8]byte{7, 7, 7, 7, 7, 7, 7, 7})
	sig := base64.StdEncoding.EncodeToString([]byte(kp.sign(data, true, "timestamp:1765000000\tfile:update")))
	return []SwapOption{WithMinisignPublicKey(kp.tauriBase64PubKey()), WithMinisignSignature(sig)}
}

// unverifiedCases are the archives InstallAndRelaunch must refuse before any
// installer runs: no key or signature at all, and a signature over other bytes.
func unverifiedCases(t *testing.T, data []byte) map[string][]SwapOption {
	t.Helper()
	other := signedFor(t, append([]byte("tampered "), data...))
	good := signedFor(t, data)
	return map[string][]SwapOption{
		"no signature":       nil,
		"no public key":      {good[1]},
		"tampered artifact":  other,
		"signature mismatch": {good[0], other[1]},
	}
}

// signedWith signs data with kp, recording version in the trusted comment when it is
// not empty, and returns the base64 signature an update manifest carries.
func signedWith(kp testMinisignKeypair, data []byte, version string) string {
	comment := "timestamp:1765000000\tfile:update"
	if version != "" {
		comment += "\tversion:" + version
	}
	return base64.StdEncoding.EncodeToString([]byte(kp.sign(data, true, comment)))
}
