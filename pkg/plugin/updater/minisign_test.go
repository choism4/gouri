package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBlake2b512Vectors(t *testing.T) {
	// Official RFC 7693 / BLAKE2b-512 test vectors.
	cases := []struct {
		input string
		want  string
	}{
		{
			input: "",
			want:  "786a02f742015903c6c6fd852552d272912f4740e15847618a86e217f71f5419d25e1031afee585313896444934eb04b903a685b1448b755d56f701afe9be2ce",
		},
		{
			input: "abc",
			want:  "ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923",
		},
		{
			// 200-byte multi-block input (> 128-byte block size).
			input: strings.Repeat("0123456789", 20),
			want:  "ef02081fd9b0d7fb728731d1d1ba196b8e91d0f0a0f0485927a1ac1989faae3708111b2aaadcb485263be88a7e4cdfa7ca0bd1bcbdf0ab1a032abee544cb4489",
		},
	}

	for _, tc := range cases {
		// One-shot sum
		sum := blake2bSum512([]byte(tc.input))
		got := hex.EncodeToString(sum[:])
		if got != tc.want {
			t.Fatalf("blake2bSum512(len=%d) = %s, want %s", len(tc.input), got, tc.want)
		}

		// Streaming Write in odd chunk sizes must match one-shot sum identically.
		h := newBlake2b512()
		raw := []byte(tc.input)
		for i := 0; i < len(raw); i += 17 {
			end := i + 17
			if end > len(raw) {
				end = len(raw)
			}
			if _, err := h.Write(raw[i:end]); err != nil {
				t.Fatalf("Write() error: %v", err)
			}
		}
		streamed := hex.EncodeToString(h.Sum(nil))
		if streamed != got {
			t.Fatalf("streamed blake2b512 mismatch for len=%d: got %s, want %s", len(raw), streamed, got)
		}
	}
}

type testMinisignKeypair struct {
	keyID [8]byte
	pub   ed25519.PublicKey
	priv  ed25519.PrivateKey
}

func generateTestMinisignKeypair(t *testing.T, keyID [8]byte) testMinisignKeypair {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	return testMinisignKeypair{keyID: keyID, pub: pub, priv: priv}
}

func (kp testMinisignKeypair) rawPubKeyBase64() string {
	pkt := make([]byte, 0, minisignPubKeyPacketLen)
	pkt = append(pkt, 'E', 'd')
	pkt = append(pkt, kp.keyID[:]...)
	pkt = append(pkt, kp.pub...)
	return base64.StdEncoding.EncodeToString(pkt)
}

func (kp testMinisignKeypair) multilinePubKey() string {
	return fmt.Sprintf("untrusted comment: minisign public key %X\n%s\n", kp.keyID, kp.rawPubKeyBase64())
}

func (kp testMinisignKeypair) tauriBase64PubKey() string {
	return base64.StdEncoding.EncodeToString([]byte(kp.multilinePubKey()))
}

func (kp testMinisignKeypair) sign(payload []byte, prehashed bool, trustedComment string) string {
	alg := [2]byte{'E', 'd'}
	msg := payload
	if prehashed {
		alg = [2]byte{'E', 'D'}
		d := blake2bSum512(payload)
		msg = d[:]
	}
	sig := ed25519.Sign(kp.priv, msg)

	sigPkt := make([]byte, 0, minisignSigPacketLen)
	sigPkt = append(sigPkt, alg[:]...)
	sigPkt = append(sigPkt, kp.keyID[:]...)
	sigPkt = append(sigPkt, sig...)

	globalMsg := append(append([]byte(nil), sig...), []byte(trustedComment)...)
	globalSig := ed25519.Sign(kp.priv, globalMsg)

	return fmt.Sprintf(
		"untrusted comment: signature from gouri test key\n%s\ntrusted comment: %s\n%s\n",
		base64.StdEncoding.EncodeToString(sigPkt),
		trustedComment,
		base64.StdEncoding.EncodeToString(globalSig),
	)
}

