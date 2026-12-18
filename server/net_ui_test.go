package server

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

// varlong reads a varint-encoded long.
func (r *reader) varlong() int64 {
	var v uint64
	var s uint
	for {
		if r.off >= len(r.b) {
			r.fail()
			return 0
		}
		b := r.b[r.off]
		r.off++
		v |= uint64(b&0x7f) << s
		if b&0x80 == 0 {
			return int64(v)
		}
		s += 7
		if s > 63 {
			r.fail()
			return 0
		}
	}
}

// u16 reads an unsigned short.
func (r *reader) u16() uint16 { return uint16(r.i16()) }

// uiTestPlayer is a player that is not on the server, for the packets one player gets.
func uiTestPlayer(s *Server, v *version) *Player {
	p := &Player{s: s, eid: 5, uuid: OfflineUUID("UIPlayer"), name: "UIPlayer", conn: newTestConn(), ver: v, messages: []Component{}}
	p.initState()
	p.online = true
	return p
}

// onePacket checks that a builder made one packet with the given name and returns its body.
func onePacket(t *testing.T, v *version, name string, pkt []byte) *reader {
	t.Helper()
	if pkt == nil {
		t.Fatalf("%s: no packet", name)
	}
	fs := splitFrames(t, pkt)
	if len(fs) != 1 || fs[0].id != v.playID(name) {
		t.Fatalf("%s: got %x", name, ids(fs))
	}
	return newReader(fs[0].body)
}

// expectEnd checks that a reader consumed the whole body.
func expectEnd(t *testing.T, r *reader, what string) {
	t.Helper()
	if r.err != nil || r.off != len(r.b) {
		t.Fatalf("%s: %v, %d of %d bytes read", what, r.err, r.off, len(r.b))
	}
}

func TestTitleAndTabPackets(t *testing.T) {
	s := newTestServer(t, Config{})
	title, sub := Text("Hello").Color("gold"), Text("world")
	for _, v := range versions {
		r := onePacket(t, v, "minecraft:set_title_text", v.titleTextPacket(title))
		if !bytes.Equal(r.rest(), title.nbt()) {
			t.Errorf("%s title text", v.name)
		}
		r = onePacket(t, v, "minecraft:set_subtitle_text", v.subtitleTextPacket(sub))
		if !bytes.Equal(r.rest(), sub.nbt()) {
			t.Errorf("%s subtitle text", v.name)
		}
		r = onePacket(t, v, "minecraft:set_titles_animation", v.titlesAnimationPacket(5, 40, 10))
		if r.i32() != 5 || r.i32() != 40 || r.i32() != 10 {
			t.Errorf("%s animation times", v.name)
		}
		expectEnd(t, r, v.name+" animation")
		r = onePacket(t, v, "minecraft:clear_titles", v.clearTitlesPacket(true))
		if !r.bool() {
			t.Errorf("%s clear titles did not reset", v.name)
		}
		r = onePacket(t, v, "minecraft:tab_list", v.tabListPacket(title, nil))
		if !bytes.Equal(r.b, append(title.nbt(), Text("").nbt()...)) {
			t.Errorf("%s tab list body", v.name)
		}
	}
	// the send functions write the packets to the player
	p := uiTestPlayer(s, defaultVersion)
	p.sendTitle(title, sub, 5, 40, 10)
	p.sendClearTitle()
	p.SetTabList(Text("head"), Text("foot"))
	if got := ids(take(t, p.conn)); len(got) != 5 {
		t.Fatalf("title packets: %x", got)
	}
}

func TestSoundPacket(t *testing.T) {
	for _, v := range versions {
		r := onePacket(t, v, "minecraft:sound", v.soundPacket("entity.experience_orb.pickup", "player", 10, 64, -3.5, 1, 0.8))
		if id, want := r.varint(), v.id("sound_event", "entity.experience_orb.pickup")+1; id != want {
			t.Errorf("%s sound id %d, want %d", v.name, id, want)
		}
		if cat := r.varint(); cat != 7 {
			t.Errorf("%s sound category %d", v.name, cat)
		}
		if x, y, z := r.i32(), r.i32(), r.i32(); x != 80 || y != 512 || z != -28 {
			t.Errorf("%s sound position %d %d %d", v.name, x, y, z)
		}
		if vol, pitch := r.f32(), r.f32(); vol != 1 || pitch != 0.8 {
			t.Errorf("%s sound volume %v pitch %v", v.name, vol, pitch)
		}
		r.i64()
		expectEnd(t, r, v.name+" sound")

		// a name the version does not know is sent inline as a custom sound
		r = onePacket(t, v, "minecraft:sound", v.soundPacket("my_pack.pling", "master", 0, 0, 0, 1, 1))
		if r.varint() != 0 {
			t.Errorf("%s custom sound did not use id 0", v.name)
		}
		if name := r.str(); name != "minecraft:my_pack.pling" {
			t.Errorf("%s custom sound name %q", v.name, name)
		}
		if r.bool() {
			t.Errorf("%s custom sound had a fixed range", v.name)
		}
	}
}

