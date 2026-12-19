package server

import (
	"bufio"
	"io"
	"net"
	"slices"
	"testing"
	"time"
)

func TestPacketTables(t *testing.T) {
	cases := []struct {
		version int
		name    string
		id      int32
	}{
		{0, "minecraft:login", 49},
		{1, "minecraft:login", 50},
		{2, "minecraft:login", 51},
		{0, "minecraft:level_chunk_with_light", 45},
		{1, "minecraft:level_chunk_with_light", 46},
		{2, "minecraft:level_chunk_with_light", 47},
		{0, "minecraft:keep_alive", 44},
		{1, "minecraft:keep_alive", 45},
		{2, "minecraft:keep_alive", 46},
	}
	for _, c := range cases {
		if got := versions[c.version].playID(c.name); got != c.id {
			t.Errorf("%s %s = %d, want %d", versions[c.version].name, c.name, got, c.id)
		}
	}
	for _, v := range versions {
		for _, m := range []map[string]int32{
			v.packet.PlayClientbound, v.packet.PlayServerbound,
			v.packet.ConfigurationClientbound, v.packet.ConfigurationServerbound,
			v.packet.LoginClientbound, v.packet.LoginServerbound,
		} {
			if len(m) == 0 {
				t.Fatalf("%s has an empty packet table", v.name)
			}
			for name, id := range m {
				if id < 0 || name == "" {
					t.Fatalf("%s has a bad packet %q = %d", v.name, name, id)
				}
			}
		}
		if v.playID("minecraft:keep_alive") == 0 {
			t.Fatalf("%s has no keep alive", v.name)
		}
	}
}

func TestBlockConversion(t *testing.T) {
	snow := MustBlock("snow_block")
	if snow == Air {
		t.Fatal("snow_block is air")
	}
	for _, v := range versions {
		if got := v.block(Air); got != Air {
			t.Errorf("%s: air became %d", v.name, got)
		}
		if got := v.block(MustBlock("stone")); got != MustBlock("stone") {
			t.Errorf("%s: stone became %d", v.name, got)
		}
	}
	if got := versions[0].block(snow); got != 6928 {
		t.Errorf("26.2 snow_block = %d, want 6928", got)
	}
	if got := versions[1].block(snow); got != snow {
		t.Errorf("26.3 snow_block = %d, want %d", got, snow)
	}
	// A block that only 26.4 has becomes stone in 26.2.
	slab := MustBlock("black_concrete_slab")
	if got := versions[0].block(slab); got != MustBlock("stone") {
		t.Errorf("26.2 black_concrete_slab = %d, want stone", got)
	}
	if got := versions[2].block(slab); got != slab {
		t.Errorf("26.4 black_concrete_slab = %d, want %d", got, slab)
	}
}

// writeClientPacket writes one uncompressed packet (our server never compresses).
func writeClientPacket(t *testing.T, c net.Conn, id int32, body []byte) {
	t.Helper()
	w := newWriter()
	w.varint(id)
	w.b = append(w.b, body...)
	if _, err := c.Write(framePacket(w.b)); err != nil {
		t.Fatalf("write 0x%02x: %v", id, err)
	}
}

