package server

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

// combatModule records the gameplay events the server tells the modules about.
type combatModule struct {
	used     []string
	hands    []Hand
	consumed []string
	released []int
	places   int
	placeOK  bool
	drops    []bool
	swaps    int
	sneaks   []bool
	sprints  []bool
	flew     []bool
	swings   int
	respawns int
	landed   []float64
}

func (m *combatModule) Name() string { return "combat-test" }

func (m *combatModule) OnUseItem(p *Player, hand Hand, item ItemStack) {
	m.used = append(m.used, item.Type.Name())
	m.hands = append(m.hands, hand)
}

func (m *combatModule) OnConsume(p *Player, hand Hand, item ItemStack) {
	m.consumed = append(m.consumed, item.Type.Name())
}

func (m *combatModule) OnReleaseItem(p *Player, item ItemStack, ticks int) {
	m.released = append(m.released, ticks)
}

func (m *combatModule) OnPlace(p *Player, x, y, z int, b BlockState, hand Hand) bool {
	m.places++
	return m.placeOK
}

func (m *combatModule) OnDrop(p *Player, item ItemStack, all bool) bool {
	m.drops = append(m.drops, all)
	return true
}

func (m *combatModule) OnSwapHands(p *Player) bool { m.swaps++; return true }

func (m *combatModule) OnSneak(p *Player, v bool) { m.sneaks = append(m.sneaks, v) }

func (m *combatModule) OnSprint(p *Player, v bool) { m.sprints = append(m.sprints, v) }

func (m *combatModule) OnFly(p *Player, v bool) bool { m.flew = append(m.flew, v); return true }

func (m *combatModule) OnSwing(p *Player, hand Hand) { m.swings++ }

func (m *combatModule) OnRespawnRequest(p *Player) { m.respawns++ }

func (m *combatModule) OnLand(p *Player, distance float64) { m.landed = append(m.landed, distance) }

func newCombatServer(t *testing.T) (*TestServer, *combatModule) {
	t.Helper()
	m := &combatModule{placeOK: true}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	return ts, m
}

// dispatchPlay hands a hand-built packet body to the reader registered for it, as the
// connection's own goroutine does.
func dispatchPlay(t *testing.T, s *Server, p *Player, name string, data []byte) {
	t.Helper()
	v := p.ver
	id, ok := v.packet.PlayServerbound[name]
	if !ok {
		t.Fatalf("%s: no packet called %s", v.name, name)
	}
	read := v.playReaders()[id]
	if read == nil {
		t.Fatalf("%s: %s is not read", v.name, name)
	}
	read(s, p, newReader(data))
}

func useItemBody(hand Hand, seq int32) []byte {
	return body(func(w *writer) {
		w.varint(int32(hand))
		w.varint(seq)
		w.f32(10) // yaw
		w.f32(20) // pitch
	})
}

func useItemOnBody(hand Hand, x, y, z int, face int8, cursorY float32, seq int32) []byte {
	return body(func(w *writer) {
		w.varint(int32(hand))
		w.position(x, y, z)
		w.varint(int32(face))
		w.f32(0.5)
		w.f32(cursorY)
		w.f32(0.5)
		w.bool(false) // inside block
		w.bool(false) // hit world border
		w.varint(seq)
	})
}

func playerActionBody(status int32, x, y, z int, face int8, seq int32) []byte {
	return body(func(w *writer) {
		w.varint(status)
		w.position(x, y, z)
		w.i8(face)
		w.varint(seq)
	})
}

// ---- sending ----

func TestSetHealthPacket(t *testing.T) {
	for _, v := range versions {
		f := splitFrames(t, v.setHealthPacket(13.5, 7, 2.5))
		if len(f) != 1 || f[0].id != v.playID("minecraft:set_health") {
			t.Fatalf("%s: set health frames %v", v.name, ids(f))
		}
		r := newReader(f[0].body)
		if h := r.f32(); h != 13.5 {
			t.Errorf("%s: health %v", v.name, h)
		}
		if food := r.varint(); food != 7 {
			t.Errorf("%s: food %d", v.name, food)
		}
		if s := r.f32(); s != 2.5 {
			t.Errorf("%s: saturation %v", v.name, s)
		}
		if r.err != nil || r.off != len(f[0].body) {
			t.Errorf("%s: set health: %v, %d of %d bytes", v.name, r.err, r.off, len(f[0].body))
		}
	}
}