func TestParticlePackets(t *testing.T) {
	dust := Particle{Name: "dust", X: 1, Y: 2, Z: 3, DX: 0.5, DY: 0.25, DZ: 0.125, Speed: 0.1, Count: 12, Color: 0xff8800, Size: 1.5, Force: true}
	for _, v := range versions {
		r := onePacket(t, v, "minecraft:level_particles", v.particlePacket(dust))
		id := v.id("particle_type", "dust")
		if v.protocol < 777 {
			if !r.bool() || !r.bool() {
				t.Errorf("%s particle flags", v.name)
			}
			if r.f64() != 1 || r.f64() != 2 || r.f64() != 3 {
				t.Errorf("%s particle position", v.name)
			}
			if r.f32() != 0.5 || r.f32() != 0.25 || r.f32() != 0.125 || r.f32() != 0.1 {
				t.Errorf("%s particle spread and speed", v.name)
			}
			if n := r.i32(); n != 12 {
				t.Errorf("%s particle count %d", v.name, n)
			}
			if got := r.varint(); got != id {
				t.Errorf("%s particle id %d, want %d", v.name, got, id)
			}
		} else {
			if got := r.varint(); got != id {
				t.Errorf("%s particle id %d, want %d", v.name, got, id)
			}
			if got := r.i32(); got != 0xff8800 {
				t.Errorf("%s dust color %#x", v.name, got)
			}
			if got := r.f32(); got != 1.5 {
				t.Errorf("%s dust size %v", v.name, got)
			}
			r.bool()
			r.bool()
			r.f64()
			r.f64()
			r.f64()
			for range 3 {
				r.f32() // spread
			}
			for range 3 {
				if got := r.f32(); got != 0.1 {
					t.Errorf("%s particle speed %v", v.name, got)
				}
			}
			if n := r.varint(); n != 12 {
				t.Errorf("%s particle count %d", v.name, n)
			}
			if rand := r.varint(); rand != 0 {
				t.Errorf("%s particle randomization %d", v.name, rand)
			}
		}
		if v.protocol < 777 {
			if got := r.i32(); got != 0xff8800 {
				t.Errorf("%s dust color %#x", v.name, got)
			}
			if got := r.f32(); got != 1.5 {
				t.Errorf("%s dust size %v", v.name, got)
			}
		}
		expectEnd(t, r, v.name+" dust")

		// a block particle carries the block state, converted for the version
		stone := MustBlock("stone")
		r = onePacket(t, v, "minecraft:level_particles", v.particlePacket(Particle{Name: "block", Block: stone, Count: 1}))
		if v.protocol < 777 {
			r.bool()
			r.bool()
			r.f64()
			r.f64()
			r.f64()
			for range 4 {
				r.f32()
			}
			r.i32()
			r.varint()
			if got, want := r.varint(), int32(v.block(stone)); got != want {
				t.Errorf("%s block particle state %d, want %d", v.name, got, want)
			}
		} else {
			r.varint()
			if got, want := r.varint(), int32(v.block(stone)); got != want {
				t.Errorf("%s block particle state %d, want %d", v.name, got, want)
			}
			r.bool()
			r.bool()
			for range 3 {
				r.f64()
			}
			for range 6 {
				r.f32()
			}
			r.varint()
			r.varint()
		}
		expectEnd(t, r, v.name+" block particle")
	}
	// an unknown particle is dropped rather than sent with the wrong shape
	for _, v := range versions {
		if pkt := v.particlePacket(Particle{Name: "no_such_particle"}); pkt != nil {
			t.Errorf("%s sent an unknown particle", v.name)
		}
	}
}

func TestBossBarPackets(t *testing.T) {
	b := &BossBar{id: randomUUID(), title: Text("Dragon"), progress: 0.75, color: "red", style: "notched_10"}
	for _, v := range versions {
		r := onePacket(t, v, "minecraft:boss_event", v.bossBarPacket(0, b))
		if r.uuid() != b.id || r.varint() != 0 {
			t.Errorf("%s boss bar id and action", v.name)
		}
		if !bytes.Equal(r.rest()[:len(b.title.nbt())], b.title.nbt()) {
			t.Errorf("%s boss bar title", v.name)
		}
		r = onePacket(t, v, "minecraft:boss_event", v.bossBarPacket(1, b))
		r.uuid()
		if r.varint() != 1 {
			t.Errorf("%s boss bar remove action", v.name)
		}
		expectEnd(t, r, v.name+" boss bar remove")
		r = onePacket(t, v, "minecraft:boss_event", v.bossBarPacket(2, b))
		r.uuid()
		r.varint()
		if got := r.f32(); got != 0.75 {
			t.Errorf("%s boss bar progress %v", v.name, got)
		}
		expectEnd(t, r, v.name+" boss bar progress")
		r = onePacket(t, v, "minecraft:boss_event", v.bossBarPacket(4, b))
		r.uuid()
		r.varint()
		if color, style := r.varint(), r.varint(); color != 2 || style != 2 {
			t.Errorf("%s boss bar style %d %d", v.name, color, style)
		}
		expectEnd(t, r, v.name+" boss bar style")
	}
}

