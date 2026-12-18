package server

import (
	"math"
	"testing"
)

type parsedSection struct {
	blockCount int16
	bpe        byte
	palette    []int32
	longs      []uint64
	biome      int32
}

// state returns the block state at index i (y<<8 | z<<4 | x).
func (s parsedSection) state(i int) int32 {
	if s.bpe == 0 {
		return s.palette[0]
	}
	perLong := 64 / int(s.bpe)
	v := int32((s.longs[i/perLong] >> (uint(i%perLong) * uint(s.bpe))) & (1<<s.bpe - 1))
	if s.palette == nil {
		return v // direct
	}
	return s.palette[v]
}

func parseChunkPacket(t *testing.T, pkt []byte) (cx, cz int32, secs []parsedSection) {
	t.Helper()
	fs := splitFrames(t, pkt)
	if len(fs) != 1 || fs[0].id != defaultVersion.playID("minecraft:level_chunk_with_light") {
		t.Fatalf("not one chunk packet: %x", ids(fs))
	}
	r := newReader(fs[0].body)
	cx, cz = r.i32(), r.i32()
	r.varint() // heightmaps
	n := int(r.varint())
	data := newReader(fs[0].body[r.off : r.off+n])
	for range sectionCount {
		var s parsedSection
		s.blockCount = data.i16()
		data.i16() // fluids
		s.bpe = data.u8()
		switch {
		case s.bpe == 0:
			s.palette = []int32{data.varint()}
		case s.bpe <= 8:
			for range int(data.varint()) {
				s.palette = append(s.palette, data.varint())
			}
		}
		if s.bpe > 0 {
			perLong := 64 / int(s.bpe)
			for range (4096 + perLong - 1) / perLong {
				s.longs = append(s.longs, uint64(data.i64()))
			}
		}
		data.u8()
		s.biome = data.varint()
		secs = append(secs, s)
	}
	if data.err != nil || data.off != len(data.b) {
		t.Fatalf("chunk data: err %v, %d of %d bytes read", data.err, data.off, len(data.b))
	}
	return cx, cz, secs
}

func TestBlockNames(t *testing.T) {
	for name, want := range map[string]BlockState{"air": 0, "stone": 1, "minecraft:snow_block": 8598} {
		if got, ok := Block(name); !ok || got != want {
			t.Errorf("Block(%q) = %d, %v", name, got, ok)
		}
	}
	if _, ok := Block("no_such_block"); ok {
		t.Error("found an unknown block")
	}
}

func TestSetBlock(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	stone := MustBlock("stone")
	for _, c := range [][3]int{{0, 64, 0}, {-1, -64, -1}, {-17, 319, 33}} {
		w.SetBlock(c[0], c[1], c[2], stone)
		if w.Block(c[0], c[1], c[2]) != stone {
			t.Errorf("%v not set", c)
		}
	}
	w.SetBlock(0, 320, 0, stone) // above the world: ignored
	if w.Block(0, 320, 0) != Air {
		t.Error("set a block above the world")
	}
	w.SetBlock(0, 64, 0, Air)
	if w.Block(0, 64, 0) != Air || w.chunks[chunkPos{0, 0}] != nil {
		t.Error("removing a block did not update the count")
	}
}

func TestChunkEncoding(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	snow := MustBlock("snow_block")
	// chunk (0,0): a full layer at y=64 (section 8) -> indirect palette [air, snow]
	w.Fill(0, 64, 0, 15, 64, 15, snow)
	// chunk (1,0): a full section of stone -> single value
	w.Fill(16, 0, 0, 31, 15, 15, MustBlock("stone"))
	// chunk (2,0): 300 different states -> direct palette. They are stored as they are,
	// without SetBlock's shape update (which would change grass_block[snowy=true]).
	for i := range 300 {
		w.set(32+i%16, 64+i/256, (i/16)%16, BlockState(i+1))
	}

	cx, cz, secs := parseChunkPacket(t, w.chunkPacket(0, 0, defaultVersion))
	if cx != 0 || cz != 0 {
		t.Fatalf("chunk position %d,%d", cx, cz)
	}
	f := secs[8]
	if f.blockCount != 256 || f.bpe != 4 || len(f.palette) != 2 {
		t.Fatalf("floor section: %d blocks, bpe %d, palette %v", f.blockCount, f.bpe, f.palette)
	}
	if f.state(0) != int32(snow) || f.state(15<<4|15) != int32(snow) || f.state(1<<8) != 0 {
		t.Error("floor section contents")
	}
	for i, sec := range secs {
		if i != 8 && (sec.blockCount != 0 || sec.bpe != 0) {
			t.Errorf("section %d should be empty", i)
		}
		if sec.biome != defaultVersion.biomePlains {
			t.Errorf("section %d biome %d", i, sec.biome)
		}
	}

	_, _, secs = parseChunkPacket(t, w.chunkPacket(1, 0, defaultVersion))
	if s := secs[4]; s.bpe != 0 || s.palette[0] != 1 || s.blockCount != 4096 {
		t.Errorf("stone section: bpe %d palette %v count %d", s.bpe, s.palette, s.blockCount)
	}

	_, _, secs = parseChunkPacket(t, w.chunkPacket(2, 0, defaultVersion))
	d := secs[8]
	if d.bpe != byte(defaultVersion.stateBits) || d.palette != nil {
		t.Fatalf("direct section: bpe %d palette %d entries", d.bpe, len(d.palette))
	}
	for i := range 300 {
		if got := d.state(i); got != int32(i+1) {
			t.Fatalf("direct section index %d: %d", i, got)
		}
	}

	// the cache is dropped when a block changes
	before := w.chunkPacket(0, 0, defaultVersion)
	w.SetBlock(0, 64, 0, Air)
	if _, _, secs = parseChunkPacket(t, w.chunkPacket(0, 0, defaultVersion)); secs[8].blockCount != 255 || len(before) == 0 {
		t.Error("chunk packet not rebuilt after a change")
	}
}

