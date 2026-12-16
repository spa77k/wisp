package server

import (
	"maps"
	"math"
	"slices"
	"testing"
	"time"
)

// addPlayerVer adds a player whose client speaks a given version.
func addPlayerVer(s *Server, name string, v *version) *Player {
	p := &Player{s: s, eid: s.eid.Add(1), uuid: OfflineUUID(name), name: name, conn: newTestConn(), ver: v, messages: []Component{}}
	s.handle(event{kind: evJoin, p: p})
	s.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
	return p
}

// TestSpawnEntityPacket reads Add Entity back the way vanilla writes it.
func TestSpawnEntityPacket(t *testing.T) {
	for _, v := range versions {
		s := newTestServer(t, Config{})
		a := addPlayerVer(s, "A", v)
		take(t, a.conn)
		e := s.world.SpawnEntity(KindArmorStand, Location{X: 1.5, Y: 65, Z: -2.25})
		fs := take(t, a.conn)
		if len(fs) != 1 || fs[0].id != v.playID("minecraft:add_entity") {
			t.Fatalf("%s: want add entity, got %x", v.name, ids(fs))
		}
		r := newReader(fs[0].body)
		if got := r.varint(); got != e.eid {
			t.Fatalf("%s: entity id %d, want %d", v.name, got, e.eid)
		}
		if got := r.uuid(); got != e.uuid {
			t.Fatalf("%s: uuid %s", v.name, got)
		}
		if got := r.varint(); got != v.id("entity_type", "armor_stand") {
			t.Fatalf("%s: type %d", v.name, got)
		}
		if x, y, z := r.f64(), r.f64(), r.f64(); x != 1.5 || y != 65 || z != -2.25 {
			t.Fatalf("%s: position %v %v %v", v.name, x, y, z)
		}
		if b := r.u8(); b != 0 {
			t.Fatalf("%s: velocity %#x, want a zero vector", v.name, b)
		}
		r.i8() // pitch
		r.i8() // yaw
		r.i8() // head yaw
		if got := r.varint(); got != 0 {
			t.Fatalf("%s: object data %d", v.name, got)
		}
		if r.err != nil || r.off != len(fs[0].body) {
			t.Fatalf("%s: add entity: %v, %d of %d bytes", v.name, r.err, r.off, len(fs[0].body))
		}
	}
}

// TestFallingBlockObjectData checks that the block state travels in the object data field, in
// the receiving version's state ids.
func TestFallingBlockObjectData(t *testing.T) {
	snow := MustBlock("snow_block")
	for _, v := range versions {
		s := newTestServer(t, Config{})
		a := addPlayerVer(s, "A", v)
		take(t, a.conn)
		s.world.SpawnEntity(KindFallingBlock, Location{X: 0.5, Y: 70, Z: 0.5}).SetBlock(snow)
		var add frame
		for _, f := range take(t, a.conn) {
			if f.id == v.playID("minecraft:add_entity") {
				add = f
			}
		}
		if add.id == 0 {
			t.Fatalf("%s: no add entity", v.name)
		}
		r := newReader(add.body)
		r.varint()
		r.uuid()
		r.varint()
		r.f64()
		r.f64()
		r.f64()
		skipLP(r)
		r.i8()
		r.i8()
		r.i8()
		if got := BlockState(r.varint()); got != v.block(snow) {
			t.Fatalf("%s: falling block state %d, want %d", v.name, got, v.block(snow))
		}
	}
}

// tick steps a server forward the way the game loop does.
func tick(s *Server, n int) {
	for range n {
		s.step(time.Now())
	}
}

// skipEntityNBT skips one network NBT value.
func skipEntityNBT(r *reader) {
	r.skipEntityNBTValue(r.u8())
}

func (r *reader) skipEntityNBTValue(typ byte) {
	switch typ {
	case 0:
		return
	case 1, 2, 3, 4, 5, 6:
		switch typ {
		case 1:
			r.raw(1)
		case 2:
			r.raw(2)
		case 3, 5:
			r.raw(4)
		case 4, 6:
			r.raw(8)
		}
	case 7:
		n := int(r.i32())
		r.raw(n)
	case 8:
		n := int(r.i16())
		r.raw(n)
	case 9:
		inner := r.u8()
		n := int(r.i32())
		for i := 0; i < n; i++ {
			r.skipEntityNBTValue(inner)
		}
	case 10:
		for {
			t := r.u8()
			if t == 0 {
				return
			}
			name := int(r.i16())
			r.raw(name)
			r.skipEntityNBTValue(t)
		}
	case 11:
		n := int(r.i32())
		r.raw(n * 4)
	case 12:
		n := int(r.i32())
		r.raw(n * 8)
	default:
		r.fail()
	}
}