// takeOne checks that one packet of the named kind came out of a connection.
func takeOne(t *testing.T, p *Player, name string) *reader {
	t.Helper()
	fs := take(t, p.conn)
	if len(fs) != 1 || fs[0].id != p.ver.playID(name) {
		t.Fatalf("%s: got %x", name, ids(fs))
	}
	return newReader(fs[0].body)
}

func TestSidebar(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	v := p.ver
	p.SetSidebar(Text("Board"), []Component{Text("one"), Text("two")})
	fs := take(t, p.conn)
	if len(fs) != 4 || fs[0].id != v.playID("minecraft:set_objective") || fs[1].id != v.playID("minecraft:set_display_objective") {
		t.Fatalf("sidebar create: %x", ids(fs))
	}
	r := newReader(fs[1].body)
	if pos, name := r.u8(), r.str(); pos != 1 || name != sidebarObjective {
		t.Fatalf("sidebar slot %d %q", pos, name)
	}

	// changing one line and the title sends only those
	p.SetSidebar(Text("Board!"), []Component{Text("one"), Text("TWO")})
	fs = take(t, p.conn)
	if len(fs) != 2 || fs[0].id != v.playID("minecraft:set_objective") || fs[1].id != v.playID("minecraft:set_score") {
		t.Fatalf("sidebar update: %x", ids(fs))
	}
	r = newReader(fs[0].body)
	r.str()
	if mode := r.u8(); mode != 2 {
		t.Fatalf("sidebar update mode %d", mode)
	}
	r = newReader(fs[1].body)
	if holder, obj, score := r.str(), r.str(), r.varint(); holder != "#1" || obj != sidebarObjective || score != 14 {
		t.Fatalf("sidebar line %q %q %d", holder, obj, score)
	}

	// a shorter sidebar resets the lines that went away
	p.SetSidebar(Text("Board!"), []Component{Text("one")})
	fs = take(t, p.conn)
	if len(fs) != 1 || fs[0].id != v.playID("minecraft:reset_score") {
		t.Fatalf("sidebar shrink: %x", ids(fs))
	}

	// removing the sidebar clears the slot and the objective
	p.SetSidebar(nil, nil)
	fs = take(t, p.conn)
	if len(fs) != 2 || fs[0].id != v.playID("minecraft:set_display_objective") || fs[1].id != v.playID("minecraft:set_objective") {
		t.Fatalf("sidebar remove: %x", ids(fs))
	}
	r = newReader(fs[1].body)
	r.str()
	if mode := r.u8(); mode != 1 {
		t.Fatalf("sidebar remove mode %d", mode)
	}
	if p.sidebar != nil {
		t.Fatal("sidebar state not cleared")
	}
}

