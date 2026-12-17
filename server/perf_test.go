package server

import (
	"bytes"
	"fmt"
	"math/bits"
	"sync"
	"testing"
)

// TestEmptySectionReleased lets go of a section, then of a chunk, once its blocks are gone.
func TestEmptySectionReleased(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	stone := MustBlock("stone")
	w.SetBlock(1, 64, 1, stone)  // section 8
	w.SetBlock(1, 100, 1, stone) // section 10
	c := w.chunks[chunkPos{0, 0}]
	if c == nil || c.sections[8] == nil || c.sections[10] == nil || c.solid[8] != 1 {
		t.Fatal("blocks not stored")
	}
	w.SetBlock(1, 64, 1, Air)
	if c.sections[8] != nil || c.solid[8] != 0 {
		t.Fatal("empty section kept")
	}
	if w.chunks[chunkPos{0, 0}] != c {
		t.Fatal("chunk with a block left was dropped")
	}
	w.SetBlock(1, 100, 1, Air)
	if _, ok := w.chunks[chunkPos{0, 0}]; ok {
		t.Fatal("empty chunk kept")
	}
	if w.Block(1, 100, 1) != Air || w.SectionHasBlocks(1, 100, 1) {
		t.Fatal("released chunk still reads as having blocks")
	}
	// a block with a derived shape counts like any other
	w.SetBlock(0, 64, 0, MustBlock("oak_fence"))
	w.SetBlock(0, 64, 0, Air)
	if len(w.chunks) != 0 || w.derivedBlocks != 0 {
		t.Fatalf("chunks %d derived %d after removing a fence", len(w.chunks), w.derivedBlocks)
	}
}

func TestSectionHasBlocks(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	w.SetBlock(-17, 63, 40, MustBlock("glass"))
	for _, c := range []struct {
		x, y, z int
		want    bool
	}{
		{-17, 63, 40, true},
		{-32, 48, 47, true}, // same section, other corner
		{-31, 64, 40, false},
		{-16, 63, 40, false},
		{-17, 63, 48, false},
		{-17, -100, 40, false},
		{-17, 400, 40, false},
	} {
		if got := w.SectionHasBlocks(c.x, c.y, c.z); got != c.want {
			t.Errorf("SectionHasBlocks(%d, %d, %d) = %v", c.x, c.y, c.z, got)
		}
	}
}

// TestChunkCache caches the light and packets of chunks with blocks in or around them, and
// only those, and drops them when the blocks around change.
func TestChunkCache(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	w.SetBlock(15, 64, 15, MustBlock("glowstone"))
	for _, v := range versions {
		for _, pos := range []chunkPos{{0, 0}, {1, 0}, {1, 1}, {-1, -1}, {5, 5}, {-7, 3}} {
			got := w.chunkPacket(pos.x, pos.z, v)
			var l *chunkLight
			if w.blocksNear(pos) {
				l = w.light(pos.x, pos.z)
			}
			if want := w.buildChunkPacket(pos.x, pos.z, v, l); !bytes.Equal(got, want) {
				t.Fatalf("%s: chunk %v differs from a fresh build", v.name, pos)
			}
			if len(got) != cap(got) {
				t.Fatal("chunk packet shares a larger buffer")
			}
		}
	}
	if w.cache[chunkPos{1, 1}] == nil || w.cache[chunkPos{-1, -1}] == nil {
		t.Fatal("chunks next to blocks not cached")
	}
	if _, ok := w.cache[chunkPos{5, 5}]; ok {
		t.Fatal("a chunk with nothing around it was cached")
	}
	cached := w.chunkPacket(1, 1, defaultVersion)
	if again := w.chunkPacket(1, 1, defaultVersion); &again[0] != &cached[0] {
		t.Fatal("cached packet not reused")
	}
	w.SetBlock(15, 65, 15, MustBlock("stone"))
	if w.cache[chunkPos{1, 1}] != nil || w.cache[chunkPos{0, 0}] != nil {
		t.Fatal("cache kept after a change next to it")
	}
	w.chunkPacket(1, 1, defaultVersion)
	w.SetBlock(15, 66, 15, MustBlock("stone"))
	if w.cache[chunkPos{1, 1}] != nil {
		t.Fatal("cache made after a change kept after the next one")
	}
	w.SetBlock(15, 64, 15, Air)
	w.SetBlock(15, 65, 15, Air)
	w.SetBlock(15, 66, 15, Air)
	w.chunkPacket(1, 1, defaultVersion)
	if len(w.chunks) != 0 || len(w.cache) != 0 {
		t.Fatalf("%d chunks and %d cached chunks left in an empty world", len(w.chunks), len(w.cache))
	}
	// text of a sign standing in an empty chunk is still sent
	w.SetSign(100, 64, 100, Sign{Front: [4]Component{Text("x")}})
	if got, want := w.chunkPacket(6, 6, defaultVersion), w.buildChunkPacket(6, 6, defaultVersion, nil); !bytes.Equal(got, want) || len(got) <= len(w.chunkPacket(7, 7, defaultVersion)) {
		t.Fatal("empty chunk with sign text differs")
	}
}