func TestHurtPackets(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	b := addPlayer(s, "B")
	take(t, a.conn)
	take(t, b.conn)

	a.Damage(3, b)
	frames := take(t, a.conn)
	if !slices.Contains(ids(frames), defaultVersion.playID("minecraft:set_health")) {
		t.Fatalf("no set health: %x", ids(frames))
	}
	var hurt, damage *frame
	for i := range frames {
		switch frames[i].id {
		case defaultVersion.playID("minecraft:hurt_animation"):
			hurt = &frames[i]
		case defaultVersion.playID("minecraft:damage_event"):
			damage = &frames[i]
		}
	}
	if hurt == nil || damage == nil {
		t.Fatalf("no hurt animation or damage event: %x", ids(frames))
	}
	r := newReader(hurt.body)
	if eid := r.varint(); eid != a.eid {
		t.Errorf("hurt animation entity %d, want %d", eid, a.eid)
	}
	// B is north of the spawn? Both are at the spawn, so the yaw is 0; check only the shape.
	r.f32()
	if r.err != nil || r.off != len(hurt.body) {
		t.Errorf("hurt animation: %v, %d of %d", r.err, r.off, len(hurt.body))
	}
	r = newReader(damage.body)
	if target := r.varint(); target != a.eid {
		t.Errorf("damage event target %d, want %d", target, a.eid)
	}
	if typ := r.varint(); typ != damageTypePlayerAttack {
		t.Errorf("damage type %d, want player attack", typ)
	}
	if src := r.varint(); src != b.eid+1 {
		t.Errorf("damage source %d, want %d", src, b.eid+1)
	}
	if direct := r.varint(); direct != b.eid+1 {
		t.Errorf("damage direct source %d, want %d", direct, b.eid+1)
	}
	if !r.bool() {
		t.Error("damage event has no source position")
	}
	r.f64()
	r.f64()
	r.f64()
	if r.err != nil || r.off != len(damage.body) {
		t.Errorf("damage event: %v, %d of %d", r.err, r.off, len(damage.body))
	}
	// the other player sees it too
	if !slices.Contains(ids(take(t, b.conn)), defaultVersion.playID("minecraft:damage_event")) {
		t.Error("the attacker was not shown the damage event")
	}

	// damage without a source: the generic type and no position
	a.Damage(1, nil)
	frames = take(t, a.conn)
	damage = nil
	for i := range frames {
		if frames[i].id == defaultVersion.playID("minecraft:damage_event") {
			damage = &frames[i]
		}
	}
	if damage == nil {
		t.Fatal("no damage event")
	}
	r = newReader(damage.body)
	r.varint()
	if typ := r.varint(); typ != damageTypeGeneric {
		t.Errorf("damage type %d, want generic", typ)
	}
	if src := r.varint(); src != 0 {
		t.Errorf("damage source %d, want none", src)
	}
	if r.bool() {
		t.Error("damage event has a source position without a source")
	}
}

func TestDeathScreenPacket(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	take(t, a.conn)
	a.ShowDeathScreen(Text("You died!"))
	frames := take(t, a.conn)
	if len(frames) != 1 || frames[0].id != defaultVersion.playID("minecraft:player_combat_kill") {
		t.Fatalf("death screen frames %x", ids(frames))
	}
	r := newReader(frames[0].body)
	if eid := r.varint(); eid != a.eid {
		t.Errorf("death screen entity %d, want %d", eid, a.eid)
	}
	if !bytes.Equal(frames[0].body[r.off:], Text("You died!").nbt()) {
		t.Errorf("the death message is missing or wrong: % x", frames[0].body[r.off:])
	}
}

func TestRespawnPacket(t *testing.T) {
	for _, v := range versions {
		f := splitFrames(t, v.respawnPacket(Creative))
		if len(f) != 1 || f[0].id != v.playID("minecraft:respawn") {
			t.Fatalf("%s: respawn frames %v", v.name, ids(f))
		}
		r := newReader(f[0].body)
		if dim := r.varint(); dim != 0 {
			t.Errorf("%s: dimension type %d", v.name, dim)
		}
		if world := r.str(); world != "minecraft:overworld" {
			t.Errorf("%s: world %q", v.name, world)
		}
		if v.protocol < 778 {
			if seed := r.i64(); seed != 0 {
				t.Errorf("%s: hashed seed %d", v.name, seed)
			}
		}
		if v.protocol >= 777 {
			if mode := r.varint(); mode != int32(Creative) {
				t.Errorf("%s: game mode %d", v.name, mode)
			}
			if prev := r.varint(); prev != 0 {
				t.Errorf("%s: previous game mode %d", v.name, prev)
			}
		} else {
			if mode := r.i8(); mode != int8(Creative) {
				t.Errorf("%s: game mode %d", v.name, mode)
			}
			if prev := r.u8(); prev != 0xff {
				t.Errorf("%s: previous game mode %#x", v.name, prev)
			}
		}
		if v.protocol < 778 {
			if debug := r.bool(); debug {
				t.Errorf("%s: debug world", v.name)
			}
		}
		r.bool()   // flat
		r.bool()   // death location
		r.varint() // portal cooldown
		r.varint() // sea level
		if kept := r.u8(); kept != 3 {
			t.Errorf("%s: copy data %d", v.name, kept)
		}
		if r.err != nil || r.off != len(f[0].body) {
			t.Errorf("%s: respawn: %v, %d of %d bytes", v.name, r.err, r.off, len(f[0].body))
		}
	}
	// 26.4 dropped the hashed seed (8 bytes) and the debug flag (1 byte).
	old := splitFrames(t, versions[0].respawnPacket(Survival))[0].body
	newer := splitFrames(t, versions[2].respawnPacket(Survival))[0].body
	if len(old)-len(newer) != 9 {
		t.Errorf("26.2 respawn is %d bytes, 26.4 %d", len(old), len(newer))
	}
}

// readVelocity reads the packed velocity vector (as Minestom's LpVector3Type does).
func readVelocity(t *testing.T, r *reader) (x, y, z float64) {
	t.Helper()
	flags := r.u8()
	if flags == 0 {
		return 0, 0, 0
	}
	p2 := r.u8()
	value := int64(uint32(r.i32()))<<16 | int64(p2)<<8 | int64(flags)
	scale := int64(flags & 3)
	if flags&4 != 0 {
		scale |= int64(uint32(r.varint())) << 2
	}
	unpack := func(v int64) float64 {
		if v &= 0x7fff; v > 32766 {
			v = 32766
		}
		return float64(v)*2/32766 - 1
	}
	return unpack(value>>3) * float64(scale), unpack(value>>18) * float64(scale), unpack(value>>33) * float64(scale)
}