func TestTeamDiff(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	v := p.ver
	base := Team{Name: "blue", Prefix: Text("[B]"), Color: "blue", NameTags: "always", Collision: "always", Members: []string{"Ann", "Bob"}}
	p.SetTeam(base)
	fs := take(t, p.conn)
	if len(fs) != 1 || fs[0].id != v.playID("minecraft:set_player_team") {
		t.Fatalf("team create: %x", ids(fs))
	}
	r := newReader(fs[0].body)
	r.str()
	if action := r.u8(); action != 0 {
		t.Fatalf("team create action %d", action)
	}
	// the settings are the display name, prefix, suffix, name tag visibility, collision rule,
	// an optional color and the flags byte
	if !bytes.Equal(r.b[r.off:r.off+len(Text("blue").nbt())], Text("blue").nbt()) {
		t.Fatal("team display name")
	}
	r.off += len(Text("blue").nbt())
	if !bytes.Equal(r.b[r.off:r.off+len(Text("[B]").nbt())], Text("[B]").nbt()) {
		t.Fatal("team prefix")
	}
	r.off += len(Text("[B]").nbt())
	if !bytes.Equal(r.b[r.off:r.off+len(Text("").nbt())], Text("").nbt()) {
		t.Fatal("team suffix")
	}
	r.off += len(Text("").nbt())
	if vis, col := r.varint(), r.varint(); vis != 0 || col != 0 {
		t.Fatalf("team visibility and collision %d %d", vis, col)
	}
	if !r.bool() || r.varint() != 9 {
		t.Fatal("team color blue")
	}
	if flags := r.u8(); flags != 0 {
		t.Fatalf("team flags %#x", flags)
	}
	if n := r.varint(); n != 2 {
		t.Fatalf("team members %d", n)
	}
	for _, want := range []string{"Ann", "Bob"} {
		if got := r.str(); got != want {
			t.Fatalf("team member %q, want %q", got, want)
		}
	}
	expectEnd(t, r, "team create")

	// changing settings sends an update, then the members that joined or left
	next := base
	next.Color = "red"
	next.Members = []string{"Bob", "Cid"}
	p.SetTeam(next)
	fs = take(t, p.conn)
	if len(fs) != 3 || fs[0].id != v.playID("minecraft:set_player_team") {
		t.Fatalf("team update: %x", ids(fs))
	}
	ur := newReader(fs[0].body)
	ur.str()
	if action := ur.u8(); action != 2 {
		t.Fatalf("team update action")
	}
	r = newReader(fs[1].body)
	r.str()
	if action := r.u8(); action != 3 {
		t.Fatalf("team join action %d", action)
	}
	if n, m := r.varint(), r.str(); n != 1 || m != "Cid" {
		t.Fatalf("team joined %d %q", n, m)
	}
	r = newReader(fs[2].body)
	r.str()
	if action := r.u8(); action != 4 {
		t.Fatalf("team leave action %d", action)
	}
	if n, m := r.varint(), r.str(); n != 1 || m != "Ann" {
		t.Fatalf("team left %d %q", n, m)
	}
}

func TestBelowName(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	v := p.ver
	p.SetBelowName(Text("hp"))
	fs := take(t, p.conn)
	if len(fs) != 2 {
		t.Fatalf("below name create: %x", ids(fs))
	}
	r := newReader(fs[1].body)
	if pos, name := r.u8(), r.str(); pos != 2 || name != belowNameObjective {
		t.Fatalf("below name slot %d %q", pos, name)
	}
	p.SetBelowNameScore("Ann", 18)
	r = takeOne(t, p, "minecraft:set_score")
	if holder, obj, score := r.str(), r.str(), r.varint(); holder != "Ann" || obj != belowNameObjective || score != 18 {
		t.Fatalf("below name score %q %q %d", holder, obj, score)
	}
	p.SetBelowName(nil)
	fs = take(t, p.conn)
	if len(fs) != 2 || fs[0].id != v.playID("minecraft:set_display_objective") {
		t.Fatalf("below name remove: %x", ids(fs))
	}
	if p.belowName != nil {
		t.Fatal("below name state not cleared")
	}
}

func TestEffectAttributeExperience(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	for _, v := range versions {
		p.ver = v
		r := onePacket(t, v, "minecraft:update_mob_effect", v.effectPacket(9, PotionEffect{Type: "speed", Amplifier: 1, Duration: 200, Particles: true, Icon: true}))
		if eid, id := r.varint(), r.varint(); eid != 9 || id != v.id("mob_effect", "speed") {
			t.Errorf("%s effect %d %d", v.name, eid, id)
		}
		if amp, dur, flags := r.varint(), r.varint(), r.u8(); amp != 1 || dur != 200 || flags != 0x06 {
			t.Errorf("%s effect fields %d %d %#x", v.name, amp, dur, flags)
		}
		expectEnd(t, r, v.name+" effect")

		r = onePacket(t, v, "minecraft:remove_mob_effect", v.removeEffectPacket(9, "speed"))
		if eid, id := r.varint(), r.varint(); eid != 9 || id != v.id("mob_effect", "speed") {
			t.Errorf("%s remove effect", v.name)
		}

		r = onePacket(t, v, "minecraft:update_attributes", v.attributePacket(9, "movement_speed", 0.2))
		if eid, n, id := r.varint(), r.varint(), r.varint(); eid != 9 || n != 1 || id != v.id("attribute", "movement_speed") {
			t.Errorf("%s attribute ids %d %d %d", v.name, eid, n, id)
		}
		if base := r.f64(); base != 0.2 {
			t.Errorf("%s attribute base %v", v.name, base)
		}
		if mods := r.varint(); mods != 0 {
			t.Errorf("%s attribute modifiers %d", v.name, mods)
		}
		expectEnd(t, r, v.name+" attribute")

		r = onePacket(t, v, "minecraft:set_experience", v.experiencePacket(0.5, 7))
		if bar, level := r.f32(), r.varint(); bar != 0.5 || level != 7 {
			t.Errorf("%s experience %v %d", v.name, bar, level)
		}
		r.varint()
		expectEnd(t, r, v.name+" experience")
	}
	p.ver = defaultVersion
	p.AddEffect(PotionEffect{Type: "speed", Duration: 200})
	p.RemoveEffect("speed")
	p.SetAttribute("scale", 2)
	p.SetExperience(3, 0.5)
	if got := ids(take(t, p.conn)); len(got) != 4 {
		t.Fatalf("effect packets: %x", got)
	}
	// an effect the version does not know is not sent
	for _, v := range versions {
		if pkt := v.effectPacket(1, PotionEffect{Type: "no_such_effect"}); pkt != nil {
			t.Errorf("%s sent an unknown effect", v.name)
		}
		if pkt := v.attributePacket(1, "no_such_attribute", 1); pkt != nil {
			t.Errorf("%s sent an unknown attribute", v.name)
		}
	}
}