// TestPrepareChunk works out the light and packets that sending the chunk then reuses.
func TestPrepareChunk(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	w.PrepareChunk(0, 0) // nothing there: nothing kept
	if len(w.cache) != 0 {
		t.Fatal("an empty chunk was prepared")
	}
	w.Fill(0, 60, 0, 15, 64, 15, MustBlock("stone"))
	a := addPlayerVer(s, "A", versions[0])
	w.SetBlock(1, 65, 1, MustBlock("glowstone"))
	w.PrepareChunk(0, 0)
	c := w.cache[chunkPos{0, 0}]
	if c == nil || c.light == nil || c.packet[0] == nil || c.packet[defaultVersion.packetIndex] != nil {
		t.Fatalf("prepared %+v", c)
	}
	if got := w.chunkPacket(0, 0, a.ver); &got[0] != &c.packet[0][0] {
		t.Fatal("prepared packet not used")
	}
	if fmt.Sprint(*c.light) != fmt.Sprint(*w.light(0, 0)) {
		t.Fatal("prepared light differs")
	}
}

// TestLightCache keeps LightAt and the chunk packets in step with block changes.
func TestLightCache(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	w.Fill(-32, 64, -32, 47, 64, 47, MustBlock("stone"))
	if sky, _ := w.LightAt(5, 63, 5); sky != 0 {
		t.Fatalf("sky light under a roof = %d", sky)
	}
	w.SetBlock(5, 62, 5, MustBlock("glowstone"))
	if _, bl := w.LightAt(5, 61, 5); bl != 14 {
		t.Fatalf("block light next to glowstone = %d", bl)
	}
	// the neighbour's light is cached and dropped by a change in the next chunk
	if _, bl := w.LightAt(16, 62, 5); bl != 4 {
		t.Fatalf("block light in the next chunk = %d", bl)
	}
	w.SetBlock(5, 62, 5, Air)
	if _, bl := w.LightAt(16, 62, 5); bl != 0 {
		t.Fatalf("block light in the next chunk after removing the light = %d", bl)
	}
	if _, bl := w.LightAt(5, 61, 5); bl != 0 {
		t.Fatalf("block light after removing the light = %d", bl)
	}
	c := w.cache[chunkPos{0, 0}]
	l := w.light(0, 0)
	if c == nil || c.light == nil || fmt.Sprint(*c.light) != fmt.Sprint(*l) {
		t.Fatal("cached light differs from a fresh one")
	}
}