func TestVelocityPacket(t *testing.T) {
	cases := [][3]float64{
		{0, 0, 0},
		{0.3, -0.1, 0},
		{-0.42, 0.8, 0.05},
		{2.5, -3.75, 0.5},
		{-14.5, 3, -2},
	}
	for _, v := range versions {
		for _, c := range cases {
			f := splitFrames(t, v.motionPacket(9, c[0], c[1], c[2]))
			if len(f) != 1 || f[0].id != v.playID("minecraft:set_entity_motion") {
				t.Fatalf("%s: motion frames %v", v.name, ids(f))
			}
			r := newReader(f[0].body)
			if eid := r.varint(); eid != 9 {
				t.Fatalf("%s: motion entity %d", v.name, eid)
			}
			x, y, z := readVelocity(t, r)
			if r.err != nil || r.off != len(f[0].body) {
				t.Fatalf("%s: motion: %v, %d of %d bytes", v.name, r.err, r.off, len(f[0].body))
			}
			for i, got := range []float64{x, y, z} {
				if math.Abs(got-c[i]) > 0.01*math.Max(1, math.Abs(c[i])) {
					t.Errorf("%s: motion %v became %v %v %v", v.name, c, x, y, z)
					break
				}
			}
		}
	}
}

func TestAbilitiesPacket(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	take(t, p.conn)
	p.SetGameMode(Creative)
	take(t, p.conn)
	p.SetFlySpeed(0.1)
	f := take(t, p.conn)
	var abilities *frame
	for i := range f {
		if f[i].id == defaultVersion.playID("minecraft:player_abilities") {
			abilities = &f[i]
		}
	}
	if abilities == nil {
		t.Fatalf("no abilities packet: %x", ids(f))
	}
	r := newReader(abilities.body)
	flags := r.u8()
	if flags&0x01 == 0 || flags&0x04 == 0 || flags&0x08 == 0 {
		t.Errorf("creative abilities flags %#x", flags)
	}
	if flags&0x02 != 0 {
		t.Errorf("creative and flying without asking: %#x", flags)
	}
	if speed := r.f32(); speed != 0.1 {
		t.Errorf("fly speed %v", speed)
	}
	if speed := r.f32(); speed != 0.1 {
		t.Errorf("walk speed %v", speed)
	}
	if r.err != nil || r.off != len(abilities.body) {
		t.Errorf("abilities: %v, %d of %d", r.err, r.off, len(abilities.body))
	}
}

func TestSwingPackets(t *testing.T) {
	// 26.2 swings through "animate": main arm 0, off hand 3.
	f := splitFrames(t, versions[0].swingPacket(5, MainHand))
	if f[0].id != versions[0].playID("minecraft:animate") {
		t.Fatalf("26.2 swing id %#x", f[0].id)
	}
	r := newReader(f[0].body)
	if eid, anim := r.varint(), r.varint(); eid != 5 || anim != 0 {
		t.Errorf("26.2 swing %d %d", eid, anim)
	}
	f = splitFrames(t, versions[0].swingPacket(5, OffHand))
	r = newReader(f[0].body)
	if eid, anim := r.varint(), r.varint(); eid != 5 || anim != 3 {
		t.Errorf("26.2 off hand swing %d %d", eid, anim)
	}
	// 26.3 and 26.4 have "swing_animation": entity, hand, whack, 6 ticks.
	for _, v := range versions[1:] {
		f = splitFrames(t, v.swingPacket(5, MainHand))
		if f[0].id != v.playID("minecraft:swing_animation") {
			t.Fatalf("%s swing id %#x", v.name, f[0].id)
		}
		r = newReader(f[0].body)
		if eid, hand, anim, ticks := r.varint(), r.varint(), r.varint(), r.varint(); eid != 5 || hand != 0 || anim != 1 || ticks != 6 {
			t.Errorf("%s swing %d %d %d %d", v.name, eid, hand, anim, ticks)
		}
		if r.err != nil || r.off != len(f[0].body) {
			t.Errorf("%s swing: %v, %d of %d", v.name, r.err, r.off, len(f[0].body))
		}
	}
}

// TestSwingReachesOthers checks the swing packet goes to everyone but the swinging player.
func TestSwingReachesOthers(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	b := addPlayer(s, "B")
	take(t, a.conn)
	take(t, b.conn)
	a.SwingArm()
	if got := ids(take(t, b.conn)); !slices.Contains(got, defaultVersion.playID("minecraft:swing_animation")) {
		t.Errorf("B did not see the swing: %x", got)
	}
	if got := ids(take(t, a.conn)); len(got) != 0 {
		t.Errorf("A saw their own swing: %x", got)
	}
}

// ---- receiving ----

func TestUseItem(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	ts.Tick(1)
	p.Inventory().SetItem(0, NewItem("bow", 1))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item", useItemBody(MainHand, 4))
	ts.RunPosted()
	if len(m.used) != 1 || m.used[0] != "bow" || m.hands[0] != MainHand {
		t.Fatalf("use item: %v %v", m.used, m.hands)
	}
	if p.usingSince == 0 {
		t.Fatal("using a bow did not start the use timer")
	}
	// a block does not keep being used
	q := ts.Join("B")
	q.Inventory().SetItem(0, NewItem("stone", 1))
	dispatchPlay(t, ts.Server, q, "minecraft:use_item", useItemBody(MainHand, 5))
	ts.RunPosted()
	if q.usingSince != 0 {
		t.Error("using a block started the use timer")
	}
	// the off hand is passed through
	q.Inventory().SetItem(SlotOffhand, NewItem("shield", 1))
	dispatchPlay(t, ts.Server, q, "minecraft:use_item", useItemBody(OffHand, 6))
	ts.RunPosted()
	if len(m.hands) != 3 || m.hands[2] != OffHand || m.used[2] != "shield" {
		t.Errorf("off hand use: %v %v", m.used, m.hands)
	}
}