func TestBlockChangeOnlyToViewers(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 2})
	p := addPlayer(s, "A")
	take(t, p.conn)
	s.world.SetBlock(0, 64, 0, MustBlock("stone"))
	if got := ids(take(t, p.conn)); len(got) != 1 || got[0] != defaultVersion.playID("minecraft:block_update") {
		t.Fatalf("block change in view: %x", got)
	}
	s.world.SetBlock(100, 64, 0, MustBlock("stone"))
	if got := take(t, p.conn); len(got) != 0 {
		t.Fatalf("sent a change out of view: %x", ids(got))
	}
}

func TestAngle8(t *testing.T) {
	cases := map[float32]int8{0: 0, 90: 64, 180: -128, 270: -64, 360: 0, -90: -64, 720: 0}
	for deg, want := range cases {
		if got := angle8(deg); got != want {
			t.Errorf("angle8(%v) = %d, want %d", deg, got, want)
		}
	}
}

// TestSignKeptOnOtherSign sends the text again when a sign becomes another kind of sign, since
// the client drops it with the old block, and not when only its facing changes.
func TestSignKeptOnOtherSign(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 1})
	p := addPlayer(s, "Ann")
	w := s.world
	w.SetBlock(1, 70, 2, MustBlock("oak_sign"))
	w.SetSign(1, 70, 2, Sign{Front: [4]Component{Text("hi")}})
	take(t, p.conn)
	blockChange, data := defaultVersion.playID("minecraft:block_update"), defaultVersion.playID("minecraft:block_entity_data")

	w.SetBlock(1, 70, 2, MustBlock("birch_sign"))
	if fs := take(t, p.conn); len(fs) != 2 || fs[0].id != blockChange || fs[1].id != data {
		t.Fatalf("other sign: %x", ids(fs))
	}
	if w.SignAt(1, 70, 2) == nil {
		t.Fatal("the text was dropped")
	}
	w.SetBlock(1, 70, 2, MustBlock("birch_sign[rotation=4]"))
	if fs := take(t, p.conn); len(fs) != 1 || fs[0].id != blockChange {
		t.Fatalf("turned sign: %x", ids(fs))
	}
	// in a batch the text follows the blocks
	w.SetBlocks([]BlockChange{{X: 1, Y: 70, Z: 2, Block: MustBlock("spruce_sign")}, {X: 1, Y: 71, Z: 2, Block: MustBlock("stone")}})
	if fs := take(t, p.conn); len(fs) != 2 || fs[1].id != data {
		t.Fatalf("batched sign: %x", ids(fs))
	}
}

// TestRayTraceBlockBadInput finds nothing for a ray that is not a number.
func TestRayTraceBlockBadInput(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	w.SetBlock(0, 64, 3, MustBlock("stone"))
	if _, _, z, _, _, ok := w.RayTraceBlock(0.5, 64.5, 0.5, 0, 0, 1, 10); !ok || z != 3 {
		t.Fatal("the ray missed the stone")
	}
	nan, inf := math.NaN(), math.Inf(1)
	for i, args := range [][7]float64{
		{nan, 64.5, 0.5, 0, 0, 1, 10},
		{0.5, 64.5, 0.5, 0, nan, 1, 10},
		{0.5, 64.5, inf, 0, 0, 1, 10},
		{0.5, 64.5, 0.5, 0, 0, -inf, 10},
		{0.5, 64.5, 0.5, 0, 0, 1, nan},
		{0.5, 64.5, 0.5, 0, 0, 1, inf},
		{0.5, 64.5, 0.5, 0, 0, 1, -1},
	} {
		x, y, z, face, dist, ok := w.RayTraceBlock(args[0], args[1], args[2], args[3], args[4], args[5], args[6])
		if ok || x != 0 || y != 0 || z != 0 || face != -1 || dist != 0 {
			t.Errorf("case %d: %d %d %d %d %v %v", i, x, y, z, face, dist, ok)
		}
	}
}

// TestSnapshotSignsCopied keeps a snapshot's sign text apart from the world's.
func TestSnapshotSignsCopied(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	w.SetBlock(1, 70, 2, MustBlock("oak_sign"))
	w.SetSign(1, 70, 2, Sign{Front: [4]Component{Text("old")}})
	snap := w.Snapshot()
	w.SignAt(1, 70, 2).Front[0]["text"] = "changed"
	if got := snap.Signs[0].Sign.Front[0].PlainText(); got != "old" {
		t.Fatalf("snapshot text %q", got)
	}
	w.Restore(snap)
	snap.Signs[0].Sign.Front[0]["text"] = "changed again"
	if got := w.SignAt(1, 70, 2).Front[0].PlainText(); got != "old" {
		t.Fatalf("restored text %q", got)
	}
}
