package server

import (
	_ "embed"
	"encoding/binary"
	"math/bits"
)

// Light sent with chunks. The client lights block changes itself but expects the server to
// light a chunk when it is sent: without light data it fills the sections that hold blocks
// with darkness. The light of a chunk is worked out from it and its eight neighbours, as light
// travels at most 15 blocks.

// blocklight.bin (tools/genlight) holds, for every block state in order, runs of a varint
// length and one byte: emission << 4 | dampening.
//
//go:embed blocklight.bin
var blockLightBin []byte

// blockLight is emission << 4 | dampening for each block state.
var blockLight = func() []uint8 {
	out := make([]uint8, 0, maxBlockState+1)
	b := blockLightBin
	for len(b) > 0 {
		run, n := binary.Uvarint(b)
		if n <= 0 || n >= len(b) {
			panic("blocklight.bin is corrupt")
		}
		v := b[n]
		b = b[n+1:]
		for range run {
			out = append(out, v)
		}
	}
	if len(out) != int(maxBlockState)+1 {
		panic("blocklight.bin does not match blocks.tsv")
	}
	return out
}()

// LightEmission returns the light level a block gives off (0-15).
func (b BlockState) LightEmission() int {
	if b < 0 || int(b) >= len(blockLight) {
		return 0
	}
	return int(blockLight[b] >> 4)
}

// LightDampening returns how much a block dims light passing through it (0 to 15).
func (b BlockState) LightDampening() int { return b.lightDampening() }

// lightDampening returns how much a block dims light passing through it (15 blocks it).
func (b BlockState) lightDampening() int {
	if b < 0 || int(b) >= len(blockLight) {
		return 0
	}
	return int(blockLight[b] & 15)
}

// LightAt returns the sky light and block light levels (0-15) at a position.
func (w *World) LightAt(x, y, z int) (sky, block int) {
	if y >= worldMinY+worldHeight {
		return 15, 0
	}
	if y < worldMinY {
		return 0, 0
	}
	l := w.chunkLightOf(floorDiv16(x), floorDiv16(z))
	if l == nil {
		return 15, 0 // nothing around to shade or light it
	}
	si := (y - worldMinY) >> 4
	pi := si + 1
	i := (y&15)<<8 | (z&15)<<4 | (x & 15)
	read := func(secs *[sectionCount + 2][]byte) int {
		if pi < 0 || pi >= len(secs) {
			return 0
		}
		b := secs[pi]
		if b == nil {
			return 0
		}
		v := b[i>>1]
		if i&1 != 0 {
			v >>= 4
		}
		return int(v & 15)
	}
	sky = read(&l.sky)
	if l.sky[pi] == nil && l.darkSky&(1<<pi) == 0 {
		// a section without sky light takes the bottom layer of the nearest one above it, and
		// full sky light when none above has any
		sky = 15
		for p2 := pi + 1; p2 < len(l.sky); p2++ {
			if l.darkSky&(1<<p2) != 0 {
				sky = 0
				break
			}
			if b := l.sky[p2]; b != nil {
				j := (z&15)<<4 | (x & 15)
				sky = int(b[j>>1]>>(4*(j&1))) & 15
				break
			}
		}
	}
	return sky, read(&l.block)
}

// chunkLight holds the light sections of a chunk, indexed like the packet: 0 is the section
// below the world and sectionCount+1 the one above it. nil sections are not sent; the bits of
// darkSky are sky sections sent as all dark.
type chunkLight struct {
	sky, block [sectionCount + 2][]byte
	darkSky    uint64
}

// occupiedSections returns the lowest and highest section holding a block, or ok false.
func (c *chunk) occupiedSections() (lo, hi int, ok bool) {
	if c == nil {
		return 0, 0, false
	}
	lo, hi = sectionCount, -1
	for i, n := range c.solid {
		if n > 0 {
			lo, hi = min(lo, i), max(hi, i)
		}
	}
	return lo, hi, hi >= 0
}