func TestReleaseItem(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	ts.Tick(1)
	p.Inventory().SetItem(0, NewItem("bow", 1))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item", useItemBody(MainHand, 0))
	ts.RunPosted()
	ts.Tick(10)
	// 26.4 status 6 releases the item
	dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(6, 0, 0, 0, 0, 1))
	ts.RunPosted()
	if len(m.released) != 1 || m.released[0] != 10 {
		t.Fatalf("release after %v ticks, want 10", m.released)
	}
	if p.usingSince != 0 {
		t.Error("the use timer did not stop")
	}
	// a release without a use in progress is ignored
	dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(6, 0, 0, 0, 0, 2))
	ts.RunPosted()
	if len(m.released) != 1 {
		t.Errorf("released %d times without using", len(m.released))
	}
}

func TestPlayerActionVersions(t *testing.T) {
	// digging stays with digStatus; the other actions moved between the versions.
	want := map[string]struct {
		release, dropAll, drop, swap int32
	}{
		"26.2": {5, 3, 4, 6},
		"26.3": {6, 4, 5, 7},
		"26.4": {6, 4, 5, 8},
	}
	for _, v := range versions {
		w := want[v.name]
		for status, kind := range map[int32]actionKind{
			w.release: actionRelease, w.dropAll: actionDropAll, w.drop: actionDrop, w.swap: actionSwapHands,
		} {
			if got, ok := actionStatus(v, status); !ok || got != kind {
				t.Errorf("%s: status %d = %v, %v", v.name, status, got, ok)
			}
		}
		if _, ok := actionStatus(v, 0); ok {
			t.Errorf("%s: digging was taken as an action", v.name)
		}
	}
	// 26.4 added the cancel use item, which also ends use
	if kind, ok := actionStatus(versions[2], 7); !ok || kind != actionRelease {
		t.Errorf("26.4 cancel use item = %v, %v", kind, ok)
	}
	if _, ok := actionStatus(versions[0], 7); ok {
		t.Error("26.2 took the stab as an action")
	}
}

func TestDropAndSwap(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	p.Inventory().SetItem(0, NewItem("stone", 4))
	dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(5, 0, 0, 0, 0, 1)) // 26.4 drop one
	ts.RunPosted()
	if !slices.Equal(m.drops, []bool{false}) {
		t.Fatalf("drops %v", m.drops)
	}
	if left := p.Inventory().Held().Count; left != 3 {
		t.Errorf("%d items left after dropping one", left)
	}
	dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(4, 0, 0, 0, 0, 2)) // drop all
	ts.RunPosted()
	if !slices.Equal(m.drops, []bool{false, true}) || !p.Inventory().Held().IsEmpty() {
		t.Errorf("drops %v, left %v", m.drops, p.Inventory().Held())
	}
	p.Inventory().SetItem(0, NewItem("stone", 1))
	p.Inventory().SetItem(SlotOffhand, NewItem("dirt", 2))
	dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(8, 0, 0, 0, 0, 3)) // swap hands
	ts.RunPosted()
	if m.swaps != 1 || p.Inventory().Held().Type.Name() != "dirt" || p.Inventory().Item(SlotOffhand).Type.Name() != "stone" {
		t.Errorf("swap %d, hand %v, off hand %v", m.swaps, p.Inventory().Held(), p.Inventory().Item(SlotOffhand))
	}
}

// TestPlayerActionsEachVersion sends the drop, release and swap statuses of every version.
func TestPlayerActionsEachVersion(t *testing.T) {
	rows := map[string]struct{ dropAll, drop, release, swap int32 }{
		"26.2": {3, 4, 5, 6},
		"26.3": {4, 5, 6, 7},
		"26.4": {4, 5, 6, 8},
	}
	for _, v := range versions {
		r := rows[v.name]
		ts, m := newCombatServer(t)
		p := ts.Join("A")
		ts.Tick(1)
		p.ver = v
		p.Inventory().SetItem(0, NewItem("bow", 1))
		dispatchPlay(t, ts.Server, p, "minecraft:use_item", useItemBody(MainHand, 0))
		ts.RunPosted()
		dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(r.release, 0, 0, 0, 0, 1))
		ts.RunPosted()
		if len(m.released) != 1 {
			t.Errorf("%s: released %d times", v.name, len(m.released))
		}
		p.Inventory().SetItem(0, NewItem("stone", 3))
		dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(r.drop, 0, 0, 0, 0, 2))
		ts.RunPosted()
		dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(r.dropAll, 0, 0, 0, 0, 3))
		ts.RunPosted()
		if !slices.Equal(m.drops, []bool{false, true}) {
			t.Errorf("%s: drops %v", v.name, m.drops)
		}
		p.Inventory().SetItem(0, NewItem("stone", 1))
		p.Inventory().SetItem(SlotOffhand, NewItem("dirt", 2))
		dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(r.swap, 0, 0, 0, 0, 4))
		ts.RunPosted()
		if m.swaps != 1 || p.Inventory().Held().Type.Name() != "dirt" {
			t.Errorf("%s: swap %d, hand %v", v.name, m.swaps, p.Inventory().Held())
		}
		// digging still goes to DigHandler, not to the actions
		dispatchPlay(t, ts.Server, p, "minecraft:player_action", playerActionBody(0, 0, 64, 0, 1, 5))
		ts.RunPosted()
		if !slices.Equal(m.drops, []bool{false, true}) || m.swaps != 1 {
			t.Errorf("%s: digging was taken as an action", v.name)
		}
	}
}