func TestTimeWeatherResourcePack(t *testing.T) {
	for _, v := range versions {
		r := onePacket(t, v, "minecraft:set_time", v.timePacket(1234, 6000, true))
		if age := r.i64(); age != 1234 {
			t.Errorf("%s time age %d", v.name, age)
		}
		if n, clock := r.varint(), r.varint(); n != 1 || clock != 0 {
			t.Errorf("%s clocks %d %d", v.name, n, clock)
		}
		if ticks := r.varlong(); ticks != 6000 {
			t.Errorf("%s time of day %d", v.name, ticks)
		}
		if partial, rate := r.f32(), r.f32(); partial != 0 || rate != 1 {
			t.Errorf("%s clock %v %v", v.name, partial, rate)
		}
		expectEnd(t, r, v.name+" time")

		for _, c := range []struct {
			rain   bool
			reason byte
			level  float32
		}{{true, 1, 1}, {false, 2, 0}} {
			fs := splitFrames(t, v.weatherPacket(c.rain))
			if len(fs) != 2 || fs[0].id != v.playID("minecraft:game_event") || fs[1].id != v.playID("minecraft:game_event") {
				t.Fatalf("%s weather %v: got %x", v.name, c.rain, ids(fs))
			}
			r = newReader(fs[0].body)
			if reason := r.u8(); reason != c.reason {
				t.Errorf("%s weather %v reason %d", v.name, c.rain, reason)
			}
			r.f32()
			expectEnd(t, r, v.name+" weather reason")
			r = newReader(fs[1].body)
			if typ, level := r.u8(), r.f32(); typ != 7 || level != c.level {
				t.Errorf("%s weather %v level %d %v", v.name, c.rain, typ, level)
			}
			expectEnd(t, r, v.name+" weather level")
		}

		id := randomUUID()
		r = onePacket(t, v, "minecraft:resource_pack_push", v.resourcePackPushPacket(id, "https://example.com/p.zip", "abc", true, Text("please")))
		if r.uuid() != id || r.str() != "https://example.com/p.zip" || r.str() != "abc" {
			t.Errorf("%s resource pack", v.name)
		}
		if !r.bool() {
			t.Errorf("%s resource pack not required", v.name)
		}
		if !r.bool() || !bytes.Equal(r.rest(), Text("please").nbt()) {
			t.Errorf("%s resource pack prompt", v.name)
		}
	}
}

// resourcePackRecorder is a module that keeps the resource pack answers.
type resourcePackRecorder struct {
	got []string
}

func (m *resourcePackRecorder) Name() string { return "respack" }
func (m *resourcePackRecorder) OnResourcePack(p *Player, id UUID, status string) {
	m.got = append(m.got, p.Name()+" "+id.String()+" "+status)
}

func TestResourcePackStatus(t *testing.T) {
	m := &resourcePackRecorder{}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("Ann")
	id := randomUUID()
	for status, want := range map[int32]string{0: "loaded", 1: "declined", 3: "accepted", 7: "discarded"} {
		body := body(func(w *writer) {
			w.uuid(id)
			w.varint(status)
		})
		if read := playReaderNames["minecraft:resource_pack"]; read != nil {
			read(ts.Server, p, newReader(body))
		} else {
			t.Fatal("no resource pack reader")
		}
		ts.RunPosted()
		if len(m.got) != 1 || m.got[0] != "Ann "+id.String()+" "+want {
			t.Fatalf("status %d: %v", status, m.got)
		}
		m.got = m.got[:0]
	}
	// an unknown status is ignored
	body := body(func(w *writer) {
		w.uuid(id)
		w.varint(99)
	})
	playReaderNames["minecraft:resource_pack"](ts.Server, p, newReader(body))
	ts.RunPosted()
	if len(m.got) != 0 {
		t.Fatalf("unknown status: %v", m.got)
	}
	// the reader is registered for the packet name of every version
	for _, v := range versions {
		if _, ok := v.playReaders()[v.playServerID("minecraft:resource_pack")]; !ok {
			t.Errorf("%s has no resource pack reader", v.name)
		}
	}
}