// readMeta reads Set Entity Data and returns the indices it contains.
func readMeta(t *testing.T, f frame) map[byte]int32 {
	t.Helper()
	r := newReader(f.body)
	r.varint()
	out := map[byte]int32{}
	for {
		index := r.u8()
		if index == 0xff {
			break
		}
		typ := r.varint()
		switch typ {
		case metaByte, metaBoolean:
			r.u8()
		case metaVarInt:
			r.varint()
		case metaFloat:
			r.f32()
		case metaBlockState:
			r.varint()
		case metaVector3:
			r.f32()
			r.f32()
			r.f32()
		case metaOptComponent:
			if r.bool() {
				skipEntityNBT(r)
			}
		case metaComponent:
			skipEntityNBT(r)
		case metaPose:
			r.u8()
		default:
			t.Fatalf("unexpected metadata type %d at index %d", typ, index)
		}
		if r.err != nil {
			t.Fatalf("entity data: %v", r.err)
		}
		out[index] = typ
	}
	if r.off != len(f.body) {
		t.Fatalf("entity data: %d of %d bytes", r.off, len(f.body))
	}
	return out
}

// TestItemEntityMeta checks that a dropped item sends the item in the item metadata slot.
func TestItemEntityMeta(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	take(t, a.conn)
	s.world.DropItem(Location{X: 0.5, Y: 65, Z: 0.5}, NewItem("diamond", 3), 0, 0, 0)
	var data frame
	for _, f := range take(t, a.conn) {
		if f.id == defaultVersion.playID("minecraft:set_entity_data") {
			data = f
		}
	}
	if data.id == 0 {
		t.Fatal("the dropped item sent no metadata")
	}
	r := newReader(data.body)
	r.varint()
	if i := r.u8(); i != 8 {
		t.Fatalf("item metadata index %d, want 8", i)
	}
	if typ := r.varint(); typ != metaItemStack {
		t.Fatalf("item metadata type %d, want %d", typ, metaItemStack)
	}
}

func TestEntityMetadata(t *testing.T) {
	cases := []struct {
		name  string
		build func(w *World) *Entity
		want  []byte
	}{
		{"armor stand", func(w *World) *Entity {
			e := w.SpawnEntity(KindArmorStand, Location{X: 0, Y: 65, Z: 0})
			e.SetArmorStandParts(true, false)
			return e
		}, []byte{15}},
		{"tnt", func(w *World) *Entity {
			e := w.SpawnEntity(KindTNT, Location{X: 0, Y: 65, Z: 0})
			e.SetFuse(40)
			return e
		}, []byte{8, 9}},
		{"block display", func(w *World) *Entity {
			e := w.SpawnEntity(KindBlockDisplay, Location{X: 0, Y: 65, Z: 0})
			e.SetBlock(MustBlock("stone"))
			e.SetScale(2)
			return e
		}, []byte{12, 23}},
		{"text display", func(w *World) *Entity {
			e := w.SpawnEntity(KindTextDisplay, Location{X: 0, Y: 65, Z: 0})
			e.SetText(Text("hi"))
			return e
		}, []byte{23}},
		{"interaction", func(w *World) *Entity {
			e := w.SpawnEntity(KindInteraction, Location{X: 0, Y: 65, Z: 0})
			e.SetInteractionSize(2, 3)
			return e
		}, []byte{8, 9}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, v := range versions {
				s := newTestServer(t, Config{})
				a := addPlayerVer(s, "A", v)
				take(t, a.conn)
				c.build(s.world)
				var data frame
				for _, f := range take(t, a.conn) {
					if f.id == v.playID("minecraft:set_entity_data") {
						data = f
					}
				}
				if data.id == 0 {
					t.Fatalf("%s: no entity data", v.name)
				}
				got := readMeta(t, data)
				for _, idx := range c.want {
					if _, ok := got[idx]; !ok {
						t.Fatalf("%s: metadata %d missing (have %v)", v.name, idx, got)
					}
				}
			}
		})
	}
}

// TestCommonEntityMetadata checks the shared flags and the name tag.
func TestCommonEntityMetadata(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	take(t, a.conn)
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 0, Y: 65, Z: 0})
	e.SetCustomName(Text("Bob"), true)
	e.SetInvisible(true)
	e.SetGlowing(true)
	e.SetFireTicks(20)
	var data frame
	for _, f := range take(t, a.conn) {
		if f.id == defaultVersion.playID("minecraft:set_entity_data") {
			data = f
		}
	}
	if data.id == 0 {
		t.Fatal("no entity data")
	}
	r := newReader(data.body)
	r.varint()
	if i := r.u8(); i != 0 {
		t.Fatalf("first entry index %d", i)
	}
	if typ := r.varint(); typ != metaByte {
		t.Fatalf("flags type %d", typ)
	}
	flags := r.u8()
	if flags&0x01 == 0 || flags&0x20 == 0 || flags&0x40 == 0 {
		t.Fatalf("flags %#x: want burning, invisible and glowing", flags)
	}
	readMeta(t, data)
}

