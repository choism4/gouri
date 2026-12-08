package minisign

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math/bits"
)

// scrypt (RFC 7914), used by minisign to encrypt secret keys.
func scrypt(password, salt []byte, logN uint, r, p, keyLen int) ([]byte, error) {
	if logN < 1 || logN > 30 || r < 1 || p < 1 || uint64(r)*uint64(p) >= 1<<30 {
		return nil, errors.New("minisign: invalid scrypt parameters")
	}
	n := 1 << logN
	blockLen := 128 * r
	b, err := pbkdf2.Key(sha256.New, string(password), salt, 1, p*blockLen)
	if err != nil {
		return nil, err
	}
	x := make([]uint32, 32*r)
	v := make([]uint32, 32*r*n)
	scratch := make([]uint32, 32*r)
	for i := 0; i < p; i++ {
		block := b[i*blockLen : (i+1)*blockLen]
		for j := range x {
			x[j] = binary.LittleEndian.Uint32(block[j*4:])
		}
		roMix(x, v, scratch, r, n)
		for j := range x {
			binary.LittleEndian.PutUint32(block[j*4:], x[j])
		}
	}
	return pbkdf2.Key(sha256.New, string(password), b, 1, keyLen)
}

func roMix(x, v, scratch []uint32, r, n int) {
	words := 32 * r
	for i := 0; i < n; i++ {
		copy(v[i*words:], x)
		blockMix(x, scratch, r)
	}
	for i := 0; i < n; i++ {
		j := int(x[(2*r-1)*16] & uint32(n-1))
		for k := 0; k < words; k++ {
			x[k] ^= v[j*words+k]
		}
		blockMix(x, scratch, r)
	}
}

// blockMix is scrypt's BlockMix with Salsa20/8; b holds 2r 64-byte blocks as words.
func blockMix(b, y []uint32, r int) {
	var t [16]uint32
	copy(t[:], b[(2*r-1)*16:])
	for i := 0; i < 2*r; i++ {
		for k := 0; k < 16; k++ {
			t[k] ^= b[i*16+k]
		}
		salsa208(&t)
		// Even blocks go to the first half, odd blocks to the second.
		dst := (i/2)*16 + (i%2)*r*16
		copy(y[dst:], t[:])
	}
	copy(b, y[:32*r])
}

func salsa208(b *[16]uint32) {
	x := *b
	for i := 0; i < 8; i += 2 {
		x[4] ^= bits.RotateLeft32(x[0]+x[12], 7)
		x[8] ^= bits.RotateLeft32(x[4]+x[0], 9)
		x[12] ^= bits.RotateLeft32(x[8]+x[4], 13)
		x[0] ^= bits.RotateLeft32(x[12]+x[8], 18)
		x[9] ^= bits.RotateLeft32(x[5]+x[1], 7)
		x[13] ^= bits.RotateLeft32(x[9]+x[5], 9)
		x[1] ^= bits.RotateLeft32(x[13]+x[9], 13)
		x[5] ^= bits.RotateLeft32(x[1]+x[13], 18)
		x[14] ^= bits.RotateLeft32(x[10]+x[6], 7)
		x[2] ^= bits.RotateLeft32(x[14]+x[10], 9)
		x[6] ^= bits.RotateLeft32(x[2]+x[14], 13)
		x[10] ^= bits.RotateLeft32(x[6]+x[2], 18)
		x[3] ^= bits.RotateLeft32(x[15]+x[11], 7)
		x[7] ^= bits.RotateLeft32(x[3]+x[15], 9)
		x[11] ^= bits.RotateLeft32(x[7]+x[3], 13)
		x[15] ^= bits.RotateLeft32(x[11]+x[7], 18)
		x[1] ^= bits.RotateLeft32(x[0]+x[3], 7)
		x[2] ^= bits.RotateLeft32(x[1]+x[0], 9)
		x[3] ^= bits.RotateLeft32(x[2]+x[1], 13)
		x[0] ^= bits.RotateLeft32(x[3]+x[2], 18)
		x[6] ^= bits.RotateLeft32(x[5]+x[4], 7)
		x[7] ^= bits.RotateLeft32(x[6]+x[5], 9)
		x[4] ^= bits.RotateLeft32(x[7]+x[6], 13)
		x[5] ^= bits.RotateLeft32(x[4]+x[7], 18)
		x[11] ^= bits.RotateLeft32(x[10]+x[9], 7)
		x[8] ^= bits.RotateLeft32(x[11]+x[10], 9)
		x[9] ^= bits.RotateLeft32(x[8]+x[11], 13)
		x[10] ^= bits.RotateLeft32(x[9]+x[8], 18)
		x[12] ^= bits.RotateLeft32(x[15]+x[14], 7)
		x[13] ^= bits.RotateLeft32(x[12]+x[15], 9)
		x[14] ^= bits.RotateLeft32(x[13]+x[12], 13)
		x[15] ^= bits.RotateLeft32(x[14]+x[13], 18)
	}
	for i := range b {
		b[i] += x[i]
	}
}

// scryptParamsFromLimits converts libsodium crypto_pwhash_scryptsalsa208sha256 opslimit and
// memlimit into scrypt (logN, r, p), as rust-minisign and minisign do.
func scryptParamsFromLimits(opsLimit, memLimit uint64) (logN uint, r, p int) {
	if opsLimit < 32768 {
		opsLimit = 32768
	}
	r = 8
	var maxN uint64
	if opsLimit < memLimit/32 {
		p = 1
		maxN = opsLimit / uint64(r*4)
	} else {
		maxN = memLimit / uint64(r*128)
	}
	for logN = 1; logN < 63; logN++ {
		if uint64(1)<<logN > maxN/2 {
			break
		}
	}
	if opsLimit >= memLimit/32 {
		maxRP := (opsLimit / 4) / (uint64(1) << logN)
		if maxRP > 0x3fffffff {
			maxRP = 0x3fffffff
		}
		p = int(maxRP / uint64(r))
	}
	return logN, r, p
}