func readClientPacket(t *testing.T, br *bufio.Reader) (int32, []byte) {
	t.Helper()
	n, err := readVarInt(br)
	if err != nil {
		t.Fatalf("read length: %v", err)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(br, buf); err != nil {
		t.Fatalf("read packet: %v", err)
	}
	r := newReader(buf)
	id := r.varint()
	if r.err != nil {
		t.Fatalf("read id: %v", r.err)
	}
	return id, buf[r.off:]
}

// TestLoginFlow drives the handshake, login and configuration of every version and checks the
// packet ids and the Join Game fields the client receives.
func TestLoginFlow(t *testing.T) {
	t.Parallel()
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s, err := New(Config{}, &Logger{out: io.Discard, now: time.Now})
			if err != nil {
				t.Fatal(err)
			}
			go s.loop()
			defer s.Stop()

			serverConn, clientConn := net.Pipe()
			defer clientConn.Close()
			go s.handleConn(serverConn)
			clientConn.SetDeadline(time.Now().Add(10 * time.Second))
			br := bufio.NewReader(clientConn)

			writeClientPacket(t, clientConn, 0x00, body(func(w *writer) { // handshake
				w.varint(v.protocol)
				w.str("localhost")
				w.u16(25565)
				w.varint(2)
			}))
			writeClientPacket(t, clientConn, v.loginServerID("minecraft:hello"), body(func(w *writer) {
				w.str("VersionTest")
				w.uuid(OfflineUUID("VersionTest"))
			}))

			id, data := readClientPacket(t, br)
			if id != v.loginID("minecraft:login_finished") {
				t.Fatalf("login success id %#x", id)
			}
			r := newReader(data)
			if got := r.uuid(); got != OfflineUUID("VersionTest") {
				t.Fatalf("uuid %s", got)
			}
			if name := r.str(); name != "VersionTest" {
				t.Fatalf("name %q", name)
			}
			r.varint() // properties
			r.raw(16)  // session id
			if v.protocol >= 778 {
				r.u8() // options
			}
			if r.err != nil || r.off != len(data) {
				t.Fatalf("login success: %v, %d of %d bytes", r.err, r.off, len(data))
			}
			writeClientPacket(t, clientConn, v.loginServerID("minecraft:login_acknowledged"), nil)

			id, data = readClientPacket(t, br)
			if id != v.configID("minecraft:select_known_packs") {
				t.Fatalf("known packs request id %#x", id)
			}
			r = newReader(data)
			if n := r.varint(); n != 1 {
				t.Fatalf("known packs count %d", n)
			}
			if ns, pack, ver := r.str(), r.str(), r.str(); ns != "minecraft" || pack != "core" || ver != v.name {
				t.Fatalf("known pack %s:%s/%s", ns, pack, ver)
			}
			writeClientPacket(t, clientConn, v.configServerID("minecraft:select_known_packs"), body(func(w *writer) {
				w.varint(1)
				w.str("minecraft")
				w.str("core")
				w.str(v.name)
			}))

			// feature flags, the registry data packets, the tags and finish configuration
			registries, tags := 0, 0
			for {
				id, _ = readClientPacket(t, br)
				if id == v.configID("minecraft:registry_data") {
					registries++
					continue
				}
				if id == v.configID("minecraft:update_tags") {
					tags++
					continue
				}
				if id == v.configID("minecraft:finish_configuration") {
					break
				}
				if id != v.configID("minecraft:update_enabled_features") {
					t.Fatalf("unexpected configuration packet %#x", id)
				}
			}
			if registries == 0 {
				t.Fatal("no registry data")
			}
			if tags != 1 {
				t.Fatalf("%d update tags packets, want 1", tags)
			}
			writeClientPacket(t, clientConn, v.configServerID("minecraft:finish_configuration"), nil)

			// the first play packets: Join Game, commands, spawn, position, chunks...
			got := map[string]bool{}
			var loginBody []byte
			for i := 0; i < 40; i++ {
				id, data = readClientPacket(t, br)
				if id == v.playID("minecraft:login") {
					loginBody = data
					got["login"] = true
				}
				if id == v.playID("minecraft:commands") {
					got["commands"] = true
				}
				if id == v.playID("minecraft:level_chunk_with_light") {
					got["chunk"] = true
					break
				}
			}
			for _, name := range []string{"login", "commands", "chunk"} {
				if !got[name] {
					t.Fatalf("no %s in the join packets", name)
				}
			}
			checkJoinGame(t, v, loginBody)
		})
	}
}

// checkJoinGame reads the Join Game body and checks that it is exactly as long as its fields.
func checkJoinGame(t *testing.T, v *version, data []byte) {
	t.Helper()
	r := newReader(data)
	if eid := r.i32(); eid == 0 {
		t.Fatal("entity id 0")
	}
	r.bool() // hardcore
	worlds := int(r.varint())
	for range worlds {
		r.str()
	}
	r.varint() // max players
	r.varint() // view distance
	r.varint() // simulation distance
	r.bool()   // reduced debug
	r.bool()   // respawn screen
	r.bool()   // limited crafting
	r.varint() // dimension type
	r.str()    // world name
	if v.protocol < 778 {
		r.i64() // hashed seed
	}
	r.i8() // game mode
	if v.protocol >= 777 {
		if prev := r.varint(); prev != 0 { // optional varint, 0 = none
			t.Fatalf("previous game mode %d", prev)
		}
	} else {
		if prev := r.u8(); prev != 0xff {
			t.Fatalf("previous game mode %#x", prev)
		}
	}
	if v.protocol < 778 {
		r.bool() // debug world
	}
	r.bool()   // flat world
	r.bool()   // death location
	r.varint() // portal cooldown
	r.varint() // sea level
	r.bool()   // online mode
	r.bool()   // enforces secure chat
	if r.err != nil || r.off != len(data) {
		t.Fatalf("join game: %v, %d of %d bytes", r.err, r.off, len(data))
	}
}