// TestSetBlocks sends one packet per section and does what SetBlock does for each block.
func TestSetBlocks(t *testing.T) {
	m := &tickTestModule{}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	s := ts.Server
	var players []*Player
	for i, v := range versions {
		players = append(players, addPlayerVer(s, fmt.Sprint("P", i), v))
	}
	for _, p := range players {
		take(t, p.conn)
	}
	stone, fence := MustBlock("stone"), MustBlock("oak_fence")
	s.world.SetBlocks([]BlockChange{
		{0, 64, 0, fence}, {1, 64, 0, fence}, {2, 64, 0, fence}, // one section
		{-3, 64, -3, stone}, // alone in its section
		{2, 64, 0, fence},   // no change
	})
	// the same events as SetBlock one block after another
	ref := &tickTestModule{}
	rs, err := NewTestServer(Config{}, ref)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []BlockChange{{0, 64, 0, fence}, {1, 64, 0, fence}, {2, 64, 0, fence}, {-3, 64, -3, stone}, {2, 64, 0, fence}} {
		rs.World().SetBlock(c.X, c.Y, c.Z, c.Block)
	}
	if fmt.Sprint(m.changes) != fmt.Sprint(ref.changes) {
		t.Fatalf("block change events %v, want %v", m.changes, ref.changes)
	}
	if east, _ := s.world.Block(1, 64, 0).Property("east"); east != "true" {
		t.Fatal("fence shapes not derived")
	}
	for _, p := range players {
		v := p.ver
		fs := take(t, p.conn)
		if len(fs) != 2 || fs[0].id != v.playID("minecraft:section_blocks_update") || fs[1].id != v.playID("minecraft:block_update") {
			t.Fatalf("%s: want section update then block update, got %x", v.name, ids(fs))
		}
		r := newReader(fs[0].body)
		pos := r.i64()
		sx, sy, sz := int32(pos>>42), int32(pos<<44>>44), int32(pos<<22>>42)
		if sx != 0 || sy != 4 || sz != 0 {
			t.Fatalf("%s: section %d %d %d", v.name, sx, sy, sz)
		}
		n := int(r.varint())
		if n != 3 {
			t.Fatalf("%s: %d blocks", v.name, n)
		}
		for i := range n {
			e := readVarlong(r)
			state, x, z, y := e>>12, int(e>>8&15), int(e>>4&15), int(e&15)
			if y != 0 || z != 0 || x != i {
				t.Fatalf("%s: block %d at %d %d %d", v.name, i, x, y, z)
			}
			if want := int64(v.block(s.world.Block(x, 64, z))); state != want {
				t.Fatalf("%s: block %d state %d, want %d", v.name, i, state, want)
			}
		}
		if r.err != nil || r.off != len(fs[0].body) {
			t.Fatalf("%s: section update: %v, %d of %d bytes", v.name, r.err, r.off, len(fs[0].body))
		}
		r = newReader(fs[1].body)
		r.i64()
		if BlockState(r.varint()) != BlockState(v.block(stone)) {
			t.Fatalf("%s: single block update state", v.name)
		}
	}
	// a neighbour whose shape changes goes in the same batch
	s.world.SetBlocks([]BlockChange{{3, 64, 0, stone}, {-3, 64, -3, Air}})
	fs := take(t, players[2].conn)
	if len(fs) != 2 || fs[0].id != defaultVersion.playID("minecraft:section_blocks_update") {
		t.Fatalf("want the stone and the fence it connects in one packet, got %x", ids(fs))
	}
}

// TestSectionBlocksPacketNegative packs negative section coordinates as vanilla's SectionPos.
func TestSectionBlocksPacketNegative(t *testing.T) {
	for _, v := range versions {
		var sec section
		var changed [64]uint64
		i := 15<<4 | 15 // -17, -64, -33 in section -2, -4, -3
		sec.blocks[i] = uint16(MustBlock("stone"))
		changed[i>>6] |= 1 << (i & 63)
		pkt := v.sectionBlocksPacket(sectionKey{-2, -4, -3}, &changed, 1, &sec)
		fs := splitFrames(t, pkt)
		r := newReader(fs[0].body)
		pos := r.i64()
		if x, y, z := pos>>42, pos<<44>>44, pos<<22>>42; x != -2 || y != -4 || z != -3 {
			t.Fatalf("%s: section %d %d %d", v.name, x, y, z)
		}
		r.varint()
		e := readVarlong(r)
		if e&0xfff != (15<<8 | 15<<4 | 0) {
			t.Fatalf("%s: relative position %#x", v.name, e&0xfff)
		}
	}
}

func readVarlong(r *reader) int64 {
	var v uint64
	for s := uint(0); s < 70; s += 7 {
		b := r.u8()
		v |= uint64(b&0x7f) << s
		if b&0x80 == 0 {
			break
		}
	}
	return int64(v)
}