func TestListName(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 1})
	a := addPlayer(s, "Ann")
	b := addPlayer(s, "Bob")
	take(t, a.conn)
	take(t, b.conn)

	a.SetListName(Text("Ann ★").Color("gold"))
	for _, p := range []*Player{a, b} {
		fs := take(t, p.conn)
		if len(fs) != 1 || fs[0].id != p.ver.playID("minecraft:player_info_update") {
			t.Fatalf("%s list name: %x", p.Name(), ids(fs))
		}
		r := newReader(fs[0].body)
		if actions := r.u8(); actions != infoUpdateDisplayName {
			t.Fatalf("%s list name actions %#x", p.Name(), actions)
		}
		if n, u := r.varint(), r.uuid(); n != 1 || u != a.uuid {
			t.Fatalf("%s list name entry", p.Name())
		}
		if !r.bool() || !bytes.Equal(r.rest(), Text("Ann ★").Color("gold").nbt()) {
			t.Fatalf("%s list name component", p.Name())
		}
	}

	// a player who joins later learns the name with the player list
	c := addPlayer(s, "Cid")
	var found bool
	for _, f := range take(t, c.conn) {
		if f.id != c.ver.playID("minecraft:player_info_update") {
			continue
		}
		r := newReader(f.body)
		actions := r.u8()
		if actions&infoUpdateDisplayName == 0 {
			continue
		}
		for range int(r.varint()) {
			u := r.uuid()
			r.str()
			r.varint() // properties
			r.varint() // game mode
			r.bool()   // listed
			r.varint() // latency
			present := r.bool()
			if u != a.uuid {
				continue
			}
			found = present && bytes.HasPrefix(r.b[r.off:], Text("Ann ★").Color("gold").nbt())
			break
		}
	}
	if !found {
		t.Fatal("a late join did not get the display name")
	}

	// an empty component puts the player's own name back
	take(t, a.conn)
	take(t, b.conn)
	a.SetListName(nil)
	if a.ListName() != nil {
		t.Fatal("list name not cleared")
	}
	r := newReader(take(t, b.conn)[0].body)
	r.u8()
	r.varint()
	r.uuid()
	if r.bool() {
		t.Fatal("cleared list name still has a component")
	}
}

func TestSignPackets(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 1})
	p := addPlayer(s, "Ann")
	take(t, p.conn)
	w := s.world
	sign := MustBlock("oak_sign")
	w.SetBlock(1, 70, 2, sign)
	take(t, p.conn)
	w.SetSign(1, 70, 2, Sign{
		Front: [4]Component{Text("Welcome"), Text("to the"), Text("server"), nil},
		Back:  [4]Component{Text("back"), nil, nil, nil},
		Color: "blue", Glowing: true, Waxed: true,
	})
	r := takeOne(t, p, "minecraft:block_entity_data")
	if r.i64() != decodePositionInt(1, 70, 2) {
		t.Fatal("sign position")
	}
	if typ := r.varint(); typ != defaultVersion.id("block_entity_type", "sign") {
		t.Fatalf("sign type %d", typ)
	}
	if !bytes.Equal(r.rest(), signNBT(w.SignAt(1, 70, 2))) {
		t.Fatal("sign nbt")
	}
	nbt := string(signNBT(w.SignAt(1, 70, 2)))
	for _, want := range []string{"front_text", "back_text", "is_waxed", "Welcome", "back", "blue", "has_glowing_text"} {
		if !strings.Contains(nbt, want) {
			t.Errorf("sign nbt is missing %q", want)
		}
	}
	// 26.x reads each line as an NBT text component; a JSON string shows up as raw text.
	if strings.Contains(nbt, `{"text"`) {
		t.Error("sign lines are JSON strings, not NBT components")
	}
	if !bytes.Contains([]byte(nbt), []byte{tagList, 0, 8, 'm', 'e', 's', 's', 'a', 'g', 'e', 's', tagCompound}) {
		t.Error("sign messages are not a list of compounds")
	}

	// the chunk carries the sign's block entity
	body := chunkPacketBody(t, w.chunkPacket(0, 0, defaultVersion))
	entries := chunkBlockEntities(t, body, defaultVersion)
	if len(entries) != 1 || entries[0].x != 1 || entries[0].y != 70 || entries[0].z != 2 {
		t.Fatalf("chunk block entities: %+v", entries)
	}
	if entries[0].typ != defaultVersion.id("block_entity_type", "sign") || !bytes.Equal(entries[0].data, signNBT(w.SignAt(1, 70, 2))) {
		t.Fatal("chunk sign data")
	}
	// a chunk without signs pays for one length check
	_, _, empty := parseChunkPacket(t, w.chunkPacket(4, 4, defaultVersion))
	if len(empty) != sectionCount {
		t.Fatal("empty chunk")
	}

	// replacing the block removes the text and rebuilds the chunk
	w.SetBlock(1, 70, 2, MustBlock("stone"))
	if w.SignAt(1, 70, 2) != nil {
		t.Fatal("sign text stayed after the block changed")
	}
	body = chunkPacketBody(t, w.chunkPacket(0, 0, defaultVersion))
	if got := chunkBlockEntities(t, body, defaultVersion); len(got) != 0 {
		t.Fatalf("chunk still has a block entity: %+v", got)
	}
}

