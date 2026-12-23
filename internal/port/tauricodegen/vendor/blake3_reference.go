// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-codegen 2.7.6, src/vendor/blake3_reference.rs.
// Original BLAKE3 reference implementation license: CC0-1.0 OR Apache-2.0.
// Complete translation of the vendored BLAKE3 reference hasher.

package vendor

import (
	"encoding/binary"
	"math/bits"
)

const (
	outLen   = 32
	blockLen = 64
	chunkLen = 1024

	chunkStart uint32 = 1 << 0
	chunkEnd   uint32 = 1 << 1
	parentFlag uint32 = 1 << 2
	rootFlag   uint32 = 1 << 3
)

var iv = [8]uint32{
	0x6A09E667, 0xBB67AE85, 0x3C6EF372, 0xA54FF53A,
	0x510E527F, 0x9B05688C, 0x1F83D9AB, 0x5BE0CD19,
}

var msgPermutation = [16]int{2, 6, 3, 10, 7, 0, 4, 13, 1, 11, 12, 5, 9, 14, 15, 8}

// g is the BLAKE3 mixing function, mixing either a column or a diagonal.
func g(state *[16]uint32, a, b, c, d int, mx, my uint32) {
	state[a] = state[a] + state[b] + mx
	state[d] = bits.RotateLeft32(state[d]^state[a], -16)
	state[c] = state[c] + state[d]
	state[b] = bits.RotateLeft32(state[b]^state[c], -12)
	state[a] = state[a] + state[b] + my
	state[d] = bits.RotateLeft32(state[d]^state[a], -8)
	state[c] = state[c] + state[d]
	state[b] = bits.RotateLeft32(state[b]^state[c], -7)
}

func round(state *[16]uint32, m *[16]uint32) {
	// Mix the columns.
	g(state, 0, 4, 8, 12, m[0], m[1])
	g(state, 1, 5, 9, 13, m[2], m[3])
	g(state, 2, 6, 10, 14, m[4], m[5])
	g(state, 3, 7, 11, 15, m[6], m[7])
	// Mix the diagonals.
	g(state, 0, 5, 10, 15, m[8], m[9])
	g(state, 1, 6, 11, 12, m[10], m[11])
	g(state, 2, 7, 8, 13, m[12], m[13])
	g(state, 3, 4, 9, 14, m[14], m[15])
}

func permute(m *[16]uint32) {
	var permuted [16]uint32
	for i := 0; i < 16; i++ {
		permuted[i] = m[msgPermutation[i]]
	}
	*m = permuted
}

func compress(chainingValue *[8]uint32, blockWords *[16]uint32, counter uint64, blockLen uint32, flags uint32) [16]uint32 {
	state := [16]uint32{
		chainingValue[0], chainingValue[1], chainingValue[2], chainingValue[3],
		chainingValue[4], chainingValue[5], chainingValue[6], chainingValue[7],
		iv[0], iv[1], iv[2], iv[3],
		uint32(counter), uint32(counter >> 32), blockLen, flags,
	}
	block := *blockWords

	round(&state, &block) // round 1
	permute(&block)
	round(&state, &block) // round 2
	permute(&block)
	round(&state, &block) // round 3
	permute(&block)
	round(&state, &block) // round 4
	permute(&block)
	round(&state, &block) // round 5
	permute(&block)
	round(&state, &block) // round 6
	permute(&block)
	round(&state, &block) // round 7

	for i := 0; i < 8; i++ {
		state[i] ^= state[i+8]
		state[i+8] ^= chainingValue[i]
	}
	return state
}

func first8Words(out [16]uint32) [8]uint32 {
	var res [8]uint32
	copy(res[:], out[:8])
	return res
}

func wordsFromLittleEndianBytes(b []byte, words []uint32) {
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(b[4*i : 4*i+4])
	}
}

type output struct {
	inputChainingValue [8]uint32
	blockWords         [16]uint32
	counter            uint64
	blockLen           uint32
	flags              uint32
}

func (o *output) chainingValue() [8]uint32 {
	return first8Words(compress(&o.inputChainingValue, &o.blockWords, o.counter, o.blockLen, o.flags))
}

func (o *output) rootOutputBytes(outSlice []byte) {
	var outputBlockCounter uint64
	for offset := 0; offset < len(outSlice); offset += 2 * outLen {
		end := offset + 2*outLen
		if end > len(outSlice) {
			end = len(outSlice)
		}
		outBlock := outSlice[offset:end]
		words := compress(&o.inputChainingValue, &o.blockWords, outputBlockCounter, o.blockLen, o.flags|rootFlag)
		outputBlockCounter++
		for i, word := range words {
			start := 4 * i
			if start >= len(outBlock) {
				break
			}
			var le [4]byte
			binary.LittleEndian.PutUint32(le[:], word)
			copy(outBlock[start:], le[:])
		}
	}
}

