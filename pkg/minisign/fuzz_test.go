package minisign

import "testing"

func FuzzParsePublicKeyAndSignature(f *testing.F) {
	f.Add([]byte("untrusted comment: minisign public key\nRWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3\n"))
	f.Add([]byte("not a valid key"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParsePublicKeyBox(data)
		_, _ = ParseTauriPublicKey(string(data))
		_, _ = ParseSignatureBox(data)
		_, _ = ParseTauriSignature(string(data))
	})
}