func decodePositionInt(x, y, z int) int64 {
	v := uint64(uint32(x))&0x3ffffff<<38 | uint64(uint32(z))&0x3ffffff<<12 | uint64(uint32(y))&0xfff
	return int64(v)
}

// chunkPacketBody returns the body of a chunk packet without its id.
func chunkPacketBody(t *testing.T, pkt []byte) []byte {
	t.Helper()
	fs := splitFrames(t, pkt)
	if len(fs) != 1 {
		t.Fatalf("not one chunk packet: %x", ids(fs))
	}
	return fs[0].body
}

type parsedBlockEntity struct {
	x, y, z int
	typ     int32
	data    []byte
}

// chunkBlockEntities reads the block entities at the end of a chunk packet.
func chunkBlockEntities(t *testing.T, body []byte, v *version) []parsedBlockEntity {
	t.Helper()
	r := newReader(body)
	r.i32()
	r.i32()
	r.varint() // heightmaps
	n := int(r.varint())
	r.off += n
	count := int(r.varint())
	var out []parsedBlockEntity
	for range count {
		xz := r.u8()
		y := r.i16()
		typ := r.varint()
		// the NBT compound ends with TAG_End; find it by reading the tags
		start := r.off
		skipNBT(t, r)
		out = append(out, parsedBlockEntity{
			x: int(xz>>4) & 15, y: int(y), z: int(xz & 15),
			typ: typ, data: body[start:r.off],
		})
	}
	readLight(t, r, v)
	expectEnd(t, r, "chunk")
	return out
}

// skipNBT walks one network NBT compound: only the types the server writes (byte, int, string,
// list, compound) are handled.
func skipNBT(t *testing.T, r *reader) {
	t.Helper()
	if r.u8() != tagCompound {
		t.Fatalf("not a compound at %d", r.off)
	}
	skipCompoundBody(t, r)
}

func skipCompoundBody(t *testing.T, r *reader) {
	t.Helper()
	for {
		tag := r.u8()
		if tag == tagEnd {
			return
		}
		n := int(r.u16())
		r.off += n // name
		switch tag {
		case tagByte:
			r.u8()
		case tagInt:
			r.i32()
		case tagDouble:
			r.i64()
		case tagString:
			r.off += int(r.u16())
		case tagList:
			kind := r.u8()
			n := int(r.i32())
			if kind == tagString {
				for range n {
					r.off += int(r.u16())
				}
			} else {
				for range n {
					skipPayload(t, r, kind)
				}
			}
		case tagCompound:
			skipCompoundBody(t, r)
		default:
			t.Fatalf("unexpected nbt tag %d", tag)
		}
		if r.err != nil {
			t.Fatalf("nbt: %v", r.err)
		}
	}
}

func skipPayload(t *testing.T, r *reader, tag byte) {
	t.Helper()
	switch tag {
	case tagByte:
		r.u8()
	case tagInt:
		r.i32()
	case tagString:
		r.off += int(r.u16())
	case tagCompound:
		skipCompoundBody(t, r)
	case tagList:
		kind := r.u8()
		n := int(r.i32())
		for range n {
			skipPayload(t, r, kind)
		}
	default:
		t.Fatalf("unexpected nbt payload tag %d", tag)
	}
}