func TestMinisignVerifyLegacyEdAndPrehashedED(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88})
	otherKP := generateTestMinisignKeypair(t, [8]byte{0x99, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF, 0x00})

	payload := bytes.Repeat([]byte("GOURI-SIGNED-UPDATE-BUNDLE-"), 128)
	trustedComment := "timestamp:1765000000\tfile:app.tar.gz\thashed"

	sigEd := kp.sign(payload, false, "timestamp:1765000000\tfile:app.tar.gz")
	sigED := kp.sign(payload, true, trustedComment)
	sigEDBase64 := base64.StdEncoding.EncodeToString([]byte(sigED))

	// All 3 public key representations must parse and verify both "Ed" and "ED".
	pubFormats := map[string]string{
		"raw_base64":           kp.rawPubKeyBase64(),
		"multiline_pub":        kp.multilinePubKey(),
		"tauri_base64_wrapped": kp.tauriBase64PubKey(),
	}
	for name, pubStr := range pubFormats {
		t.Run("valid_"+name, func(t *testing.T) {
			if err := VerifyMinisign(pubStr, payload, sigEd); err != nil {
				t.Fatalf("VerifyMinisign(Ed) failed: %v", err)
			}
			if err := VerifyMinisign(pubStr, payload, sigED); err != nil {
				t.Fatalf("VerifyMinisign(ED) failed: %v", err)
			}
			if err := VerifyMinisign(pubStr, payload, sigEDBase64); err != nil {
				t.Fatalf("VerifyMinisign(ED base64) failed: %v", err)
			}
		})
	}

	// File verification path (streams BLAKE2b for ED and reads file for Ed).
	tmpFile := t.TempDir() + "/artifact.tar.gz"
	if err := os.WriteFile(tmpFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyMinisignFile(kp.tauriBase64PubKey(), tmpFile, sigEd); err != nil {
		t.Fatalf("VerifyMinisignFile(Ed) failed: %v", err)
	}
	if err := VerifyMinisignFile(kp.tauriBase64PubKey(), tmpFile, sigEDBase64); err != nil {
		t.Fatalf("VerifyMinisignFile(ED) failed: %v", err)
	}

	// Tampered payload must fail with ErrCodeSignatureInvalid.
	tampered := append([]byte(nil), payload...)
	tampered[len(tampered)/2] ^= 0x01
	for label, sig := range map[string]string{"Ed": sigEd, "ED": sigED} {
		err := VerifyMinisign(kp.rawPubKeyBase64(), tampered, sig)
		if err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
			t.Fatalf("tampered payload (%s): got err=%v, want %s", label, err, ErrCodeSignatureInvalid)
		}
	}

	// Wrong key ID must fail with ErrCodeSignatureInvalid.
	if err := VerifyMinisign(otherKP.rawPubKeyBase64(), payload, sigED); err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) || !strings.Contains(err.Error(), "key ID mismatch") {
		t.Fatalf("wrong key ID: got err=%v, want %s with key ID mismatch", err, ErrCodeSignatureInvalid)
	}

	// Tampered trusted comment must fail global signature verification.
	tamperedCommentSig := strings.Replace(sigED, trustedComment, trustedComment+"-evil", 1)
	if err := VerifyMinisign(kp.rawPubKeyBase64(), payload, tamperedCommentSig); err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) || !strings.Contains(err.Error(), "trusted comment") {
		t.Fatalf("tampered trusted comment: got err=%v, want %s with trusted comment failure", err, ErrCodeSignatureInvalid)
	}
}

func TestUpdaterDownloadAndInstallVerifiesMinisignAutomatically(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08})
	goodPayload := bytes.Repeat([]byte("VERIFIED-RELEASE-DATA-"), 256)
	badPayload := append([]byte(nil), goodPayload...)
	badPayload[0] ^= 0xff

	goodSig := base64.StdEncoding.EncodeToString([]byte(kp.sign(goodPayload, true, "file:release.tar.gz")))

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/darwin/aarch64/1.0.0", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{
			Version: "2.0.0",
			Platforms: map[string]PlatformArtifact{
				"darwin-aarch64": {
					URL:       srvURL + "/good.tar.gz",
					Signature: goodSig,
				},
			},
		})
	})
	mux.HandleFunc("/manifest-tampered.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{
			Version:   "2.0.0",
			URL:       srvURL + "/bad.tar.gz",
			Signature: goodSig,
		})
	})
	mux.HandleFunc("/manifest-unsigned.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{
			Version: "2.0.0",
			URL:     srvURL + "/good.tar.gz",
		})
	})
	mux.HandleFunc("/good.tar.gz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(goodPayload)
	})
	mux.HandleFunc("/bad.tar.gz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(badPayload)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	installed := false
	p := New(
		WithConfig(Config{
			CurrentVersion: "1.0.0",
			Target:         "darwin-aarch64",
			PublicKey:      kp.tauriBase64PubKey(),
			Endpoints:      []string{srv.URL + "/releases/{{target}}/{{arch}}/{{current_version}}"},
			DownloadDir:    t.TempDir(),
		}),
		WithInstaller(func(_ context.Context, _ string, info UpdateInfo) error {
			installed = info.Version == "2.0.0"
			return nil
		}),
	)
	defer p.CloseAll()

	// 1. Valid minisign signature succeeds via templated endpoint and Update.DownloadAndInstall.
	upd, err := p.CheckUpdate(context.Background(), CheckOptions{})
	if err != nil || upd == nil {
		t.Fatalf("CheckUpdate() = (%v, %v)", upd, err)
	}
	if err := upd.DownloadAndInstall(context.Background(), nil, nil); err != nil {
		t.Fatalf("Update.DownloadAndInstall() failed: %v", err)
	}
	if !installed {
		t.Fatal("expected installer to run after valid minisign verification")
	}

	// 2. Tampered artifact fails with ErrCodeSignatureInvalid before installer runs.
	installed = false
	badInfo, err := p.Check(context.Background(), CheckOptions{
		Endpoints: []string{srv.URL + "/manifest-tampered.json"},
	})
	if err != nil || badInfo == nil {
		t.Fatalf("Check(tampered) = (%v, %v)", badInfo, err)
	}
	if err := p.DownloadAndInstall(context.Background(), badInfo.RID, nil, nil); err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
		t.Fatalf("tampered DownloadAndInstall() err=%v, want %s", err, ErrCodeSignatureInvalid)
	}
	if installed {
		t.Fatal("installer must not run when minisign verification fails")
	}

	// 3. Missing signature when PublicKey is configured fails with ErrCodeSignatureInvalid.
	unsignedInfo, err := p.Check(context.Background(), CheckOptions{
		Endpoints: []string{srv.URL + "/manifest-unsigned.json"},
	})
	if err != nil || unsignedInfo == nil {
		t.Fatalf("Check(unsigned) = (%v, %v)", unsignedInfo, err)
	}
	if err := p.DownloadAndInstall(context.Background(), unsignedInfo.RID, nil, nil); err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
		t.Fatalf("unsigned DownloadAndInstall() err=%v, want %s", err, ErrCodeSignatureInvalid)
	}
}