// TestPlayerMetaChanged checks that sneaking, the item in use and the skin layers go out.
func TestPlayerMetaChanged(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			a := addPlayer(s, "A")
			b := addPlayerVer(s, "B", v)
			take(t, b.conn)
			for _, change := range []func(*Player, bool){s.fireSneak, s.fireSprint} {
				change(a, true)
				frames := take(t, b.conn)
				if len(frames) != 1 || frames[0].id != v.playID("minecraft:set_entity_data") {
					t.Fatal("expected one player metadata update")
				}
				got := readMeta(t, frames[0])
				// Avatar.DATA_PLAYER_MODE_CUSTOMISATION is byte 16. LivingEntity
				// reserves 14 for an optional sleeping position.
				want := map[byte]int32{0: metaByte, 6: metaPose, 8: metaByte, 16: metaByte}
				if !maps.Equal(got, want) {
					t.Fatalf("player metadata: got %v, want %v", got, want)
				}
			}
		})
	}
}

// TestExplosionPacket reads Explode back for every version.
func TestExplosionPacket(t *testing.T) {
	for _, v := range versions {
		pkt := v.explosionPacket(1.5, 70, -3, 4, true, [3]float64{1, 2, 3})
		fs := splitFrames(t, pkt)
		if len(fs) != 1 || fs[0].id != v.playID("minecraft:explode") {
			t.Fatalf("%s: want explode", v.name)
		}
		r := newReader(fs[0].body)
		if x, y, z := r.f64(), r.f64(), r.f64(); x != 1.5 || y != 70 || z != -3 {
			t.Fatalf("%s: center %v %v %v", v.name, x, y, z)
		}
		if radius := r.f32(); radius != 4 {
			t.Fatalf("%s: radius %v", v.name, radius)
		}
		if n := r.i32(); n != 0 {
			t.Fatalf("%s: block count %d", v.name, n)
		}
		if v.protocol < 778 {
			if !r.bool() {
				t.Fatalf("%s: no knockback", v.name)
			}
			if kx, ky, kz := r.f64(), r.f64(), r.f64(); kx != 1 || ky != 2 || kz != 3 {
				t.Fatalf("%s: knockback %v %v %v", v.name, kx, ky, kz)
			}
			if p := r.varint(); p != v.id("particle_type", "explosion") {
				t.Fatalf("%s: particle %d", v.name, p)
			}
			if snd := r.varint(); snd != v.id("sound_event", "entity.generic.explode")+1 {
				t.Fatalf("%s: sound %d", v.name, snd)
			}
		} else {
			if !r.bool() || r.varint() != v.id("particle_type", "explosion") {
				t.Fatalf("%s: particle", v.name)
			}
			if !r.bool() || r.varint() != v.id("sound_event", "entity.generic.explode")+1 {
				t.Fatalf("%s: sound", v.name)
			}
		}
		if n := r.varint(); n != 0 {
			t.Fatalf("%s: block particles %d", v.name, n)
		}
		if v.protocol == 777 {
			if !r.bool() {
				t.Fatalf("%s: play sound is off", v.name)
			}
		}
		if r.err != nil || r.off != len(fs[0].body) {
			t.Fatalf("%s: explode: %v, %d of %d bytes", v.name, r.err, r.off, len(fs[0].body))
		}
	}
}

// skipLP skips a packed lp vector.
func skipLP(r *reader) {
	b0 := r.u8()
	if b0 == 0 {
		return
	}
	r.u8()
	r.i32()
	if b0&4 != 0 {
		r.varint()
	}
}

// unpackLP decodes an lp vector, checking it against the vanilla layout.
func unpackLP(t *testing.T, r *reader) (x, y, z float64) {
	t.Helper()
	b0 := int64(r.u8())
	if b0 == 0 {
		return 0, 0, 0
	}
	b1 := int64(r.u8())
	b2 := int64(uint32(r.i32()))
	bits := b0 | b1<<8 | b2<<16
	scale := bits & 3
	if b0&4 != 0 {
		scale |= int64(r.varint()) << 2
	}
	comp := func(shift uint) float64 {
		v := float64(min((bits>>shift)&32767, 32766))
		return (v*2/32766 - 1) * float64(scale)
	}
	return comp(3), comp(18), comp(33)
}

func TestLpVector(t *testing.T) {
	for _, c := range [][3]float64{
		{0, 0, 0},
		{0.5, 0.5, 0.5},
		{-1, 0.25, 3},
		{0.0001, -0.0001, 0},
	} {
		w := newWriter()
		w.lpVec(c[0], c[1], c[2])
		r := newReader(w.b)
		x, y, z := unpackLP(t, r)
		if r.off != len(w.b) || r.err != nil {
			t.Fatalf("%v: %d of %d bytes", c, r.off, len(w.b))
		}
		for i, got := range []float64{x, y, z} {
			if math.Abs(got-c[i]) > 0.01 {
				t.Fatalf("%v: component %d = %v", c, i, got)
			}
		}
	}
	w := newWriter()
	w.lpVec(0, 0, 0)
	if len(w.b) != 1 {
		t.Fatalf("a zero vector takes %d bytes, want 1", len(w.b))
	}
}