// TestPacketBuffers builds packets on many goroutines: each must own its bytes (run with -race).
func TestPacketBuffers(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 2000 {
				n := (g*7919 + i*131) % 3000
				pkt := buildPacket(int32(i%200), func(w *writer) {
					for j := range n {
						w.u8(byte(g + j))
					}
				})
				if len(pkt) != cap(pkt) {
					t.Error("packet shares a larger buffer")
					return
				}
				fs := splitFrames(t, pkt)
				if len(fs) != 1 || fs[0].id != int32(i%200) || len(fs[0].body) != n {
					t.Error("bad packet")
					return
				}
				for j, b := range fs[0].body {
					if b != byte(g+j) {
						t.Error("packet changed after it was built")
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	big := buildPacket(1, func(w *writer) { w.b = append(w.b, make([]byte, 300000)...) })
	if fs := splitFrames(t, big); len(fs[0].body) != 300000 {
		t.Fatal("large packet")
	}
	if a, b := packet(5, []byte{1, 2}, []byte{3}), framePacket([]byte{5, 1, 2, 3}); !bytes.Equal(a, b) || len(a) != cap(a) {
		t.Fatalf("packet %x, framePacket %x", a, b)
	}
}

// TestBroadcastMoveCombines sends a move with a rotation in one packet and skips what the
// others already have.
func TestBroadcastMoveCombines(t *testing.T) {
	for _, v := range versions {
		s := newTestServer(t, Config{})
		a := addPlayer(s, "A")
		b := addPlayerVer(s, "B", v)
		take(t, b.conn)
		moveRot, move, look, head := v.playID("minecraft:move_entity_pos_rot"), v.playID("minecraft:move_entity_pos"),
			v.playID("minecraft:move_entity_rot"), v.playID("minecraft:rotate_head")
		step := func(e event, want ...int32) []frame {
			t.Helper()
			e.p = a
			s.handle(e)
			fs := take(t, b.conn)
			if fmt.Sprint(ids(fs)) != fmt.Sprint(want) {
				t.Fatalf("%s: sent %x, want %x", v.name, ids(fs), want)
			}
			return fs
		}
		fs := step(event{kind: evMove, x: a.x + 1, y: a.y, z: a.z, yaw: 90, pitch: 10, hasPos: true, hasRot: true}, moveRot, head)
		r := newReader(fs[0].body)
		if r.varint() != a.eid {
			t.Fatalf("%s: entity id", v.name)
		}
		if v.protocol >= 777 {
			r.varint()
		}
		if dx, dy, dz := r.i16(), r.i16(), r.i16(); dx != 4096 || dy != 0 || dz != 0 {
			t.Fatalf("%s: moved %d %d %d", v.name, dx, dy, dz)
		}
		if yaw, pitch := r.i8(), r.i8(); yaw != angle8(90) || pitch != angle8(10) {
			t.Fatalf("%s: rotation %d %d", v.name, yaw, pitch)
		}
		if v.protocol < 777 {
			r.bool()
		}
		if r.err != nil || r.off != len(fs[0].body) {
			t.Fatalf("%s: move and rotation: %v, %d of %d bytes", v.name, r.err, r.off, len(fs[0].body))
		}
		step(event{kind: evMove, x: a.x, y: a.y, z: a.z, yaw: 90.1, pitch: 10, hasPos: true, hasRot: true})
		step(event{kind: evMove, x: a.x + 0.5, y: a.y, z: a.z, yaw: 90, pitch: 10, hasPos: true, hasRot: true}, move)
		step(event{kind: evLook, yaw: 90, pitch: 40, hasRot: true}, look)
		step(event{kind: evLook, yaw: 120, pitch: 40, hasRot: true}, look, head)
		// a tiny move is not sent but adds up
		step(event{kind: evMove, x: a.x + 0.0001, y: a.y, z: a.z, hasPos: true})
		step(event{kind: evMove, x: a.x + 0.0001, y: a.y, z: a.z, hasPos: true}, move)
		// a teleport syncs the rotation: the same one is not sent again
		a.Teleport(a.Location())
		s.handle(event{kind: evTeleportConfirm, p: a, teleportID: a.tid})
		take(t, b.conn)
		step(event{kind: evLook, yaw: 120, pitch: 40, hasRot: true})
		step(event{kind: evLook, yaw: 150, pitch: 40, hasRot: true}, look, head)
		// a teleport that turns the player turns the head too, which 26.4 syncs with it
		a.Teleport(Location{X: a.x, Y: a.y, Z: a.z, Yaw: 10, Pitch: 40})
		want := []int32{v.playID("minecraft:entity_position_sync")}
		if v.protocol < 778 {
			want = append(want, head)
		}
		if got := ids(take(t, b.conn)); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s: teleport sent %x, want %x", v.name, got, want)
		}
	}
}

// TestEntityFlagsUnchanged sends no metadata for a flag set to what it already is.
func TestEntityFlagsUnchanged(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 0.5, Y: 65, Z: 0.5})
	take(t, p.conn)
	meta := defaultVersion.playID("minecraft:set_entity_data")
	count := func() int {
		n := 0
		for _, f := range take(t, p.conn) {
			if f.id == meta {
				n++
			}
		}
		return n
	}
	e.SetGlowing(true)
	e.SetInvisible(true)
	e.SetSilent(true)
	e.SetArmorStand(true, false)
	if n := count(); n != 4 {
		t.Fatalf("%d metadata packets for 4 changes", n)
	}
	e.SetGlowing(true)
	e.SetInvisible(true)
	e.SetSilent(true)
	e.SetArmorStand(true, false)
	e.SetGravity(true)
	if n := count(); n != 0 {
		t.Fatalf("%d metadata packets with nothing changed", n)
	}
	if !e.physics {
		t.Fatal("SetGravity(true) did not turn on physics")
	}
	e.SetGravity(false)
	if n := count(); n != 1 || !e.noGravity {
		t.Fatalf("SetGravity(false): %d packets", n)
	}
}

