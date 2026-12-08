package updater

import (
	"encoding/binary"
	"hash"
	"math/bits"
)

// Pure Go zero-dependency RFC 7693 BLAKE2b-512 implementation used for
// Minisign prehashed ("ED") Ed25519 signature verification without external deps.

var blake2bIV = [8]uint64{
	0x6a09e667f3bcc908, 0xbb67ae8584caa73b,
	0x3c6ef372fe94f82b, 0xa54ff53a5f1d36f1,
	0x510e527fade682d1, 0x9b05688c2b3e6c1f,
	0x1f83d9abfb41bd6b, 0x5be0cd19137e2179,
}

var blake2bSigma = [12][16]uint8{
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
	{14, 10, 4, 8, 9, 15, 13, 6, 1, 12, 0, 2, 11, 7, 5, 3},
	{11, 8, 12, 0, 5, 2, 15, 13, 10, 14, 3, 6, 7, 1, 9, 4},
	{7, 9, 3, 1, 13, 12, 11, 14, 2, 6, 5, 10, 4, 0, 15, 8},
	{9, 0, 5, 7, 2, 4, 10, 15, 14, 1, 11, 12, 6, 8, 3, 13},
	{2, 12, 6, 10, 0, 11, 8, 3, 4, 13, 7, 5, 15, 14, 1, 9},
	{12, 5, 1, 15, 14, 13, 4, 10, 0, 7, 6, 3, 9, 2, 8, 11},
	{13, 11, 7, 14, 12, 1, 3, 9, 5, 0, 15, 4, 8, 6, 2, 10},
	{6, 15, 14, 9, 11, 3, 0, 8, 12, 2, 13, 7, 1, 4, 10, 5},
	{10, 2, 8, 4, 7, 6, 1, 5, 15, 11, 9, 14, 3, 12, 13, 0},
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
	{14, 10, 4, 8, 9, 15, 13, 6, 1, 12, 0, 2, 11, 7, 5, 3},
}

const (
	blake2bBlockSize = 128
	blake2bSize      = 64
)

type blake2bDigest struct {
	h      [8]uint64
	t      [2]uint64
	buf    [blake2bBlockSize]byte
	buflen int
}

func newBlake2b512() hash.Hash {
	d := &blake2bDigest{}
	d.Reset()
	return d
}

func blake2bSum512(data []byte) [blake2bSize]byte {
	var d blake2bDigest
	d.Reset()
	_, _ = d.Write(data)
	var out [blake2bSize]byte
	d.finalize(&out)
	return out
}

func (d *blake2bDigest) Reset() {
	d.h = blake2bIV
	// Parameter block: digest length = 64 (0x40), key length = 0, fanout = 1, depth = 1.
	d.h[0] ^= 0x01010040
	d.t[0] = 0
	d.t[1] = 0
	d.buflen = 0
}

func (d *blake2bDigest) Size() int      { return blake2bSize }
func (d *blake2bDigest) BlockSize() int { return blake2bBlockSize }

func (d *blake2bDigest) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	if d.buflen > 0 {
		space := blake2bBlockSize - d.buflen
		if n <= space {
			copy(d.buf[d.buflen:], p)
			d.buflen += n
			return n, nil
		}
		copy(d.buf[d.buflen:], p[:space])
		d.addCounter(blake2bBlockSize)
		d.compress(&d.buf, false)
		d.buflen = 0
		p = p[space:]
	}
	for len(p) > blake2bBlockSize {
		var block [blake2bBlockSize]byte
		copy(block[:], p[:blake2bBlockSize])
		d.addCounter(blake2bBlockSize)
		d.compress(&block, false)
		p = p[blake2bBlockSize:]
	}
	copy(d.buf[:], p)
	d.buflen = len(p)
	return n, nil
}

func (d *blake2bDigest) Sum(in []byte) []byte {
	// Operate on a copy so Sum does not mutate state.
	cp := *d
	var out [blake2bSize]byte
	cp.finalize(&out)
	return append(in, out[:]...)
}

func (d *blake2bDigest) finalize(out *[blake2bSize]byte) {
	d.addCounter(uint64(d.buflen))
	for i := d.buflen; i < blake2bBlockSize; i++ {
		d.buf[i] = 0
	}
	d.compress(&d.buf, true)
	for i, v := range d.h {
		binary.LittleEndian.PutUint64(out[i*8:], v)
	}
}

func (d *blake2bDigest) addCounter(inc uint64) {
	lo := d.t[0] + inc
	if lo < d.t[0] {
		d.t[1]++
	}
	d.t[0] = lo
}

func (d *blake2bDigest) compress(block *[blake2bBlockSize]byte, last bool) {
	var m [16]uint64
	for i := 0; i < 16; i++ {
		m[i] = binary.LittleEndian.Uint64(block[i*8:])
	}

	var v [16]uint64
	copy(v[0:8], d.h[:])
	copy(v[8:16], blake2bIV[:])
	v[12] ^= d.t[0]
	v[13] ^= d.t[1]
	if last {
		v[14] = ^v[14]
	}

	g := func(a, b, c, di int, x, y uint64) {
		v[a] = v[a] + v[b] + x
		v[di] = bits.RotateLeft64(v[di]^v[a], -32)
		v[c] = v[c] + v[di]
		v[b] = bits.RotateLeft64(v[b]^v[c], -24)
		v[a] = v[a] + v[b] + y
		v[di] = bits.RotateLeft64(v[di]^v[a], -16)
		v[c] = v[c] + v[di]
		v[b] = bits.RotateLeft64(v[b]^v[c], -63)
	}

	for r := 0; r < 12; r++ {
		s := &blake2bSigma[r]
		g(0, 4, 8, 12, m[s[0]], m[s[1]])
		g(1, 5, 9, 13, m[s[2]], m[s[3]])
		g(2, 6, 10, 14, m[s[4]], m[s[5]])
		g(3, 7, 11, 15, m[s[6]], m[s[7]])
		g(0, 5, 10, 15, m[s[8]], m[s[9]])
		g(1, 6, 11, 12, m[s[10]], m[s[11]])
		g(2, 7, 8, 13, m[s[12]], m[s[13]])
		g(3, 4, 9, 14, m[s[14]], m[s[15]])
	}

	for i := 0; i < 8; i++ {
		d.h[i] ^= v[i] ^ v[i+8]
	}
}
