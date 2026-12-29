// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package reqwest

import (
	"bufio"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"hash"
	"hash/adler32"
	"hash/crc32"
	"io"
)

// flate2 can return output at the end of an input fragment, even in
// the middle of a compressed DEFLATE block. compress/flate can wait for
// 32 KiB or a flush. An HTTP server may need a reply from JS before it
// sends the rest. Use this reader for incomplete gzip and zlib bodies.
type fragmentInflater struct {
	src              *bufio.Reader
	wire             *encodedInput
	sum              hash.Hash32
	gzip             bool
	total            uint64
	bit              int
	last             bool
	raw              int
	length, distance int
	trees            *deflateTrees
	dynamic          deflateTrees
	window           [32768]byte
}

func (b *decodedBody) inflate(r *bufio.Reader) (io.ReadCloser, error) {
	if err := b.deflateHeader(r); err != nil {
		return nil, err
	}
	d := &fragmentInflater{src: r, wire: &b.input, gzip: b.encoding == "gzip"}
	if d.gzip {
		d.sum = crc32.NewIEEE()
	} else {
		d.sum = adler32.New()
	}
	return io.NopCloser(d), nil
}

// RFC 1950 and RFC 1952. For the common wrappers with no extra
// fields, leave the reader at the first block without allocating a
// second 32 KiB history. The standard readers validate optional fields
// and dictionaries and consume only the header from a ByteReader.
func (b *decodedBody) deflateHeader(r *bufio.Reader) error {
	if b.encoding == "gzip" {
		h, err := r.Peek(10)
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if h[0] == 0x1f && h[1] == 0x8b && h[2] == 8 && h[3] == 0 {
			_, _ = r.Discard(10)
			return nil
		}
	} else {
		h, err := r.Peek(2)
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if h[0]&15 == 8 && h[0]>>4 <= 7 && h[1]&0x20 == 0 && binary.BigEndian.Uint16(h)%31 == 0 {
			_, _ = r.Discard(2)
			return nil
		}
	}
	header, err := b.open(r)
	if err != nil {
		return err
	}
	return header.Close()
}

func (d *fragmentInflater) Read(p []byte) (int, error) {
	// Write into the history ring, stopping at its end. Its size is a
	// multiple of both decoded read capacities.
	start := int(d.total % uint64(len(d.window)))
	end := min(len(d.window)-start, len(p)) + start
	pos := start
	var err error
	for pos < end {
		data, _ := d.src.Peek(d.src.Buffered())
		b := deflateBits{data: data, pos: d.bit}
		pos, err = d.unpack(&b, start, pos, end)
		_, _ = d.src.Discard(b.pos >> 3)
		d.bit = b.pos & 7
		if err != moreBits {
			break
		}
		if pos != start && len(d.wire.rest) == 0 {
			err = nil
			break
		}
		// A complete dynamic header is smaller than 300 bytes. Keep any
		// incomplete token and ask only for the next available fragment.
		if _, err = d.src.Peek(d.src.Buffered() + 1); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			break
		}
	}
	n := copy(p, d.window[start:pos])
	d.total += uint64(n)
	_, _ = d.sum.Write(p[:n])
	if err == io.EOF {
		err = d.footer(n)
	}
	return n, err
}