// light works out the light of a chunk. A chunk without blocks gets no sky light sections,
// which the client takes as full sky light; one with blocks gets sky light from the section
// below its neighbourhood's lowest block up to the one above its own highest. Block light is
// sent for every section it reaches.
func (w *World) light(cx, cz int32) *chunkLight {
	out := &chunkLight{}
	ownLo, ownHi, own := w.chunks[chunkPos{cx, cz}].occupiedSections()
	lo, hi, any := ownLo, ownHi, own
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			if l, h, ok := w.chunks[chunkPos{cx + dx, cz + dz}].occupiedSections(); ok {
				if !any {
					lo, hi = l, h
				}
				lo, hi, any = min(lo, l), max(hi, h), true
			}
		}
	}
	if !any {
		return out
	}
	// The window covers the 3x3 chunks and the sections lo-1..hi+1 (packet indices lo..hi+2).
	const size = 48
	height := (hi - lo + 3) * 16
	cells := size * size * height
	damp := reuse(&w.lightDamp, cells)
	blk := reuse(&w.lightBlk, cells)
	idx := func(x, y, z int) int { return (y*size+z)*size + x }
	queue := w.lightQueue[:0]
	for dz := 0; dz < 3; dz++ {
		for dx := 0; dx < 3; dx++ {
			c := w.chunks[chunkPos{cx + int32(dx) - 1, cz + int32(dz) - 1}]
			if c == nil {
				continue
			}
			for si := max(lo-1, 0); si <= min(hi+1, sectionCount-1); si++ {
				sec := c.sections[si]
				if sec == nil || c.solid[si] == 0 {
					continue
				}
				yOff := (si - lo + 1) * 16
				for i, st := range sec.blocks {
					if st == 0 {
						continue
					}
					v := blockLight[st]
					x, z, y := dx*16+(i&15), dz*16+(i>>4&15), yOff+(i>>8)
					j := idx(x, y, z)
					damp[j] = v & 15
					if e := v >> 4; e > 0 {
						blk[j] = e
						queue = append(queue, int32(j))
					}
				}
			}
		}
	}
	queue = spread(blk, damp, queue, size, height)

	// Only a chunk with blocks is sent sky light, so the others skip it.
	var sky []uint8
	if own {
		// Sky light comes straight down until the first block that dims it, then spreads.
		sky = reuse(&w.lightSky, cells)
		queue = queue[:0]
		for z := 0; z < size; z++ {
			for x := 0; x < size; x++ {
				for y := height - 1; y >= 0; y-- {
					j := idx(x, y, z)
					if damp[j] != 0 {
						break
					}
					sky[j] = 15
				}
			}
		}
		for z := 0; z < size; z++ {
			for x := 0; x < size; x++ {
				for y := 0; y < height; y++ {
					j := idx(x, y, z)
					if sky[j] != 15 {
						continue
					}
					// Only sources next to a darker cell need to spread.
					if (y > 0 && sky[j-size*size] != 15) ||
						(x > 0 && sky[j-1] != 15) || (x < size-1 && sky[j+1] != 15) ||
						(z > 0 && sky[j-size] != 15) || (z < size-1 && sky[j+size] != 15) {
						queue = append(queue, int32(j))
					}
				}
			}
		}
		queue = spread(sky, damp, queue, size, height)
	}
	w.lightQueue = queue[:0]

	// pack returns the levels of window section s of the centre chunk, nil when all are 0.
	pack := func(levels []uint8, s int) []byte {
		var arr []byte
		for y := 0; y < 16; y++ {
			for z := 0; z < 16; z++ {
				row := levels[idx(16, s*16+y, z+16):][:16]
				for x, v := range row {
					if v == 0 {
						continue
					}
					if arr == nil {
						arr = make([]byte, 2048)
					}
					i := y<<8 | z<<4 | x
					arr[i>>1] |= v << (4 * (i & 1))
				}
			}
		}
		return arr
	}
	for s := 0; s < hi-lo+3; s++ {
		pi := lo + s // packet index of window section s
		out.block[pi] = pack(blk, s)
		if own && pi <= ownHi+2 {
			if out.sky[pi] = pack(sky, s); out.sky[pi] == nil {
				out.darkSky |= 1 << pi
			}
		}
	}
	return out
}

// reuse returns n zeroed bytes from *buf, growing it as needed.
func reuse(buf *[]uint8, n int) []uint8 {
	if cap(*buf) < n {
		*buf = make([]uint8, n)
		return *buf
	}
	b := (*buf)[:n]
	clear(b)
	return b
}

// spread floods light out from the queued cells: each step loses max(1, dampening) of the cell
// it enters, and nothing enters a cell with dampening 15.
// It returns the queue, whose buffer the caller may use again.
func spread(levels, damp []uint8, queue []int32, size, height int) []int32 {
	layer := size * size
	for head := 0; head < len(queue); head++ {
		j := int(queue[head])
		l := levels[j]
		if l <= 1 {
			continue
		}
		x, z, y := j%size, j/size%size, j/layer
		next := [6]int{-1, -1, -1, -1, -1, -1}
		if x > 0 {
			next[0] = j - 1
		}
		if x < size-1 {
			next[1] = j + 1
		}
		if z > 0 {
			next[2] = j - size
		}
		if z < size-1 {
			next[3] = j + size
		}
		if y > 0 {
			next[4] = j - layer
		}
		if y < height-1 {
			next[5] = j + layer
		}
		for _, n := range next {
			if n < 0 || damp[n] >= 15 {
				continue
			}
			if nl := l - max(1, damp[n]); nl > levels[n] {
				levels[n] = nl
				queue = append(queue, int32(n))
			}
		}
	}
	return queue
}

// writeLight writes the light part of a chunk packet: the sky and block light masks, the empty
// masks, and the arrays. A nil l is no light at all.
func writeLight(w *writer, v *version, l *chunkLight) {
	if l == nil {
		l = &chunkLight{}
	}
	mask := func(secs *[sectionCount + 2][]byte) uint64 {
		var m uint64
		for i, s := range secs {
			if s != nil {
				m |= 1 << i
			}
		}
		return m
	}
	v.writeBitSet(w, mask(&l.sky))
	v.writeBitSet(w, mask(&l.block))
	v.writeBitSet(w, l.darkSky)
	v.writeBitSet(w, 0) // no all-dark block light sections are sent
	for _, secs := range []*[sectionCount + 2][]byte{&l.sky, &l.block} {
		w.varint(int32(bits.OnesCount64(mask(secs))))
		for _, s := range secs {
			if s != nil {
				w.varint(int32(len(s)))
				w.b = append(w.b, s...)
			}
		}
	}
}

// writeBitSet writes a Java BitSet. 26.2 sends it as longs (BitSet.toLongArray); 26.3 changed
// it to bytes (BitSet.toByteArray, lowest first, without trailing zero bytes).
func (v *version) writeBitSet(w *writer, m uint64) {
	if v.protocol < 777 {
		if m == 0 {
			w.varint(0)
			return
		}
		w.varint(1)
		w.i64(int64(m))
		return
	}
	n := (bits.Len64(m) + 7) / 8
	w.varint(int32(n))
	for i := range n {
		w.u8(byte(m >> (8 * i)))
	}
}
