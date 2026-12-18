package server

import (
	"fmt"
	"io"
	"testing"
	"time"
)

func TestBlockLightData(t *testing.T) {
	for _, c := range []struct {
		block          string
		emission, damp int
	}{
		{"air", 0, 0}, {"stone", 0, 15}, {"glass", 0, 0}, {"water", 0, 1}, {"oak_leaves", 0, 1},
		{"lantern", 15, 0}, {"sea_lantern", 15, 15}, {"glowstone", 15, 15}, {"torch", 14, 0},
		{"redstone_lamp[lit=false]", 0, 15}, {"redstone_lamp[lit=true]", 15, 15},
	} {
		b := MustBlock(c.block)
		if b.LightEmission() != c.emission || b.lightDampening() != c.damp {
			t.Errorf("%s: emission %d dampening %d, want %d %d", c.block, b.LightEmission(), b.lightDampening(), c.emission, c.damp)
		}
	}
}

// parsedLight is the light part of a chunk packet, by packet section index.
type parsedLight struct {
	sky, block      map[int][]byte
	darkSky, darkBl uint64
}

func (l parsedLight) at(levels map[int][]byte, dark uint64, x, y, z int) (int, bool) {
	si := (y-worldMinY)>>4 + 1
	if dark&(1<<si) != 0 {
		return 0, true
	}
	arr, ok := levels[si]
	if !ok {
		return 0, false
	}
	i := (y&15)<<8 | (z&15)<<4 | x&15
	return int(arr[i>>1]>>(4*(i&1))) & 15, true
}

func readLight(t *testing.T, r *reader, v *version) parsedLight {
	t.Helper()
	bitset := func() uint64 {
		n := int(r.varint())
		var m uint64
		for i := range n {
			if v.protocol < 777 {
				if x := uint64(r.i64()); i == 0 {
					m = x
				} else if x != 0 {
					t.Fatal("light mask beyond 64 sections")
				}
				continue
			}
			b := r.u8()
			if i == n-1 && b == 0 {
				t.Fatal("bit set with a trailing zero byte")
			}
			if i < 8 {
				m |= uint64(b) << (8 * i)
			} else if b != 0 {
				t.Fatal("light mask beyond 64 sections")
			}
		}
		return m
	}
	skyMask, blockMask := bitset(), bitset()
	l := parsedLight{sky: map[int][]byte{}, block: map[int][]byte{}, darkSky: bitset(), darkBl: bitset()}
	for _, c := range []struct {
		mask uint64
		into map[int][]byte
	}{{skyMask, l.sky}, {blockMask, l.block}} {
		n := int(r.varint())
		got := 0
		for i := 0; i < sectionCount+2; i++ {
			if c.mask&(1<<i) == 0 {
				continue
			}
			if size := r.varint(); size != 2048 {
				t.Fatalf("light array of %d bytes", size)
			}
			c.into[i] = append([]byte(nil), r.b[r.off:r.off+2048]...)
			r.off += 2048
			got++
		}
		if got != n {
			t.Fatalf("light arrays %d, mask has %d", n, got)
		}
	}
	return l
}

// chunkLightOf sends a chunk and reads its light back.
func chunkLightOf(t *testing.T, w *World, v *version, cx, cz int32) parsedLight {
	t.Helper()
	fs := splitFrames(t, w.chunkPacket(cx, cz, v))
	if len(fs) != 1 || fs[0].id != v.playID("minecraft:level_chunk_with_light") {
		t.Fatalf("not one chunk packet: %x", ids(fs))
	}
	body := fs[0].body
	r := newReader(body)
	r.i32()
	r.i32()
	r.varint()
	r.off += int(r.varint())
	if n := r.varint(); n != 0 {
		t.Fatalf("%d block entities", n)
	}
	l := readLight(t, r, v)
	expectEnd(t, r, v.name+" chunk light")
	return l
}