func (d *fragmentInflater) footer(produced int) error {
	length := 4
	if d.gzip {
		length = 8
	}
	if produced != 0 && d.src.Buffered() < length && len(d.wire.rest) == 0 {
		return nil
	}
	var tail [8]byte
	if _, err := io.ReadFull(d.src, tail[:length]); err != nil {
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	if d.gzip {
		if binary.LittleEndian.Uint32(tail[:4]) != d.sum.Sum32() || binary.LittleEndian.Uint32(tail[4:]) != uint32(d.total) {
			return gzip.ErrChecksum
		}
	} else if binary.BigEndian.Uint32(tail[:4]) != d.sum.Sum32() {
		return zlib.ErrChecksum
	}
	return io.EOF
}

func (d *fragmentInflater) block(input *deflateBits) error {
	b := *input
	last, typ := b.take(1) != 0, b.take(2)
	if b.err != nil {
		return b.err
	}
	switch typ {
	case 0:
		b.pos = (b.pos + 7) &^ 7
		size, complement := b.take(16), b.take(16)
		if b.err != nil {
			return b.err
		}
		if size^complement != 0xffff {
			return invalidBlock
		}
		d.raw = size
	case 1:
		d.trees = &fixedTrees
	case 2:
		if err := d.dynamic.readDynamic(&b); err != nil {
			return err
		}
		d.trees = &d.dynamic
	default:
		return invalidBlock
	}
	d.last = last
	input.pos = b.pos
	return nil
}

// RFC 1951 section 3.2.5. Codes 257..264 and 285 are exact lengths.
// The remainder have four bases for each number of extra bits. Distance
// codes have two bases per extra bit count.
func (d *fragmentInflater) match(b *deflateBits, sym int) error {
	if sym > 285 {
		return invalidBlock
	}
	length := sym - 254
	if sym == 285 {
		length = 258
	} else if sym >= 265 {
		extra := (sym - 261) / 4
		length = 3 + ((4 + (sym-265)%4) << extra) + b.take(extra)
	}
	if b.err != nil {
		return b.err
	}
	code := d.trees.distance.read(b)
	if b.err != nil {
		return b.err
	}
	if code > 29 {
		return invalidBlock
	}
	distance := code + 1
	if code >= 4 {
		extra := code/2 - 1
		distance = 1 + ((2 + code%2) << extra) + b.take(extra)
		if b.err != nil {
			return b.err
		}
	}
	d.length, d.distance = length, distance
	return nil
}

func (d *fragmentInflater) unpack(input *deflateBits, start, pos, end int) (int, error) {
	for pos < end {
		switch {
		case d.length > 0:
			if uint64(d.distance) > d.total+uint64(pos-start) {
				return pos, invalidBlock
			}
			n := min(d.length, end-pos)
			d.length -= n
			// Seed one period from the ring, then double the copy
			// length. A run of 258 equal bytes takes nine copies.
			from := (pos - d.distance) & (len(d.window) - 1)
			dst := d.window[pos : pos+n]
			seed := min(n, d.distance)
			copied := copy(dst[:seed], d.window[from:])
			if copied < seed {
				copy(dst[copied:seed], d.window[:seed-copied])
			}
			for filled := seed; filled < n; {
				filled += copy(dst[filled:], dst[:filled])
			}
			pos += n
		case d.raw > 0:
			n := copy(d.window[pos:pos+min(d.raw, end-pos)], input.data[input.pos>>3:])
			if n == 0 {
				return pos, moreBits
			}
			input.pos += 8 * n
			d.raw -= n
			pos += n
		case d.trees == nil:
			if d.last {
				input.pos = (input.pos + 7) &^ 7
				return pos, io.EOF
			}
			if err := d.block(input); err != nil {
				return pos, err
			}
		default:
			// Two bytes cover the short table at every bit offset. Runs of
			// literals need no tentative length/distance pair or history copy.
			table := &d.trees.literal.short
			for pos < end && input.pos/8+1 < len(input.data) {
				x := binary.LittleEndian.Uint16(input.data[input.pos/8:]) >> (input.pos & 7)
				entry := table[x&511]
				if entry == 0 || entry >= 256<<4 {
					break
				}
				d.window[pos] = byte(entry >> 4)
				input.pos += int(entry & 15)
				pos++
			}
			if pos == end {
				break
			}
			token := *input
			sym := d.trees.literal.read(&token)
			if token.err != nil {
				return pos, token.err
			}
			switch {
			case sym < 256:
				d.window[pos] = byte(sym)
				pos++
			case sym == 256:
				d.trees = nil
			default:
				if err := d.match(&token, sym); err != nil {
					return pos, err
				}
			}
			input.pos = token.pos
		}
	}
	return pos, nil
}