type chunkState struct {
	chainingValue    [8]uint32
	chunkCounter     uint64
	block            [blockLen]byte
	blockLen         uint8
	blocksCompressed uint8
	flags            uint32
}

func newChunkState(keyWords [8]uint32, chunkCounter uint64, flags uint32) chunkState {
	return chunkState{
		chainingValue: keyWords,
		chunkCounter:  chunkCounter,
		flags:         flags,
	}
}

func (cs *chunkState) len() int {
	return blockLen*int(cs.blocksCompressed) + int(cs.blockLen)
}

func (cs *chunkState) startFlag() uint32 {
	if cs.blocksCompressed == 0 {
		return chunkStart
	}
	return 0
}

func (cs *chunkState) update(input []byte) {
	for len(input) > 0 {
		if int(cs.blockLen) == blockLen {
			var blockWords [16]uint32
			wordsFromLittleEndianBytes(cs.block[:], blockWords[:])
			cs.chainingValue = first8Words(compress(
				&cs.chainingValue,
				&blockWords,
				cs.chunkCounter,
				blockLen,
				cs.flags|cs.startFlag(),
			))
			cs.blocksCompressed++
			cs.block = [blockLen]byte{}
			cs.blockLen = 0
		}

		want := blockLen - int(cs.blockLen)
		take := want
		if len(input) < take {
			take = len(input)
		}
		copy(cs.block[cs.blockLen:], input[:take])
		cs.blockLen += uint8(take)
		input = input[take:]
	}
}

func (cs *chunkState) output() output {
	var blockWords [16]uint32
	wordsFromLittleEndianBytes(cs.block[:], blockWords[:])
	return output{
		inputChainingValue: cs.chainingValue,
		blockWords:         blockWords,
		counter:            cs.chunkCounter,
		blockLen:           uint32(cs.blockLen),
		flags:              cs.flags | cs.startFlag() | chunkEnd,
	}
}

func parentOutput(leftChildCV, rightChildCV, keyWords [8]uint32, flags uint32) output {
	var blockWords [16]uint32
	copy(blockWords[:8], leftChildCV[:])
	copy(blockWords[8:], rightChildCV[:])
	return output{
		inputChainingValue: keyWords,
		blockWords:         blockWords,
		counter:            0,
		blockLen:           blockLen,
		flags:              parentFlag | flags,
	}
}

func parentCV(leftChildCV, rightChildCV, keyWords [8]uint32, flags uint32) [8]uint32 {
	out := parentOutput(leftChildCV, rightChildCV, keyWords, flags)
	return out.chainingValue()
}

// Hasher is an incremental BLAKE3 hasher matching tauri_codegen::vendor::blake3_reference::Hasher.
type Hasher struct {
	chunkState chunkState
	keyWords   [8]uint32
	cvStack    [54][8]uint32
	cvStackLen uint8
	flags      uint32
}

// NewHasher constructs a new Hasher for the regular BLAKE3 hash function.
func NewHasher() *Hasher {
	return newInternalHasher(iv, 0)
}

func newInternalHasher(keyWords [8]uint32, flags uint32) *Hasher {
	return &Hasher{
		chunkState: newChunkState(keyWords, 0, flags),
		keyWords:   keyWords,
		flags:      flags,
	}
}

func (h *Hasher) pushStack(cv [8]uint32) {
	h.cvStack[h.cvStackLen] = cv
	h.cvStackLen++
}

func (h *Hasher) popStack() [8]uint32 {
	h.cvStackLen--
	return h.cvStack[h.cvStackLen]
}

func (h *Hasher) addChunkChainingValue(newCV [8]uint32, totalChunks uint64) {
	for totalChunks&1 == 0 {
		newCV = parentCV(h.popStack(), newCV, h.keyWords, h.flags)
		totalChunks >>= 1
	}
	h.pushStack(newCV)
}

// Update adds input bytes to the hash state.
func (h *Hasher) Update(input []byte) {
	for len(input) > 0 {
		if h.chunkState.len() == chunkLen {
			out := h.chunkState.output()
			chunkCV := out.chainingValue()
			totalChunks := h.chunkState.chunkCounter + 1
			h.addChunkChainingValue(chunkCV, totalChunks)
			h.chunkState = newChunkState(h.keyWords, totalChunks, h.flags)
		}

		want := chunkLen - h.chunkState.len()
		take := want
		if len(input) < take {
			take = len(input)
		}
		h.chunkState.update(input[:take])
		input = input[take:]
	}
}

// Finalize writes len(outSlice) bytes of BLAKE3 output without mutating h.
func (h *Hasher) Finalize(outSlice []byte) {
	out := h.chunkState.output()
	parentNodesRemaining := int(h.cvStackLen)
	for parentNodesRemaining > 0 {
		parentNodesRemaining--
		out = parentOutput(h.cvStack[parentNodesRemaining], out.chainingValue(), h.keyWords, h.flags)
	}
	out.rootOutputBytes(outSlice)
}