// TestVersionPacketShapes checks the packets that 26.3 and 26.4 changed.
func TestVersionPacketShapes(t *testing.T) {
	p := &Player{eid: 7, yaw: 90, pitch: 45}
	// move_entity_pos: 26.2 has the ground flag after the deltas, 26.3 moved it into a varint before them.
	old := splitFrames(t, versions[0].relMovePacket(p, 1, 2, 3))[0].body
	newer := splitFrames(t, versions[1].relMovePacket(p, 1, 2, 3))[0].body
	if old[0] != 7 || old[1] != 0 || old[2] != 1 || old[3] != 0 || old[4] != 2 || old[5] != 0 || old[6] != 3 || old[7] != 0 {
		t.Fatalf("26.2 move entity pos = % x", old)
	}
	if newer[0] != 7 || newer[1] != 0 || newer[2] != 0 || newer[3] != 1 || newer[4] != 0 || newer[5] != 2 || newer[6] != 0 || newer[7] != 3 {
		t.Fatalf("26.3 move entity pos = % x", newer)
	}
	// move_entity_rot: the ground flag moved to the front.
	old = splitFrames(t, versions[0].entityLookPacket(p))[0].body
	newer = splitFrames(t, versions[1].entityLookPacket(p))[0].body
	if old[1] != 64 || old[2] != 32 || old[3] != 0 {
		t.Fatalf("26.2 move entity rot = % x", old)
	}
	if newer[1] != 0 || newer[2] != 64 || newer[3] != 32 {
		t.Fatalf("26.3 move entity rot = % x", newer)
	}
	// player_action statuses moved by one in 26.3.
	if d, ok := digStatus(versions[0], 2); !ok || d != DigFinished {
		t.Fatalf("26.2 status 2 = %v, %v", d, ok)
	}
	for status, want := range map[int32]DigStatus{0: DigStarted, 2: DigCancelled, 3: DigFinished} {
		if d, ok := digStatus(versions[1], status); !ok || d != want {
			t.Fatalf("26.3 status %d = %v, %v", status, d, ok)
		}
	}
	if _, ok := digStatus(versions[1], 1); ok {
		t.Fatal("26.3 changed digging direction was taken as a dig")
	}
}

// Only entity_position_sync resets the observer's VecDeltaCodec base before the next move.
func TestObserverPositionAfterFall(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			p := addPlayer(s, "Falling")
			observer := addPlayerVer(s, "Observer", v)
			take(t, observer.conn)
			for _, y := range []float64{59, 54} {
				p.y = y
				s.broadcastMove(p, true, false)
			}
			take(t, observer.conn)
			p.Teleport(Location{X: 0.5, Y: 64, Z: -6.5, Yaw: 90, Pitch: 45})
			s.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
			s.move(p, event{hasPos: true, x: 0.5, y: 64, z: -6.25})
			fs := take(t, observer.conn)
			if v.protocol < 778 { // the head turns with its own packet
				if len(fs) != 3 || fs[1].id != v.playID("minecraft:rotate_head") {
					t.Fatalf("want the head turned after the sync, got %v", fs)
				}
				fs = slices.Delete(fs, 1, 2)
			}
			if len(fs) != 2 || fs[0].id != v.playID("minecraft:entity_position_sync") || fs[1].id != v.playID("minecraft:move_entity_pos") {
				t.Fatalf("want absolute position sync followed by relative move, got %v", fs)
			}
			r := newReader(fs[0].body)
			if r.varint() != p.eid {
				t.Fatal("wrong player")
			}
			if v.protocol >= 777 && r.varint() != 0 {
				t.Fatal("expected linear path")
			}
			if r.f64() != 0.5 || r.f64() != 64 || r.f64() != -6.5 {
				t.Fatal("wrong respawn position")
			}
			if v.protocol == 776 && (r.f64() != 0 || r.f64() != 0 || r.f64() != 0) {
				t.Fatal("nonzero velocity")
			}
			if r.f32() != 90 || r.f32() != 45 || (v.protocol >= 778 && r.f32() != 90) || r.bool() || r.err != nil || r.off != len(fs[0].body) {
				t.Fatal("invalid rotation or ground flag")
			}
			r = newReader(fs[1].body)
			if r.varint() != p.eid || (v.protocol >= 777 && r.varint() != 0) || r.i16() != 0 || r.i16() != 0 || r.i16() != 1024 || r.err != nil {
				t.Fatal("first move is not relative to respawn")
			}
		})
	}
}