func TestPlayerInput(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	dispatchPlay(t, ts.Server, p, "minecraft:player_input", body(func(w *writer) { w.u8(1<<5 | 1<<6) }))
	ts.RunPosted()
	if !p.Sneaking() || !p.Sprinting() {
		t.Fatal("sneak and sprint did not start")
	}
	dispatchPlay(t, ts.Server, p, "minecraft:player_input", body(func(w *writer) { w.u8(0) }))
	ts.RunPosted()
	if p.Sneaking() || p.Sprinting() {
		t.Fatal("sneak and sprint did not stop")
	}
	if !slices.Equal(m.sneaks, []bool{true, false}) || !slices.Equal(m.sprints, []bool{true, false}) {
		t.Errorf("sneaks %v, sprints %v", m.sneaks, m.sprints)
	}
}

func TestPlayerCommand(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	cmd := func(action int32) []byte {
		return body(func(w *writer) {
			w.varint(p.eid)
			w.varint(action)
			w.varint(0)
		})
	}
	dispatchPlay(t, ts.Server, p, "minecraft:player_command", cmd(1))
	ts.RunPosted()
	if !p.Sprinting() {
		t.Fatal("start sprinting")
	}
	dispatchPlay(t, ts.Server, p, "minecraft:player_command", cmd(2))
	ts.RunPosted()
	if p.Sprinting() {
		t.Fatal("stop sprinting")
	}
	dispatchPlay(t, ts.Server, p, "minecraft:player_command", cmd(0)) // stop sleeping: nothing here
	ts.RunPosted()
	if !slices.Equal(m.sprints, []bool{true, false}) {
		t.Errorf("sprints %v", m.sprints)
	}
}

func TestClientAbilities(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	dispatchPlay(t, ts.Server, p, "minecraft:player_abilities", body(func(w *writer) { w.u8(0x02) }))
	ts.RunPosted()
	if p.Flying() {
		t.Fatal("flew without being allowed to")
	}
	p.SetAllowFlight(true, false)
	dispatchPlay(t, ts.Server, p, "minecraft:player_abilities", body(func(w *writer) { w.u8(0x02) }))
	ts.RunPosted()
	if !p.Flying() {
		t.Fatal("did not fly with flight allowed")
	}
	dispatchPlay(t, ts.Server, p, "minecraft:player_abilities", body(func(w *writer) { w.u8(0) }))
	ts.RunPosted()
	if p.Flying() {
		t.Fatal("still flying")
	}
	if !slices.Equal(m.flew, []bool{true, false}) {
		t.Errorf("flew %v", m.flew)
	}
}

// TestSpectatorFlies checks that a spectator flies, as in vanilla, and that the client's
// flight is not turned off.
func TestSpectatorFlies(t *testing.T) {
	ts, _ := newCombatServer(t)
	p := ts.Join("A")
	p.SetGameMode(Spectator)
	if !p.Flying() {
		t.Fatal("a spectator does not fly")
	}
	dispatchPlay(t, ts.Server, p, "minecraft:player_abilities", body(func(w *writer) { w.u8(0x02) }))
	ts.RunPosted()
	if !p.Flying() {
		t.Fatal("the spectator's flight was turned off")
	}
	p.SetGameMode(Survival)
	if p.Flying() {
		t.Fatal("still flying in survival")
	}
}

func TestClientCommandRespawn(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	respawn := body(func(w *writer) { w.varint(0) })
	p.conn = newTestConn()
	dispatchPlay(t, ts.Server, p, "minecraft:client_command", respawn)
	ts.RunPosted()
	if m.respawns != 0 {
		t.Fatal("respawned without being dead")
	}
	p.ShowDeathScreen(Text("You died!"))
	take(t, p.conn)
	dispatchPlay(t, ts.Server, p, "minecraft:client_command", respawn)
	ts.RunPosted()
	if m.respawns != 1 {
		t.Fatalf("respawns %d", m.respawns)
	}
	// request stats (1) is not a respawn
	dispatchPlay(t, ts.Server, p, "minecraft:client_command", body(func(w *writer) { w.varint(1) }))
	ts.RunPosted()
	if m.respawns != 1 {
		t.Errorf("respawns %d after a stats request", m.respawns)
	}
}

func TestSwingHandlersPerVersion(t *testing.T) {
	for _, v := range versions {
		ts, m := newCombatServer(t)
		p := ts.Join("A")
		p.ver = v
		p.conn = newTestConn()
		if v.protocol < 777 {
			dispatchPlay(t, ts.Server, p, "minecraft:swing", body(func(w *writer) { w.varint(1) }))
		} else {
			dispatchPlay(t, ts.Server, p, "minecraft:punch", nil)
		}
		ts.RunPosted()
		if m.swings != 1 {
			t.Errorf("%s: swings %d", v.name, m.swings)
		}
	}
}

// ---- placing ----

func expectedPlace(x, y, z int, face int8) (int, int, int) {
	return x + faceDX[face], y + faceDY[face], z + faceDZ[face]
}