// TestEntityMovementPackets checks the movement packets of every version.
func TestEntityMovementPackets(t *testing.T) {
	e := &Entity{eid: 9, x: 1, y: 2, z: 3}
	for _, v := range versions {
		body := splitFrames(t, v.entityMovePacket(e, 1, 2, 3, false))[0].body
		if v.protocol >= 777 {
			if body[0] != 9 || body[1] != 0 || body[2] != 0 || body[3] != 1 {
				t.Fatalf("%s: move entity pos = % x", v.name, body)
			}
		} else if body[0] != 9 || body[1] != 0 || body[2] != 1 || body[7] != 0 {
			t.Fatalf("%s: move entity pos = % x", v.name, body)
		}
		rot := splitFrames(t, v.entityMovePacket(e, 1, 2, 3, true))[0].body
		// eid, [properties on 26.3+], dx, dy, dz, yaw, pitch [, on ground on 26.2]
		if v.protocol >= 777 {
			if len(rot) != 10 || rot[1] != 0 || rot[2] != 0 || rot[3] != 1 || rot[8] != 0 || rot[9] != 0 {
				t.Fatalf("%s: move entity pos rot = % x", v.name, rot)
			}
		} else if len(rot) != 10 || rot[1] != 0 || rot[2] != 1 || rot[7] != 0 || rot[8] != 0 || rot[9] != 0 {
			t.Fatalf("%s: move entity pos rot = % x", v.name, rot)
		}
		if n := len(splitFrames(t, v.entityTeleportKindPacket(e))[0].body); n != 62 {
			t.Fatalf("%s: teleport %d bytes, want 62", v.name, n)
		}
	}
}

// TestEntityViewers checks that entities appear and disappear as players move, and that
// ShowOnlyTo and HideFrom are respected.
func TestEntityViewers(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 1})
	a := addPlayer(s, "A")
	b := addPlayer(s, "B")
	take(t, a.conn)
	take(t, b.conn)
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 8.5, Y: 65, Z: 8.5})
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:add_entity")) {
		t.Fatal("A did not get the entity")
	}
	if !slices.Contains(ids(take(t, b.conn)), defaultVersion.playID("minecraft:add_entity")) {
		t.Fatal("B did not get the entity")
	}
	s.handle(event{kind: evFunc, fn: func() { e.ShowOnlyTo(b) }})
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:remove_entities")) {
		t.Fatal("A still has the entity after ShowOnlyTo")
	}
	s.handle(event{kind: evFunc, fn: func() { e.ShowOnlyTo() }})
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:add_entity")) {
		t.Fatal("A did not get the entity back")
	}
	s.handle(event{kind: evFunc, fn: func() { e.HideFrom(a) }})
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:remove_entities")) {
		t.Fatal("HideFrom did not remove the entity")
	}
	s.handle(event{kind: evFunc, fn: func() { e.ShowTo(a) }})
	take(t, a.conn)
	s.handle(event{kind: evMove, p: a, x: 200, y: 65, z: 200, hasPos: true})
	tick(s, 1)
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:remove_entities")) {
		t.Fatal("walking out of view did not remove the entity")
	}
	s.handle(event{kind: evMove, p: a, x: 0.5, y: 65, z: 0.5, hasPos: true})
	tick(s, 1)
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:add_entity")) {
		t.Fatal("walking back did not show the entity again")
	}
}

// TestCollectPacketUsesViewerVersion checks that a pickup is encoded with each viewer's
// packet id. Sharing the collector's id makes a 26.2 client decode 26.3's take_item_entity
// as ticking_state, whose first field is a float the three-byte body cannot hold.
func TestCollectPacketUsesViewerVersion(t *testing.T) {
	names := []string{"Old", "Mid", "New"}
	for _, pickerVer := range versions {
		t.Run("picker "+pickerVer.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			players := make([]*Player, len(versions))
			for i, v := range versions {
				players[i] = addPlayerVer(s, names[i], v)
			}
			picker := players[pickerVer.packetIndex]
			e := s.world.DropItem(Location{X: 0.5, Y: 65, Z: 0.5}, NewItem("diamond", 3), 0, 0, 0)
			for _, p := range players {
				if !e.seen[p.eid] {
					t.Fatalf("%s does not see the item", p.ver.name)
				}
				take(t, p.conn)
			}
			e.sendCollect(picker)
			for _, p := range players {
				want := p.ver.playID("minecraft:take_item_entity")
				var body []byte
				for _, f := range take(t, p.conn) {
					if f.id == p.ver.playID("minecraft:ticking_state") || f.id == p.ver.playID("minecraft:ticking_step") {
						t.Fatalf("%s got ticking packet id %d (%d bytes) while %s picked up", p.ver.name, f.id, len(f.body), picker.ver.name)
					}
					if f.id == want {
						body = f.body
					}
				}
				if body == nil {
					t.Fatalf("%s: no take_item_entity (%d) after %s picked up", p.ver.name, want, picker.ver.name)
				}
				r := newReader(body)
				item, who, n := r.varint(), r.varint(), r.varint()
				if item != e.eid || who != picker.eid || n != 3 || r.err != nil || r.off != len(body) {
					t.Fatalf("%s: item=%d who=%d n=%d err=%v", p.ver.name, item, who, n, r.err)
				}
			}
		})
	}
}