// TestTeamMemberMoves keeps track of the team each member is in on the client: a member put in
// another team leaves the first, and is removed only from the team it is in.
func TestTeamMemberMoves(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	team := p.ver.playID("minecraft:set_player_team")
	p.SetTeam(Team{Name: "red", Members: []string{"Ann", "Bob"}})
	p.SetTeam(Team{Name: "blue", Members: []string{"Ann"}})
	take(t, p.conn)
	if got := p.teams["red"].Members; len(got) != 1 || got[0] != "Bob" {
		t.Fatalf("red members %v", got)
	}
	if p.teamOf["Ann"] != "blue" || p.teamOf["Bob"] != "red" {
		t.Fatalf("team of members %v", p.teamOf)
	}
	// Ann left red on the client already: dropping her from red sends nothing
	p.SetTeam(Team{Name: "red", Members: []string{"Bob"}})
	if fs := take(t, p.conn); len(fs) != 0 {
		t.Fatalf("red without Ann: %x", ids(fs))
	}
	p.SetTeam(Team{Name: "blue"})
	fs := take(t, p.conn)
	if len(fs) != 1 || fs[0].id != team {
		t.Fatalf("blue without Ann: %x", ids(fs))
	}
	r := newReader(fs[0].body)
	if name, action, n, m := r.str(), r.u8(), r.varint(), r.str(); name != "blue" || action != 4 || n != 1 || m != "Ann" {
		t.Fatalf("leave %q %d %d %q", name, action, n, m)
	}
	if _, ok := p.teamOf["Ann"]; ok {
		t.Fatal("Ann still has a team")
	}
	p.RemoveTeam("red")
	p.ClearTeams()
	if len(p.teamOf) != 0 || len(p.teams) != 0 {
		t.Fatalf("teams left %v %v", p.teams, p.teamOf)
	}
}

// TestBelowNameUpdates creates the objective once, sends a score of 0, and resets the score of
// a player who left.
func TestBelowNameUpdates(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	p.SetBelowName(Text("hp"))
	take(t, p.conn)
	p.SetBelowName(Text("health"))
	fs := take(t, p.conn)
	if len(fs) != 2 {
		t.Fatalf("below name retitle: %x", ids(fs))
	}
	r := newReader(fs[0].body)
	if r.str(); r.u8() != 2 {
		t.Fatal("a second title created the objective again")
	}
	p.SetBelowNameScore("Ann", 0)
	r = takeOne(t, p, "minecraft:set_score")
	if holder, _, score := r.str(), r.str(), r.varint(); holder != "Ann" || score != 0 {
		t.Fatalf("score %q %d", holder, score)
	}
	p.SetBelowNameScore("Ann", 0)
	if fs := take(t, p.conn); len(fs) != 0 {
		t.Fatalf("same score sent again: %x", ids(fs))
	}

	o := addPlayer(s, "Watcher")
	gone := addPlayer(s, "Leaver")
	o.SetBelowName(Text("hp"))
	o.SetBelowNameScore("Leaver", 5)
	take(t, o.conn)
	s.forgetPlayer(gone)
	r = takeOne(t, o, "minecraft:reset_score")
	if holder, has, obj := r.str(), r.bool(), r.str(); holder != "Leaver" || !has || obj != belowNameObjective {
		t.Fatalf("reset %q %q", holder, obj)
	}
	if _, ok := o.belowName.scores["Leaver"]; ok {
		t.Fatal("the score was kept")
	}
}

// TestBossBarOffline shows no bar to a player who has left.
func TestBossBarOffline(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	p.online = false
	b := NewBossBar(Text("x"), 1, "red", "progress")
	b.AddPlayer(p)
	if len(b.players) != 0 || len(p.bossBars) != 0 || len(take(t, p.conn)) != 0 {
		t.Fatal("the bar was shown to a player who left")
	}
}

// TestPlayerStateNotNumbers keeps NaN and infinities out of health, food and experience.
func TestPlayerStateNotNumbers(t *testing.T) {
	s := newTestServer(t, Config{})
	p := uiTestPlayer(s, defaultVersion)
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	p.SetHealth(nan)
	p.Damage(nan, nil)
	p.SetMaxHealth(nan)
	p.SetMaxHealth(inf)
	p.SetFood(10, nan)
	p.SetFood(10, -inf)
	p.SetExperience(3, nan)
	if p.health != 20 || p.maxHealth != 20 || p.food != 10 || p.saturation != 5 || p.xpLevel != 3 || p.xpBar != 0 {
		t.Fatalf("health %v/%v food %d/%v xp %d/%v", p.health, p.maxHealth, p.food, p.saturation, p.xpLevel, p.xpBar)
	}
	if p.Damage(inf, nil) != 0 {
		t.Fatal("infinite damage left health")
	}
}

// TestNegativeBlockPositions rounds positions down, not toward zero.
func TestNegativeBlockPositions(t *testing.T) {
	want := make([]byte, 8)
	binary.BigEndian.PutUint64(want, uint64(decodePositionInt(-1, 64, -2)))
	for _, v := range versions {
		r := onePacket(t, v, "minecraft:set_default_spawn_position", v.spawnPositionPacket(Location{X: -0.5, Y: 64.2, Z: -1.5}))
		if !bytes.Contains(r.rest(), want) {
			t.Errorf("%s spawn position", v.name)
		}
		r = onePacket(t, v, "minecraft:level_particles", v.particlePacket(Particle{Name: "vibration", X: -0.5, Y: 64.2, Z: -1.5}))
		if !bytes.Contains(r.rest(), want) {
			t.Errorf("%s vibration position", v.name)
		}
	}
}