func TestPlaceAllFaces(t *testing.T) {
	for face := int8(0); face < 6; face++ {
		ts, m := newCombatServer(t)
		p := ts.Join("A")
		p.conn = newTestConn()
		w := ts.World()
		// keep the player away from the blocks being placed
		ts.Move(p, 30, 64, 30)
		w.SetBlock(10, 70, 10, MustBlock("stone"))
		take(t, p.conn) // the block itself is sent to the player as well
		p.Inventory().SetItem(0, NewItem("stone", 8))
		dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 10, 70, 10, face, 0.5, 1))
		ts.RunPosted()
		x, y, z := expectedPlace(10, 70, 10, face)
		if got := w.Block(x, y, z); got != MustBlock("stone") {
			t.Errorf("face %d: no stone at %d %d %d (%v)", face, x, y, z, got)
		}
		if left := p.Inventory().Held().Count; left != 7 {
			t.Errorf("face %d: %d items left", face, left)
		}
		if m.places != 1 {
			t.Errorf("face %d: placed %d times", face, m.places)
		}
		// the client is told and its sequence acknowledged
		got := ids(take(t, p.conn))
		if !slices.Contains(got, defaultVersion.playID("minecraft:block_changed_ack")) {
			t.Errorf("face %d: no block changed ack: %x", face, got)
		}
		if !slices.Contains(got, defaultVersion.playID("minecraft:block_update")) {
			t.Errorf("face %d: no block update: %x", face, got)
		}
	}
}

func TestPlaceIntoReplaceable(t *testing.T) {
	ts, _ := newCombatServer(t)
	p := ts.Join("A")
	ts.Move(p, 30, 64, 30)
	w := ts.World()
	w.SetBlock(4, 70, 4, MustBlock("water"))
	p.Inventory().SetItem(0, NewItem("stone", 2))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 4, 70, 4, 1, 0.5, 2))
	ts.RunPosted()
	if got := w.Block(4, 70, 4); got != MustBlock("stone") {
		t.Errorf("water was not replaced: %v", got)
	}
}

func TestPlaceRefused(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	p.conn = newTestConn()
	ts.Move(p, 30, 64, 30)
	w := ts.World()
	w.SetBlock(10, 70, 10, MustBlock("stone"))
	take(t, p.conn)
	p.Inventory().SetItem(0, NewItem("stone", 8))
	m.placeOK = false
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 10, 70, 10, 1, 0.5, 7))
	ts.RunPosted()
	if got := w.Block(10, 71, 10); got != Air {
		t.Error("the refused block was placed")
	}
	if left := p.Inventory().Held().Count; left != 8 {
		t.Errorf("%d items left after a refusal", left)
	}
	frames := take(t, p.conn)
	var ack bool
	var reset []frame
	for _, f := range frames {
		if f.id == defaultVersion.playID("minecraft:block_changed_ack") {
			ack = true
			r := newReader(f.body)
			if seq := r.varint(); seq != 7 {
				t.Errorf("ack sequence %d, want 7", seq)
			}
		}
		if f.id == defaultVersion.playID("minecraft:block_update") {
			reset = append(reset, f)
		}
	}
	if !ack {
		t.Error("no block changed ack after a refusal")
	}
	// the clicked block and the place the client put its block are sent again
	if len(reset) != 2 {
		t.Fatalf("%d block updates after a refusal, want 2", len(reset))
	}
	want := map[[3]int]BlockState{
		{10, 70, 10}: defaultVersion.block(MustBlock("stone")),
		{10, 71, 10}: Air,
	}
	for _, f := range reset {
		r := newReader(f.body)
		v := r.i64()
		x, y, z := int(v>>38), int((v<<52)>>52), int((v<<26)>>38)
		if state := BlockState(r.varint()); state != want[[3]int{x, y, z}] {
			t.Errorf("block %d %d %d sent back as %d", x, y, z, state)
		}
	}
}

func TestPlaceRefusedWhenTaken(t *testing.T) {
	ts, _ := newCombatServer(t)
	p := ts.Join("A")
	ts.Move(p, 30, 64, 30)
	w := ts.World()
	w.SetBlock(10, 70, 10, MustBlock("stone"))
	w.SetBlock(10, 71, 10, MustBlock("dirt"))
	take(t, p.conn)
	p.Inventory().SetItem(0, NewItem("stone", 8))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 10, 70, 10, 1, 0.5, 3))
	ts.RunPosted()
	if got := w.Block(10, 71, 10); got != MustBlock("dirt") {
		t.Error("the block was placed over another block")
	}
	if left := p.Inventory().Held().Count; left != 8 {
		t.Errorf("%d items left", left)
	}
}