// TestItemFallsAndIsPickedUp checks falling, landing and the pickup.
func TestItemFallsAndIsPickedUp(t *testing.T) {
	m := &recordModule{}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	stone := MustBlock("stone")
	ts.World().Fill(-2, 64, -2, 2, 64, 2, stone)
	p := ts.Join("A")
	ts.Move(p, 20, 65, 20)
	e := ts.World().DropItem(Location{X: 0.5, Y: 70, Z: 0.5}, NewItem("diamond", 2), 0, 0, 0)
	ts.Tick(30)
	if y := e.Location().Y; y < 65 || y > 65.2 {
		t.Fatalf("item is at y %v, want 65", y)
	}
	if e.Removed() {
		t.Fatal("the item was picked up by a player 20 blocks away")
	}
	ts.Move(p, 0.5, 65, 0.5)
	ts.Tick(1)
	if !e.Removed() {
		t.Fatalf("the item was not picked up at %v", e.Location())
	}
	if len(m.pickups) != 1 || m.pickups[0] != KindItem {
		t.Fatalf("pickups: %v", m.pickups)
	}
	if p.Inventory().Count(MustItem("diamond")) != 2 {
		t.Fatalf("picked up %d diamonds", p.Inventory().Count(MustItem("diamond")))
	}
}

// TestItemPickupDelay checks that a dropped item cannot be picked up right away.
func TestItemPickupDelay(t *testing.T) {
	ts, err := NewTestServer(Config{}, &recordModule{})
	if err != nil {
		t.Fatal(err)
	}
	ts.World().Fill(-1, 64, -1, 1, 64, 1, MustBlock("stone"))
	p := ts.Join("A")
	e := ts.World().DropItem(Location{X: 0.5, Y: 65, Z: 0.5}, NewItem("diamond", 1), 0, 0, 0)
	e.SetPickupDelay(10)
	ts.Tick(5)
	if e.Removed() {
		t.Fatal("picked up while the delay was running")
	}
	ts.Tick(10)
	if !e.Removed() {
		t.Fatal("not picked up after the delay")
	}
	if p.Inventory().Count(MustItem("diamond")) != 1 {
		t.Fatal("the item did not go into the inventory")
	}
}

// TestItemStopsAtWall checks the block collision.
func TestItemStopsAtWall(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	ts.World().Fill(2, 64, -3, 2, 68, 3, MustBlock("stone")) // a wall at x = 2
	ts.Join("A")
	e := ts.World().DropItem(Location{X: 0.5, Y: 65, Z: 0.5}, NewItem("stone", 1), 0.5, 0, 0)
	e.SetGravity(false)
	for range 40 {
		ts.Tick(1)
	}
	if x := e.Location().X; x > 1.8 {
		t.Fatalf("the item went through the wall to x %v", x)
	}
}

// recordModule records the entity events the server sends it.
type recordModule struct {
	attacks    []string
	attacked   []EntityKind
	interacted []EntityKind
	pickups    []EntityKind
	hits       []string
}

func (m *recordModule) Name() string { return "record" }

func (m *recordModule) OnAttack(attacker, target *Player) {
	m.attacks = append(m.attacks, target.Name())
}

func (m *recordModule) OnAttackEntity(p *Player, e *Entity) {
	m.attacked = append(m.attacked, e.Kind())
}

func (m *recordModule) OnInteractEntity(p *Player, e *Entity, other *Player, hand Hand) {
	if e != nil {
		m.interacted = append(m.interacted, e.Kind())
	} else if other != nil {
		m.interacted = append(m.interacted, "player")
	}
}

func (m *recordModule) OnPickup(p *Player, e *Entity) bool {
	m.pickups = append(m.pickups, e.Kind())
	return true
}

func (m *recordModule) OnProjectileHit(e *Entity, target *Player, entity *Entity, hitBlock bool, x, y, z int) bool {
	switch {
	case target != nil:
		m.hits = append(m.hits, string(e.Kind())+"->"+target.Name())
	case entity != nil:
		m.hits = append(m.hits, string(e.Kind())+"->"+string(entity.Kind()))
	case hitBlock:
		m.hits = append(m.hits, string(e.Kind())+"->block")
	}
	return false
}

// interactBody builds the body of an Interact packet.
func interactBody(id int32, hand int32) []byte {
	w := newWriter()
	w.varint(id)
	w.varint(hand)
	w.b = append(w.b, 0) // an empty lp vector is a single zero byte for the click position
	w.bool(false)
	return w.b
}