func TestChunkLight(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 1})
	w := s.world

	// a chunk with nothing around it is left to the client's full sky light
	if l := chunkLightOf(t, w, defaultVersion, 0, 0); len(l.sky) != 0 || len(l.block) != 0 || l.darkSky != 0 {
		t.Fatalf("empty chunk light: %+v", l)
	}

	// a stone floor over the 3x3 chunks around (0, 0) with a lantern on it and glass in it
	for x := -16; x < 32; x++ {
		for z := -16; z < 32; z++ {
			w.set(x, 64, z, MustBlock("stone"))
		}
	}
	w.set(8, 65, 8, MustBlock("lantern"))
	w.set(3, 64, 3, MustBlock("glass"))
	l := chunkLightOf(t, w, defaultVersion, 0, 0)
	for _, v := range versions {
		if got := chunkLightOf(t, w, v, 0, 0); fmt.Sprint(got) != fmt.Sprint(l) {
			t.Errorf("%s reads other light than %s", v.name, defaultVersion.name)
		}
	}
	sky := func(x, y, z int) int {
		t.Helper()
		v, ok := l.at(l.sky, l.darkSky, x, y, z)
		if !ok {
			t.Fatalf("no sky light at %d %d %d", x, y, z)
		}
		return v
	}
	block := func(x, y, z int) int {
		v, _ := l.at(l.block, 0, x, y, z)
		return v
	}
	for _, c := range []struct {
		x, y, z, want int
	}{
		{5, 65, 5, 15}, {5, 79, 5, 15}, // open sky above the floor
		{5, 64, 5, 0},                  // inside the stone
		{12, 62, 12, 0},                // under the floor, far from any opening
		{3, 63, 3, 15},                 // straight under the glass
		{4, 63, 3, 14}, {3, 62, 5, 13}, // spreading out from under the glass
	} {
		if got := sky(c.x, c.y, c.z); got != c.want {
			t.Errorf("sky light at %d %d %d: %d, want %d", c.x, c.y, c.z, got, c.want)
		}
	}
	for _, c := range []struct {
		x, y, z, want int
	}{
		{8, 65, 8, 15}, {9, 65, 8, 14}, {8, 66, 10, 12}, {8, 64, 9, 0}, {8, 63, 8, 0},
	} {
		if got := block(c.x, c.y, c.z); got != c.want {
			t.Errorf("block light at %d %d %d: %d, want %d", c.x, c.y, c.z, got, c.want)
		}
	}

	// light from the next chunk counts, and a change there rebuilds this chunk's packet
	w.set(20, 65, 8, MustBlock("lantern"))
	l = chunkLightOf(t, w, defaultVersion, 0, 0)
	if got := block(15, 65, 8); got != 10 {
		t.Errorf("block light from the next chunk: %d, want 10", got)
	}
}

func TestWriteBitSet(t *testing.T) {
	for _, c := range []struct {
		protocol int32
		mask     uint64
		want     []byte
	}{
		{776, 0, []byte{0}},
		{776, 0x700, []byte{1, 0, 0, 0, 0, 0, 0, 7, 0}},
		{777, 0, []byte{0}},
		{777, 0x700, []byte{2, 0, 7}},
		{778, 1 << 25, []byte{4, 0, 0, 0, 2}},
	} {
		w := newWriter()
		(&version{protocol: c.protocol}).writeBitSet(w, c.mask)
		if fmt.Sprint(w.b) != fmt.Sprint(c.want) {
			t.Errorf("protocol %d mask %#x: %v, want %v", c.protocol, c.mask, w.b, c.want)
		}
	}
}

func TestLightAt(t *testing.T) {
	s := &Server{cfg: Config{ViewDistance: 4}, log: &Logger{out: io.Discard, now: time.Now}}
	s.world = newWorld(s)
	w := s.world
	if sky, block := w.LightAt(0, 64, 0); sky != 15 || block != 0 {
		t.Fatalf("empty world light = %d, %d", sky, block)
	}
	w.SetBlock(0, 70, 0, MustBlock("stone"))
	if sky, _ := w.LightAt(0, 69, 0); sky >= 15 {
		t.Fatalf("under stone sky light = %d", sky)
	}
	w.SetBlock(5, 64, 5, MustBlock("lantern"))
	if _, block := w.LightAt(5, 64, 5); block != 15 {
		t.Fatalf("lantern block light = %d", block)
	}
}

// TestLightAtUnderRoof reads the sky light below the lowest section sent as the light of the
// bottom of the section above it, not as open sky.
func TestLightAtUnderRoof(t *testing.T) {
	s := &Server{cfg: Config{ViewDistance: 4}, log: &Logger{out: io.Discard, now: time.Now}}
	s.world = newWorld(s)
	w := s.world
	w.Fill(-16, 100, -16, 31, 100, 31, MustBlock("stone"))
	for _, y := range []int{99, 80, 50, 0, -64} {
		if sky, _ := w.LightAt(5, y, 5); sky != 0 {
			t.Errorf("sky light under the roof at y %d = %d", y, sky)
		}
	}
	if sky, _ := w.LightAt(5, 101, 5); sky != 15 {
		t.Errorf("sky light above the roof = %d", sky)
	}
	// a single block shades only its column, a little
	w.Fill(-16, 100, -16, 31, 100, 31, Air)
	w.SetBlock(5, 100, 5, MustBlock("stone"))
	if a, b := w.LightAt(5, 20, 5); a != 14 || b != 0 {
		t.Errorf("sky light far under one block = %d", a)
	}
}
