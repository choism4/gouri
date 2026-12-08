package minisign

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestBlake2bVectors(t *testing.T) {
	for _, tc := range []struct {
		size int
		in   string
		want string
	}{
		// RFC 7693 Appendix A and the BLAKE2 reference test vectors.
		{64, "abc", "ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923"},
		{64, "", "786a02f742015903c6c6fd852552d272912f4740e15847618a86e217f71f5419d25e1031afee585313896444934eb04b903a685b1448b755d56f701afe9be2ce"},
		{32, "abc", "bddd813c634239723171ef3fee98579b94964e3bb1cb3e427262c8c068d52319"},
		{32, "", "0e5751c026e543b2e8ab2eb06099daa1d1e5df47778f7787faab45cdf12fe3a8"},
	} {
		h := newBlake2b(tc.size)
		h.Write([]byte(tc.in))
		if got := hex.EncodeToString(h.Sum()); got != tc.want {
			t.Errorf("BLAKE2b-%d(%q) = %s, want %s", tc.size*8, tc.in, got, tc.want)
		}
	}
	// Streaming across block boundaries matches one-shot hashing.
	data := bytes.Repeat([]byte("0123456789abcdef"), 40) // 640 bytes = 5 blocks
	one := newBlake2b(64)
	one.Write(data)
	want := one.Sum()
	for _, chunk := range []int{1, 7, 127, 128, 129} {
		h := newBlake2b(64)
		for i := 0; i < len(data); i += chunk {
			end := min(i+chunk, len(data))
			h.Write(data[i:end])
		}
		if !bytes.Equal(h.Sum(), want) {
			t.Fatalf("chunk size %d gave a different digest", chunk)
		}
	}
}

func TestScryptRFC7914Vectors(t *testing.T) {
	for _, tc := range []struct {
		pass, salt string
		logN       uint
		r, p       int
		want       string
	}{
		{"", "", 4, 1, 1, "77d6576238657b203b19ca42c18a0497f16b4844e3074ae8dfdffa3fede21442fcd0069ded0948f8326a753a0fc81f17e8d3e0fb2e0d3628cf35e20c38d18906"},
		{"password", "NaCl", 10, 8, 16, "fdbabe1c9d3472007856e7190d01e9fe7c6ad7cbc8237830e77376634b3731622eaf30d92e22a3886ff109279d9830dac727afb94a83ee6d8360cbdfa2cc0640"},
	} {
		got, err := scrypt([]byte(tc.pass), []byte(tc.salt), tc.logN, tc.r, tc.p, 64)
		if err != nil {
			t.Fatal(err)
		}
		if hex.EncodeToString(got) != tc.want {
			t.Errorf("scrypt(%q, %q) = %x", tc.pass, tc.salt, got)
		}
	}
}

func TestScryptParamsMatchRustMinisignDefaults(t *testing.T) {
	logN, r, p := scryptParamsFromLimits(defaultOpsLimit, defaultMemLimit)
	if logN != 15 || r != 8 || p != 1 {
		t.Fatalf("params = N=2^%d r=%d p=%d, want N=2^15 r=8 p=1", logN, r, p)
	}
}

// tauriTestPrivateKey is the key from tauri-cli's updater_signature.rs tests, encrypted by
// rust-minisign with an empty password.
const tauriTestPrivateKey = "dW50cnVzdGVkIGNvbW1lbnQ6IHJzaWduIGVuY3J5cHRlZCBzZWNyZXQga2V5ClJXUlRZMEl5dkpDN09RZm5GeVAzc2RuYlNzWVVJelJRQnNIV2JUcGVXZUplWXZXYXpqUUFBQkFBQUFBQUFBQUFBQUlBQUFBQTZrN2RnWGh5dURxSzZiL1ZQSDdNcktiaHRxczQwMXdQelRHbjRNcGVlY1BLMTBxR2dpa3I3dDE1UTVDRDE4MXR4WlQwa1BQaXdxKy9UU2J2QmVSNXhOQWFDeG1GSVllbUNpTGJQRkhhTnROR3I5RmdUZi90OGtvaGhJS1ZTcjdZU0NyYzhQWlQ5cGM9Cg=="

