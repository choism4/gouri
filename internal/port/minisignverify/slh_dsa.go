// SPDX-License-Identifier: MIT
//
// Translated from minisign-verify 0.3.2, src/crypto/slh_dsa.rs.

package minisignverify

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
)

// The parameters of SLH-DSA-SHA2-128s.
const (
	slhN         = 16
	slhLayers    = 7
	xmssHeight   = 9
	forsTrees    = 14
	forsHeight   = 12
	wotsChains   = 35
	wotsMax      = 15
	contextMax   = 255
	forsSigBytes = (1 + forsHeight) * slhN
	xmssSigBytes = (wotsChains + xmssHeight) * slhN
	htSigOffset  = slhN + forsTrees*forsSigBytes
	xmssLeafMask = 1<<xmssHeight - 1
	treeMask     = 1<<((slhLayers-1)*xmssHeight) - 1

	slhDSASignatureBytes = htSigOffset + slhLayers*xmssSigBytes
)

const (
	adrsWotsHash = iota
	adrsWotsPK
	adrsTree
	adrsForsTree
	adrsForsRoots
)

type (
	slhNode [slhN]byte
	address [14]byte // ADRS without its last two fields, which thash takes separately.
)

func newAddress(layer int, tree uint64) address {
	var a address
	a[0] = byte(layer)
	binary.BigEndian.PutUint64(a[1:], tree)
	return a
}

func (a address) withType(kind byte, keyPair uint32) address {
	a[9] = kind
	binary.BigEndian.PutUint32(a[10:], keyPair)
	return a
}

// slhHasher is Hasher: the block that every hash starts with, which holds PK.seed. Upstream compresses it once.
type slhHasher [sha256.BlockSize]byte

func (h *slhHasher) thash(a address, word1, word2 uint32, input ...[]byte) (out slhNode) {
	d := sha256.New()
	d.Write(h[:])
	d.Write(binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(a[:], word1), word2))
	for _, part := range input {
		d.Write(part)
	}
	copy(out[:], d.Sum(nil))
	return out
}

// wotsPublicKey gets the value of each chain at its step in start.
func (h *slhHasher) wotsPublicKey(base address, keyPair uint32, chains []byte, start [wotsChains]uint32) slhNode {
	a := base.withType(adrsWotsHash, keyPair)
	nodes := bytes.Clone(chains)
	for i, first := range start {
		node := nodes[i*slhN : (i+1)*slhN]
		for step := first; step < wotsMax; step++ {
			next := h.thash(a, uint32(i), step, node)
			copy(node, next[:])
		}
	}
	return h.thash(base.withType(adrsWotsPK, keyPair), 0, 0, nodes)
}

func (h *slhHasher) rootFromPath(node slhNode, a address, index uint32, auth []byte) slhNode {
	for z := 0; z < len(auth)/slhN; z++ {
		left, right := node[:], auth[z*slhN:(z+1)*slhN]
		if index&1 == 1 {
			left, right = right, left
		}
		index >>= 1
		node = h.thash(a, uint32(z)+1, index, left, right)
	}
	return node
}

func wotsDigits(node slhNode) (digits [wotsChains]uint32) {
	checksum := uint32(0)
	for i, b := range node {
		digits[2*i], digits[2*i+1] = uint32(b>>4), uint32(b&0x0f)
		checksum += 2*wotsMax - digits[2*i] - digits[2*i+1]
	}
	digits[2*slhN] = checksum >> 8 & 0x0f
	digits[2*slhN+1] = checksum >> 4 & 0x0f
	digits[2*slhN+2] = checksum & 0x0f
	return digits
}

// selectKeys is select_keys: H_msg ends with MGF1, but a single block covers the 30 bytes that are needed.
func selectKeys(r, pk, ctx, msg []byte) (leaves [forsTrees]uint32, tree uint64, keyPair uint32) {
	inner := sha256.Sum256(bytes.Join([][]byte{r, pk, {0, byte(len(ctx))}, ctx, msg}, nil))
	digest := sha256.Sum256(bytes.Join([][]byte{r, pk[:slhN], inner[:], make([]byte, 4)}, nil))
	for i := 0; i < forsTrees; i += 2 {
		b := digest[i/2*3:]
		leaves[i] = uint32(i)<<forsHeight | uint32(b[0])<<4 | uint32(b[1])>>4
		leaves[i+1] = uint32(i+1)<<forsHeight | uint32(b[1]&0x0f)<<8 | uint32(b[2])
	}
	tree = binary.BigEndian.Uint64(digest[20:]) & treeMask
	return leaves, tree, uint32(binary.BigEndian.Uint16(digest[28:])) & xmssLeafMask
}

// verifySLHDSA is crypto::slh_dsa::verify. pk has 32 bytes.
func verifySLHDSA(pk, msg, ctx, sig []byte) bool {
	if len(sig) != slhDSASignatureBytes || len(ctx) > contextMax {
		return false
	}
	var h slhHasher
	copy(h[:], pk[:slhN])
	leaves, tree, keyPair := selectKeys(sig[:slhN], pk, ctx, msg)

	a := newAddress(0, tree)
	treeAdrs := a.withType(adrsForsTree, keyPair)
	var roots []byte
	for i, leaf := range leaves {
		treeSig := sig[slhN+i*forsSigBytes:][:forsSigBytes]
		root := h.rootFromPath(h.thash(treeAdrs, 0, leaf, treeSig[:slhN]), treeAdrs, leaf, treeSig[slhN:])
		roots = append(roots, root[:]...)
	}
	node := h.thash(a.withType(adrsForsRoots, keyPair), 0, 0, roots)

	for layer := range slhLayers {
		layerSig := sig[htSigOffset+layer*xmssSigBytes:][:xmssSigBytes]
		a := newAddress(layer, tree)
		node = h.wotsPublicKey(a, keyPair, layerSig[:wotsChains*slhN], wotsDigits(node))
		node = h.rootFromPath(node, a.withType(adrsTree, 0), keyPair, layerSig[wotsChains*slhN:])
		keyPair = uint32(tree & xmssLeafMask)
		tree >>= xmssHeight
	}
	return bytes.Equal(node[:], pk[slhN:]) // All public data, so no need for a constant-time comparison
}