// TestBossBarUnchanged sends no update for a value set to what it already is, and the same
// bytes to players on the same version.
func TestBossBarUnchanged(t *testing.T) {
	s := newTestServer(t, Config{})
	a, b := addPlayer(s, "A"), addPlayer(s, "B")
	bar := NewBossBar(Text("x"), 0.5, "red", "progress")
	bar.AddPlayer(a)
	bar.AddPlayer(b)
	take(t, a.conn)
	take(t, b.conn)
	bar.SetProgress(0.5)
	bar.SetTitle(Text("x"))
	bar.SetStyle("red", "progress")
	bar.SetProgress(2) // clamped to 1: a change
	bar.SetProgress(1)
	if fs := take(t, a.conn); len(fs) != 1 {
		t.Fatalf("%d boss bar packets, want 1", len(fs))
	}
	take(t, b.conn)
	title := bar.Title()
	title["text"] = "y" // changed in place: still a change
	bar.SetTitle(title)
	bar.SetTitle(Translate("a.b"))
	bar.SetStyle("blue", "progress")
	if fs := take(t, a.conn); len(fs) != 3 {
		t.Fatalf("%d boss bar packets, want 3", len(fs))
	}
	take(t, b.conn)
	bar.SetProgress(0.25)
	pa, pb := pop(a.conn), pop(b.conn)
	if &pa[0] != &pb[0] {
		t.Fatal("boss bar packet built once per player")
	}
}

// TestWorldEffectsShared builds a world sound or particle once per version.
func TestWorldEffectsShared(t *testing.T) {
	s := newTestServer(t, Config{})
	a, b := addPlayer(s, "A"), addPlayer(s, "B")
	c := addPlayerVer(s, "C", versions[0])
	far := addPlayer(s, "D")
	far.x = 1000
	for _, p := range []*Player{a, b, c, far} {
		take(t, p.conn)
	}
	s.world.PlaySound("minecraft:block.note_block.pling", "master", 0, 65, 0, 1, 1)
	pa, pb, pc := pop(a.conn), pop(b.conn), pop(c.conn)
	if &pa[0] != &pb[0] {
		t.Fatal("sound built once per player")
	}
	if got := splitFrames(t, pc)[0].id; got != versions[0].playID("minecraft:sound") {
		t.Fatalf("26.2 sound packet id %d", got)
	}
	if len(take(t, far.conn)) != 0 {
		t.Fatal("a far player heard the sound")
	}
	if got := a.sounds; len(got) != 1 || got[0] != "block.note_block.pling" {
		t.Fatalf("sounds %v", got)
	}
	s.world.SpawnParticle(Particle{Name: "flame", X: 0, Y: 65, Z: 0, Count: 3})
	pa, pb = pop(a.conn), pop(b.conn)
	if &pa[0] != &pb[0] {
		t.Fatal("particle built once per player")
	}
	if len(take(t, c.conn)) != 1 || len(take(t, far.conn)) != 0 {
		t.Fatal("particle sent to the wrong players")
	}
}