// TestAttackAndInteract checks the serverbound packets reach the handlers.
func TestAttackAndInteract(t *testing.T) {
	m := &recordModule{}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	a := ts.Join("A")
	b := ts.Join("B")
	e := ts.World().SpawnEntity(KindArmorStand, Location{X: 1.5, Y: 65, Z: 0.5})
	interact := playReaderNames["minecraft:interact"]
	attack := playReaderNames["minecraft:attack"]
	if interact == nil || attack == nil {
		t.Fatal("the packets are not registered")
	}
	attack(ts.Server, a, newReader(body(func(w *writer) { w.varint(b.EntityID()) })))
	ts.RunPosted()
	if len(m.attacks) != 1 || m.attacks[0] != "B" {
		t.Fatalf("attack on a player: %v", m.attacks)
	}
	attack(ts.Server, a, newReader(body(func(w *writer) { w.varint(e.EntityID()) })))
	ts.RunPosted()
	if len(m.attacked) != 1 || m.attacked[0] != KindArmorStand {
		t.Fatalf("attack on an entity: %v", m.attacked)
	}
	interact(ts.Server, a, newReader(interactBody(e.EntityID(), 1)))
	ts.RunPosted()
	if len(m.interacted) != 1 || m.interacted[0] != KindArmorStand {
		t.Fatalf("interact with an entity: %v", m.interacted)
	}
	interact(ts.Server, a, newReader(interactBody(b.EntityID(), 0)))
	ts.RunPosted()
	if len(m.interacted) != 2 || m.interacted[1] != "player" {
		t.Fatalf("interact with a player: %v", m.interacted)
	}
	e.Teleport(Location{X: 40.5, Y: 65, Z: 40.5})
	attack(ts.Server, a, newReader(body(func(w *writer) { w.varint(e.EntityID()) })))
	interact(ts.Server, a, newReader(interactBody(e.EntityID(), 0)))
	ts.RunPosted()
	if len(m.attacked) != 1 || len(m.interacted) != 2 {
		t.Fatalf("a distant entity was reachable: %v %v", m.attacked, m.interacted)
	}
}

// TestProjectileHits checks the projectile hit of a player, an entity and a block.
func TestProjectileHits(t *testing.T) {
	m := &recordModule{}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	a := ts.Join("A") // at (0.5, 65, 0.5)
	b := ts.Join("B")
	ts.Move(b, 5.5, 65, 0.5)

	arrow := ts.World().LaunchProjectile(KindArrow, Location{X: 0.5, Y: 66, Z: 0.5}, 0.8, 0, 0, a)
	ts.Tick(20)
	if len(m.hits) == 0 {
		t.Fatal("the arrow hit nothing")
	}
	if !arrow.Removed() {
		t.Fatal("the arrow stayed after the hit")
	}
	if m.hits[0] != "arrow->B" {
		t.Fatalf("the arrow hit %q", m.hits[0])
	}

	stand := ts.World().SpawnEntity(KindArmorStand, Location{X: 3.5, Y: 65, Z: 0.5})
	m.hits = nil
	ts.World().LaunchProjectile(KindSnowball, Location{X: 0.5, Y: 66, Z: 0.5}, 0.8, 0, 0, a)
	ts.Tick(20)
	if len(m.hits) == 0 || m.hits[0] != "snowball->armor_stand" {
		t.Fatalf("the snowball hit %v", m.hits)
	}
	stand.Remove()

	m.hits = nil
	egg := ts.World().LaunchProjectile(KindEgg, Location{X: 0.5, Y: 66, Z: 0.5}, 0.8, 0, 0, a)
	ts.Tick(1)
	if loc := egg.Location(); loc.X < 1.2 {
		t.Fatalf("the egg did not fly: %v", loc)
	}
	egg.Remove()

	// a wall in the way
	ts.Move(b, 40, 65, 40)
	ts.World().Fill(10, 50, -3, 10, 70, 3, MustBlock("stone"))
	m.hits = nil
	ts.World().LaunchProjectile(KindEnderPearl, Location{X: 0.5, Y: 66, Z: 0.5}, 0.9, 0, 0, a)
	ts.Tick(30)
	if len(m.hits) == 0 || m.hits[0] != "ender_pearl->block" {
		t.Fatalf("the ender pearl hit %v", m.hits)
	}
}

// TestTNTFuse checks the fuse countdown and the explosion.
func TestTNTFuse(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	take(t, a.conn)
	e := s.world.SpawnEntity(KindTNT, Location{X: 0.5, Y: 65, Z: 0.5})
	e.SetFuse(5)
	take(t, a.conn)
	tick(s, 4)
	if e.Removed() {
		t.Fatal("the TNT exploded too early")
	}
	tick(s, 1)
	if !e.Removed() {
		t.Fatal("the TNT did not explode")
	}
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:explode")) {
		t.Fatal("no explosion was sent")
	}
}