func TestPlaceTurnedBlocks(t *testing.T) {
	// logs follow the clicked face; stairs and slabs turn top or bottom
	cases := []struct {
		name   string
		block  string
		face   int8
		yaw    float32
		cursor float64
		prop   string
		want   string
	}{
		{"log up", "oak_log", 1, 0, 0.5, "axis", "y"},
		{"log east", "oak_log", 5, 0, 0.5, "axis", "x"},
		{"log north", "oak_log", 2, 0, 0.5, "axis", "z"},
		{"stairs on top", "oak_stairs", 1, 0, 0.9, "half", "bottom"},
		{"stairs top", "oak_stairs", 3, 0, 0.7, "half", "top"},
		{"stairs bottom", "oak_stairs", 3, 0, 0.2, "half", "bottom"},
		{"stairs under a block", "oak_stairs", 0, 0, 0.2, "half", "top"},
		{"slab under a block", "oak_slab", 0, 0, 0.2, "type", "top"},
		{"slab on top", "oak_slab", 1, 0, 0.9, "type", "bottom"},
		// stairs, doors and fence gates face the way the player looks
		{"stairs south", "oak_stairs", 3, 0, 0.2, "facing", "south"},
		{"stairs east", "oak_stairs", 3, -90, 0.2, "facing", "east"},
		{"door north", "oak_door", 1, 180, 0.5, "facing", "north"},
		{"fence gate west", "oak_fence_gate", 1, 90, 0.5, "facing", "west"},
		// the others face the player
		{"furnace north", "furnace", 1, 0, 0.5, "facing", "north"},
		{"chest east", "chest", 1, 90, 0.5, "facing", "east"},
		// the client adds up turns past ±180
		{"stairs yaw 400", "oak_stairs", 1, 400, 0.5, "facing", "south"},
		{"stairs yaw 450", "oak_stairs", 1, 450, 0.5, "facing", "west"},
		{"stairs yaw -500", "oak_stairs", 1, -500, 0.5, "facing", "north"},
		{"furnace yaw 450", "furnace", 1, 450, 0.5, "facing", "east"},
		{"end rod", "end_rod", 4, 0, 0.5, "facing", "west"},
	}
	for _, c := range cases {
		got := placeState(MustBlock(c.block), c.face, c.yaw, c.cursor)
		if v, _ := got.Property(c.prop); v != c.want {
			t.Errorf("%s: %s = %q, want %q", c.name, c.prop, v, c.want)
		}
	}
}

// ---- falling ----

func TestFallTracking(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	ts.MoveTo(p, 0.5, 70, 0.5, false)
	ts.MoveTo(p, 0.5, 67, 0.5, false)
	if got := p.FallDistance(); math.Abs(got-3) > 1e-9 {
		t.Errorf("fall distance %v", got)
	}
	if len(m.landed) != 0 {
		t.Error("landed while still falling")
	}
	ts.MoveTo(p, 0.5, 64, 0.5, true)
	if len(m.landed) != 1 || math.Abs(m.landed[0]-6) > 1e-9 {
		t.Errorf("landed %v, want once with 6", m.landed)
	}
	if p.FallDistance() != 0 {
		t.Error("the fall distance was not reset")
	}
	// walking on the ground does not count as a fall
	ts.MoveTo(p, 1.5, 64, 0.5, true)
	if len(m.landed) != 1 {
		t.Errorf("landed %v while walking", m.landed)
	}
}

// ---- consuming ----

func TestConsumeOnce(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	ts.Tick(1)
	p.Inventory().SetItem(0, NewItem("apple", 3))
	ts.UseItem(p, MainHand)
	if p.usingSince == 0 {
		t.Fatal("the use did not start")
	}
	ticks := int(defaultConsumeSeconds * 20)
	ts.Tick(ticks - 1)
	if len(m.consumed) != 0 {
		t.Fatalf("consumed after %d ticks", ticks-1)
	}
	ts.Tick(1)
	if !slices.Equal(m.consumed, []string{"apple"}) {
		t.Fatalf("consumed %v", m.consumed)
	}
	if len(m.released) != 1 || m.released[0] != ticks {
		t.Errorf("released %v", m.released)
	}
	if p.UsingItemTicks() != 0 {
		t.Error("the use did not end")
	}
	ts.Tick(100)
	if len(m.consumed) != 1 {
		t.Errorf("consumed %d times", len(m.consumed))
	}
}

func TestConsumeCustomFood(t *testing.T) {
	// a module's own food (Food) and an item with its own consume time
	for _, c := range []struct {
		name  string
		stack ItemStack
		ticks int
	}{
		{"food", ItemStack{Type: MustItem("stick"), Count: 1, Food: true}, 32},
		{"seconds", ItemStack{Type: MustItem("stick"), Count: 1, ConsumeSeconds: 2.5}, 50},
		{"half a second", ItemStack{Type: MustItem("stick"), Count: 1, ConsumeSeconds: 0.5}, 10},
	} {
		ts, m := newCombatServer(t)
		p := ts.Join("A")
		ts.Tick(1)
		p.Inventory().SetItem(0, c.stack)
		ts.UseItem(p, MainHand)
		ts.Tick(c.ticks - 1)
		if len(m.consumed) != 0 {
			t.Fatalf("%s: consumed after %d ticks", c.name, c.ticks-1)
		}
		ts.Tick(1)
		if !slices.Equal(m.consumed, []string{"stick"}) {
			t.Errorf("%s: consumed %v", c.name, m.consumed)
		}
	}
}

func TestNotConsumed(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	ts.Tick(1)
	p.Inventory().SetItem(0, NewItem("bow", 1))
	ts.UseItem(p, MainHand)
	ts.Tick(int(defaultConsumeSeconds*20) * 3)
	if len(m.consumed) != 0 || len(m.released) != 0 {
		t.Errorf("a bow was consumed or released by itself: %v %v", m.consumed, m.released)
	}
	if p.UsingItemTicks() == 0 {
		t.Error("the bow stopped being used")
	}
}