// TestEntityPacketsShared sends players on the same version the same bytes.
func TestEntityPacketsShared(t *testing.T) {
	s := newTestServer(t, Config{})
	a, b := addPlayer(s, "A"), addPlayer(s, "B")
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 0.5, Y: 65, Z: 0.5})
	take(t, a.conn)
	take(t, b.conn)
	for name, f := range map[string]func(){
		"meta":      func() { e.SetGlowing(!e.glowing) },
		"teleport":  func() { e.Teleport(Location{X: 1, Y: 65, Z: 1}) },
		"velocity":  func() { e.SetVelocity(0, 1, 0) },
		"equipment": func() { e.SetEquipment(-1, ItemStack{Type: MustItem("stone"), Count: 1}) },
	} {
		f()
		pa, pb := pop(a.conn), pop(b.conn)
		if &pa[0] != &pb[0] {
			t.Fatalf("%s built once per player", name)
		}
		take(t, a.conn)
		take(t, b.conn)
	}
}

// TestQuitForgetsPlayer drops what others keep about a player who left.
func TestQuitForgetsPlayer(t *testing.T) {
	s := newTestServer(t, Config{})
	a, b := addPlayer(s, "A"), addPlayer(s, "B")
	b.HidePlayer(a)
	b.SetBelowName(Text("hp"))
	b.SetBelowNameScore("A", 5)
	b.SetBelowNameScore("zombie", 3)
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 0.5, Y: 65, Z: 0.5})
	e.ShowOnlyTo(a, b)
	f := s.world.SpawnEntity(KindArmorStand, Location{X: 0.5, Y: 65, Z: 0.5})
	f.HideFrom(a)
	s.handle(event{kind: evQuit, p: a})
	if b.hidden[a.eid] || len(b.hidden) != 0 {
		t.Fatal("hidden keeps the player who left")
	}
	if _, ok := b.belowName.scores["A"]; ok || b.belowName.scores["zombie"] != 3 {
		t.Fatalf("below-name scores %v", b.belowName.scores)
	}
	if e.viewers[a.eid] || !e.viewers[b.eid] || len(e.viewers) != 1 {
		t.Fatalf("viewers %v", e.viewers)
	}
	if len(f.hiddenFrom) != 0 {
		t.Fatalf("hiddenFrom %v", f.hiddenFrom)
	}
}

// TestWriteSectionPalettes checks the palette choices against the bits per entry vanilla reads.
func TestWriteSectionPalettes(t *testing.T) {
	for _, n := range []int{1, 2, 16, 17, 256, 257, 4096} {
		var sec section
		for i := range sec.blocks {
			sec.blocks[i] = uint16(1 + i%n)
		}
		for _, v := range versions {
			w := newWriter()
			writeSection(w, &sec, 4096, v)
			r := newReader(w.b)
			r.i16()
			r.i16()
			bpe := int(r.u8())
			// states that an older version does not have are sent as one it has
			distinct := map[uint16]bool{}
			for _, b := range sec.blocks {
				distinct[uint16(v.block(BlockState(b)))] = true
			}
			k := len(distinct)
			want := 0
			switch {
			case k == 1:
			case k <= 256:
				want = max(4, bits.Len(uint(k-1)))
			default:
				want = v.stateBits
			}
			if bpe != want {
				t.Fatalf("%s: %d states sent with %d bits, want %d", v.name, k, bpe, want)
			}
		}
	}
}

func BenchmarkChunkLight(b *testing.B) {
	s, err := NewTestServer(Config{})
	if err != nil {
		b.Fatal(err)
	}
	w := s.World()
	w.Fill(0, 60, 0, 47, 64, 47, MustBlock("stone"))
	w.SetBlock(20, 65, 20, MustBlock("glowstone"))
	b.ReportAllocs()
	for b.Loop() {
		w.light(1, 1)
	}
}