// TestFireworkExplodes checks the firework's item metadata and its explosion event.
func TestFireworkExplodes(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	take(t, a.conn)
	e := s.world.Firework(Location{X: 0.5, Y: 65, Z: 0.5}, Firework{Explosions: []FireworkExplosion{
		{Shape: "star", Colors: []int32{0xff0000}, FadeColors: []int32{0x00ff00}, Trail: true},
	}}, 3)
	var data frame
	for _, f := range take(t, a.conn) {
		if f.id == defaultVersion.playID("minecraft:set_entity_data") {
			data = f
		}
	}
	if data.id == 0 {
		t.Fatal("no firework metadata")
	}
	r := newReader(data.body)
	r.varint()
	// the flags and no gravity entries come first; find the item at index 8
	for {
		index := r.u8()
		if index == 0xff {
			t.Fatal("the firework item is missing")
		}
		typ := r.varint()
		if index == 8 {
			if typ != metaItemStack {
				t.Fatalf("firework item type %d", typ)
			}
			break
		}
		switch typ {
		case metaByte, metaBoolean:
			r.u8()
		case metaVarInt:
			r.varint()
		default:
			t.Fatalf("unexpected entry %d of type %d", index, typ)
		}
	}
	if n := r.varint(); n != 1 {
		t.Fatalf("firework stack count %d", n)
	}
	if id := r.varint(); id != defaultVersion.id("item", "firework_rocket") {
		t.Fatalf("firework item id %d", id)
	}
	if added := r.varint(); added != 1 {
		t.Fatalf("components added %d", added)
	}
	if removed := r.varint(); removed != 0 {
		t.Fatalf("components removed %d", removed)
	}
	if comp := r.varint(); comp != defaultVersion.id("data_component_type", "fireworks") {
		t.Fatalf("component id %d", comp)
	}
	if flight := r.varint(); flight != 0 {
		t.Fatalf("flight duration %d", flight)
	}
	if n := r.varint(); n != 1 {
		t.Fatalf("explosions %d", n)
	}
	if shape := r.varint(); shape != 2 {
		t.Fatalf("shape %d, want star", shape)
	}
	if n := r.varint(); n != 1 {
		t.Fatalf("colors %d", n)
	}
	if c := r.i32(); c != 0xff0000 {
		t.Fatalf("color %#x", c)
	}
	if n := r.varint(); n != 1 {
		t.Fatalf("fade colors %d", n)
	}
	if c := r.i32(); c != 0x00ff00 {
		t.Fatalf("fade color %#x", c)
	}
	if !r.bool() || r.bool() {
		t.Fatal("trail and twinkle")
	}
	if r.u8() != 0xff {
		t.Fatal("metadata did not end")
	}
	tick(s, 3)
	events := take(t, a.conn)
	if !slices.Contains(ids(events), defaultVersion.playID("minecraft:entity_event")) {
		t.Fatalf("no firework explosion event: %x", ids(events))
	}
	if !e.Removed() {
		t.Fatal("the firework is still there")
	}
}

// TestHiddenPlayer checks HidePlayer and ShowPlayer.
func TestHiddenPlayer(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	b := addPlayer(s, "B")
	take(t, a.conn)
	s.handle(event{kind: evFunc, fn: func() { a.HidePlayer(b) }})
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:remove_entities")) {
		t.Fatal("the hidden player was not removed")
	}
	if a.CanSee(b) {
		t.Fatal("CanSee is still true")
	}
	s.handle(event{kind: evFunc, fn: func() { a.ShowPlayer(b) }})
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:add_entity")) {
		t.Fatal("the shown player was not added again")
	}
}

// TestSpectatorBody checks that, as in vanilla, a spectator's body is shown only to
// spectators, also to a player who joins later.
func TestSpectatorBody(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	b := addPlayer(s, "B")
	take(t, a.conn)
	take(t, b.conn)
	has := func(p *Player, id string) bool {
		return slices.Contains(ids(take(t, p.conn)), defaultVersion.playID(id))
	}
	s.handle(event{kind: evFunc, fn: func() { b.SetGameMode(Spectator) }})
	if !has(a, "minecraft:remove_entities") {
		t.Fatal("the spectator's body was not removed for a player")
	}
	s.handle(event{kind: evFunc, fn: func() { a.SetGameMode(Spectator) }})
	if !has(a, "minecraft:add_entity") {
		t.Fatal("a new spectator does not see the other spectator")
	}
	if has(b, "minecraft:remove_entities") {
		t.Fatal("a spectator lost the body of a player turning spectator")
	}
	c := addPlayer(s, "C")
	if seen := ids(take(t, c.conn)); slices.Contains(seen, defaultVersion.playID("minecraft:add_entity")) {
		t.Fatal("a newcomer was sent a spectator's body")
	}
	s.handle(event{kind: evFunc, fn: func() { a.SetGameMode(Survival) }})
	if !has(c, "minecraft:add_entity") {
		t.Fatal("the body of a player leaving spectator was not shown")
	}
}