// TestUsingStopsWhenTheItemChanges checks that an item stops being used, without a release, when
// the hand no longer holds it, so that a stale use does not keep a shield from being raised.
func TestUsingStopsWhenTheItemChanges(t *testing.T) {
	m := &combatModule{}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	a := ts.Join("A")
	ts.Tick(1) // the use timer counts from a tick after 0
	a.Inventory().SetItem(0, NewItem("bow", 1))
	ts.UseItem(a, MainHand)
	ts.Tick(1)
	if _, _, ok := a.UsingItem(); !ok {
		t.Fatal("the bow is not in use")
	}
	// the bow leaves the hand without the slot changing (moved in the inventory)
	a.Inventory().SetItem(0, NewItem("iron_sword", 1))
	ts.Tick(1)
	if _, _, ok := a.UsingItem(); ok {
		t.Fatal("the bow is still in use after it left the hand")
	}
	// now the shield in the off hand can be raised
	a.Inventory().SetItem(SlotOffhand, NewItem("shield", 1))
	ts.UseItem(a, OffHand)
	ts.Tick(1)
	if _, item, ok := a.UsingItem(); !ok || item.Type.Name() != "shield" {
		t.Fatalf("the shield was not raised: %v %v", item, ok)
	}
}

// TestHorizontalFacing checks the vanilla Direction.fromYRot, also for yaws past ±180.
func TestHorizontalFacing(t *testing.T) {
	cases := map[float32]string{
		0: "south", 44: "south", 45: "west", 90: "west", 135: "north", 180: "north", -180: "north",
		-135: "east", -90: "east", -46: "east", -45: "south", 360: "south", 400: "south", 450: "west", -500: "north",
		720 + 270: "east",
	}
	for yaw, want := range cases {
		if got := horizontalFacing(yaw); got != want {
			t.Errorf("yaw %v: %s, want %s", yaw, got, want)
		}
	}
}

// TestPlaceOutsideHeight checks that a block is not placed above or below the world and the
// item is kept.
func TestPlaceOutsideHeight(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	ts.Move(p, 30, 64, 30)
	w := ts.World()
	top := worldMinY + worldHeight - 1
	w.SetBlock(10, top, 10, MustBlock("stone"))
	p.Inventory().SetItem(0, NewItem("stone", 8))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 10, top, 10, 1, 0.5, 1))
	ts.RunPosted()
	if m.places != 0 {
		t.Error("the handlers were asked about a block above the world")
	}
	if left := p.Inventory().Held().Count; left != 8 {
		t.Errorf("%d items left", left)
	}
	if ts.Place(p, 10, worldMinY-1, 10) {
		t.Error("a block below the world was placed")
	}
	if left := p.Inventory().Held().Count; left != 8 {
		t.Errorf("%d items left after a place below the world", left)
	}
}

// TestPlaceNothingChanged checks that the item is kept when the block did not change.
func TestPlaceNothingChanged(t *testing.T) {
	ts, _ := newCombatServer(t)
	p := ts.Join("A")
	ts.Move(p, 30, 64, 30)
	ts.World().SetBlock(10, 70, 10, MustBlock("stone"))
	p.Inventory().SetItem(0, NewItem("stone", 8))
	if ts.Place(p, 10, 70, 10) {
		t.Error("placing stone on stone was reported as placed")
	}
	if left := p.Inventory().Held().Count; left != 8 {
		t.Errorf("%d items left", left)
	}
}

// TestPlaceInsideOtherPlayer checks that a block cannot go into another player, but can into
// a spectator.
func TestPlaceInsideOtherPlayer(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	b := ts.Join("B")
	ts.Move(p, 30, 64, 30)
	ts.Move(b, 10.5, 71, 10.5)
	w := ts.World()
	w.SetBlock(10, 70, 10, MustBlock("stone"))
	p.Inventory().SetItem(0, NewItem("stone", 8))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 10, 70, 10, 1, 0.5, 1))
	ts.RunPosted()
	if m.places != 0 || w.Block(10, 71, 10) != Air {
		t.Fatal("a block was placed inside another player")
	}
	b.SetGameMode(Spectator)
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 10, 70, 10, 1, 0.5, 2))
	ts.RunPosted()
	if w.Block(10, 71, 10) != MustBlock("stone") {
		t.Fatal("a block could not be placed inside a spectator")
	}
}

// TestUseItemOnBadInput checks that an unknown face clicks nothing but is still answered, and
// that an unknown hand is the main hand.
func TestUseItemOnBadInput(t *testing.T) {
	ts, m := newCombatServer(t)
	p := ts.Join("A")
	p.conn = newTestConn()
	ts.Move(p, 30, 64, 30)
	ts.World().SetBlock(10, 70, 10, MustBlock("stone"))
	take(t, p.conn)
	p.Inventory().SetItem(0, NewItem("stone", 8))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(MainHand, 10, 70, 10, 9, 0.5, 4))
	ts.RunPosted()
	if m.places != 0 {
		t.Fatal("a block was placed on face 9")
	}
	if !slices.Contains(ids(take(t, p.conn)), defaultVersion.playID("minecraft:block_changed_ack")) {
		t.Fatal("face 9 was not acknowledged")
	}
	dispatchPlay(t, ts.Server, p, "minecraft:use_item_on", useItemOnBody(Hand(7), 10, 70, 10, 1, 0.5, 5))
	ts.RunPosted()
	if m.places != 1 || p.Inventory().Held().Count != 7 {
		t.Fatalf("hand 7 did not place with the main hand: %d places, %d left", m.places, p.Inventory().Held().Count)
	}
	p.Inventory().SetItem(0, NewItem("snowball", 4))
	dispatchPlay(t, ts.Server, p, "minecraft:use_item", useItemBody(Hand(-3), 6))
	ts.RunPosted()
	if len(m.hands) != 1 || m.hands[0] != MainHand {
		t.Fatalf("use item hands %v", m.hands)
	}
}