func TestDecryptsTauriCLISecretKey(t *testing.T) {
	sk, err := ParseTauriSecretKey(tauriTestPrivateKey, "")
	if err != nil {
		t.Fatalf("decrypt Tauri test key: %v", err)
	}
	if _, err := ParseTauriSecretKey(tauriTestPrivateKey, "wrong"); err == nil {
		t.Fatal("expected a wrong password to fail the checksum")
	}
	sig, err := Sign(sk, strings.NewReader("TAURI"), "timestamp:1\tfile:x.txt", DefaultUntrustedComment)
	if err != nil {
		t.Fatal(err)
	}
	if err := sk.Public().Verify(strings.NewReader("TAURI"), sig); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestGenerateSignVerifyRoundTrip(t *testing.T) {
	for _, password := range []string{"", "correct horse"} {
		pk, sk, box, err := GenerateKeyPair(password)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(box), "untrusted comment: rsign encrypted secret key\n") {
			t.Fatalf("unexpected secret key box header: %q", box)
		}
		decoded, err := ParseTauriSecretKey(base64.StdEncoding.EncodeToString(box), password)
		if err != nil {
			t.Fatalf("password %q: %v", password, err)
		}
		if decoded.KeyNum != sk.KeyNum || !bytes.Equal(decoded.Key, sk.Key) {
			t.Fatal("decrypted key differs")
		}

		pub, err := ParseTauriPublicKey(pk.TauriString())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(pk.PublicKeyBox()), "untrusted comment: minisign public key: "+pk.KeyID()+"\n") {
			t.Fatalf("public key box: %q", pk.PublicKeyBox())
		}

		data := bytes.Repeat([]byte{0xAB}, 1000)
		sig, err := Sign(sk, bytes.NewReader(data), "timestamp:1700000000\tfile:App.app.tar.gz\tversion:1.2.3", DefaultUntrustedComment)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := ParseTauriSignature(sig.TauriString())
		if err != nil {
			t.Fatal(err)
		}
		if parsed.Algorithm != sigAlgPrehash || parsed.TrustedComment != sig.TrustedComment {
			t.Fatalf("parsed signature mismatch: %+v", parsed)
		}
		if err := pub.Verify(bytes.NewReader(data), parsed); err != nil {
			t.Fatalf("verify: %v", err)
		}
		// Tampered data and a tampered trusted comment are both rejected.
		if err := pub.Verify(bytes.NewReader(append(data, 0)), parsed); err == nil {
			t.Fatal("tampered data verified")
		}
		parsed.TrustedComment = strings.Replace(parsed.TrustedComment, "1.2.3", "9.9.9", 1)
		if err := pub.Verify(bytes.NewReader(data), parsed); err == nil {
			t.Fatal("tampered trusted comment verified")
		}
	}
}

func TestSignatureBoxLayout(t *testing.T) {
	_, sk, _, err := GenerateKeyPair("")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := Sign(sk, strings.NewReader("x"), "timestamp:1\tfile:a", DefaultUntrustedComment)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(sig.Box()), "\n")
	if len(lines) != 5 || lines[4] != "" ||
		lines[0] != "untrusted comment: signature from tauri secret key" ||
		lines[2] != "trusted comment: timestamp:1\tfile:a" {
		t.Fatalf("unexpected box layout: %q", sig.Box())
	}
	// Tauri's .sig content is strict single-line base64 (base64 STANDARD decode, no newline).
	if strings.ContainsAny(sig.TauriString(), "\n\r ") {
		t.Fatal("Tauri signature string must be a single base64 line")
	}
	if _, err := Sign(sk, strings.NewReader("x"), "a\nb", ""); err == nil {
		t.Fatal("expected multi-line trusted comment to be rejected")
	}
}