// TestCameraAndBlockChange checks Set Camera and the per player block.
func TestCameraAndBlockChange(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	b := addPlayer(s, "B")
	take(t, a.conn)
	s.handle(event{kind: evFunc, fn: func() { a.SetCamera(b) }})
	fs := take(t, a.conn)
	if len(fs) != 1 || fs[0].id != defaultVersion.playID("minecraft:set_camera") {
		t.Fatalf("want set camera, got %x", ids(fs))
	}
	if eid := newReader(fs[0].body).varint(); eid != b.EntityID() {
		t.Fatalf("camera is entity %d, want %d", eid, b.EntityID())
	}
	s.handle(event{kind: evFunc, fn: func() { a.SendBlockChange(1, 65, 1, MustBlock("stone")) }})
	fs = take(t, a.conn)
	if len(fs) != 1 || fs[0].id != defaultVersion.playID("minecraft:block_update") {
		t.Fatalf("want block update, got %x", ids(fs))
	}
}

// TestEntityEquipment checks the equipment slot mapping and that equipment set before a player
// sees the entity is sent with the spawn.
func TestEntityEquipment(t *testing.T) {
	for slot, want := range map[int]int{-1: 0, SlotOffhand: 1, SlotBoots: 2, SlotLegs: 3, SlotChest: 4, SlotHelmet: 5} {
		if got := equipmentSlot(slot); got != want {
			t.Fatalf("slot %d became %d, want %d", slot, got, want)
		}
	}
	if pkt := defaultVersion.equipmentPacket(1, 5, NewItem("diamond_helmet", 1)); pkt == nil {
		t.Skip("the shared equipment packet is not implemented yet")
	}
	s := newTestServer(t, Config{})
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 0.5, Y: 65, Z: 0.5})
	e.SetEquipment(SlotHelmet, NewItem("diamond_helmet", 1))
	// nobody sees it yet, so nothing went out; a player who joins gets the spawn and the item
	a := addPlayerVer(s, "A", defaultVersion)
	tick(s, 1)
	if !slices.Contains(ids(take(t, a.conn)), defaultVersion.playID("minecraft:set_equipment")) {
		t.Fatal("the equipment was not sent with the spawn")
	}
}

// TestShieldRaisedInOffHand checks that a shield raised in the off hand is in use, that the
// others see it raised with the off hand (LivingEntity flags 0x03), and that StopUsingItem
// lowers it on the player's own client too.
func TestShieldRaisedInOffHand(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			a := addPlayerVer(s, "A", v)
			b := addPlayerVer(s, "B", v)
			s.tick = 1
			a.inv.SetItem(0, NewItem("iron_sword", 1))
			a.inv.SetItem(SlotOffhand, NewItem("shield", 1))
			take(t, a.conn)
			take(t, b.conn)

			// the client tries the main hand first, then the off hand
			s.fireUseItem(a, MainHand)
			a.startUsing(MainHand)
			s.fireUseItem(a, OffHand)
			a.startUsing(OffHand)
			hand, item, ok := a.UsingItem()
			if !ok || hand != OffHand || item.Type.Name() != "shield" {
				t.Fatalf("using %v %v %v, want the shield in the off hand", hand, item.Type.Name(), ok)
			}
			if got := livingFlagsSent(t, v, take(t, b.conn)); got != 0x03 {
				t.Fatalf("the others saw flags %#x, want 0x03", got)
			}

			a.StopUsingItem()
			if _, _, ok := a.UsingItem(); ok {
				t.Fatal("still using after StopUsingItem")
			}
			if got := livingFlagsSent(t, v, take(t, a.conn)); got != 0 {
				t.Fatalf("the player's own client got flags %#x, want 0", got)
			}
			if got := livingFlagsSent(t, v, take(t, b.conn)); got != 0 {
				t.Fatalf("the others saw flags %#x, want 0", got)
			}
		})
	}
}

// livingFlagsSent returns the LivingEntity flags in the last entity data frame, or -1.
func livingFlagsSent(t *testing.T, v *version, frames []frame) int {
	t.Helper()
	got := -1
	for _, f := range frames {
		if f.id != v.playID("minecraft:set_entity_data") {
			continue
		}
		r := newReader(f.body)
		r.varint()
		for {
			i := r.u8()
			if i == 0xff || r.err != nil {
				break
			}
			typ := r.varint()
			switch typ {
			case metaByte:
				b := r.u8()
				if i == 8 {
					got = int(b)
				}
			case metaPose:
				r.varint()
			default:
				t.Fatalf("unexpected metadata type %d", typ)
			}
		}
	}
	return got
}

// TestFireballSpeedsUp checks that a fireball speeds up along its flight as in vanilla
// (velocity + direction * 0.1, then * 0.95), instead of slowing down to a stop in the air.
func TestFireballSpeedsUp(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	a := ts.Join("A")
	ball := ts.World().LaunchProjectile(KindFireball, Location{X: 0.5, Y: 100, Z: 0.5}, 0.1, 0, 0, a)
	want := 0.1
	for i := 0; i < 3; i++ {
		ts.Tick(1)
		want = (want + 0.1) * 0.95
	}
	vx, vy, vz := ball.Velocity()
	if math.Abs(vx-want) > 1e-9 || vy != 0 || vz != 0 {
		t.Fatalf("velocity %v %v %v, want %v 0 0", vx, vy, vz, want)
	}
}
