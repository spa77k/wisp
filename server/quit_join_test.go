package server

import "testing"

// TestJoinSendsSkinLayers checks both players learn each other's skin layers on join.
func TestJoinSendsSkinLayers(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			a := addPlayerVer(s, "A", v)
			take(t, a.conn)
			b := addPlayerVer(s, "B", v)
			for name, c := range map[string]*Conn{"A": a.conn, "B": b.conn} {
				found := false
				for _, f := range take(t, c) {
					if f.id == v.playID("minecraft:set_entity_data") && readMeta(t, f)[16] == metaByte {
						found = true
					}
				}
				if !found {
					t.Fatalf("%s did not get the other player's skin layers", name)
				}
			}
		})
	}
}

// TestQuitDropsCursorAndClosesMenu checks the item on the cursor stays in the world and the
// menu lets go of a player who disconnects.
func TestQuitDropsCursorAndClosesMenu(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	closed := false
	m := &Menu{Rows: 3, OnClose: func(*Player) { closed = true }}
	p.OpenMenu(m)
	p.inv.cursor = ItemStack{Type: MustItem("diamond"), Count: 5}
	s.handle(event{kind: evQuit, p: p})
	if !closed || len(m.Viewers()) != 0 {
		t.Fatal("the menu was not closed for the leaving player")
	}
	for _, e := range s.world.Entities() {
		if e.Kind() == KindItem && e.Item().Count == 5 {
			return
		}
	}
	t.Fatal("the item on the cursor was lost")
}

// TestEntityTeleportSyncsBase checks an entity teleport also moves the observer's base for
// the next relative movements (Teleport Entity alone leaves it at the old position): a short
// move of an entity at rest goes as one relative move, a long one as a position sync, and a
// moving entity gets Teleport Entity for its velocity before the sync.
func TestEntityTeleportSyncsBase(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			a := addPlayerVer(s, "A", v)
			e := s.world.SpawnEntity(KindArmorStand, Location{X: 1.5, Y: 65, Z: -2.25})
			take(t, a.conn)
			sync, tp, rel := v.playID("minecraft:entity_position_sync"), v.playID("minecraft:teleport_entity"), v.playID("minecraft:move_entity_pos_rot")
			e.Teleport(Location{X: 5, Y: 66, Z: 3, Yaw: 90})
			fs := take(t, a.conn)
			if len(fs) != 1 || fs[0].id != rel {
				t.Fatalf("short teleport sent %x", ids(fs))
			}
			r := newReader(fs[0].body)
			if r.varint() != e.eid || (v.protocol >= 777 && r.varint() != 0) || r.i16() != 3.5*4096 || r.i16() != 4096 || r.i16() != 5.25*4096 || r.i8() != angle8(90) {
				t.Fatal("relative move does not reach the new position")
			}
			e.Teleport(Location{X: 50, Y: 66, Z: 3})
			if got := ids(take(t, a.conn)); len(got) != 1 || got[0] != sync {
				t.Fatalf("long teleport sent %x", got)
			}
			e.SetVelocity(0, 1, 0)
			take(t, a.conn)
			e.Teleport(Location{X: 51, Y: 66, Z: 3})
			if got := ids(take(t, a.conn)); len(got) != 2 || got[0] != tp || got[1] != sync {
				t.Fatalf("teleport of a moving entity sent %x", got)
			}
		})
	}
}

// TestQuitWithMenuReopenedOnClose checks a menu that OnClose opens again on a leaving player
// does not keep the player as a viewer.
func TestQuitWithMenuReopenedOnClose(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	again := &Menu{Rows: 1}
	m := &Menu{Rows: 3, OnClose: func(p *Player) { p.OpenMenu(again) }}
	p.OpenMenu(m)
	s.handle(event{kind: evQuit, p: p})
	if p.menu != nil || len(again.viewers) != 0 || len(m.viewers) != 0 {
		t.Fatalf("the leaving player is still a viewer: menu %v, %d and %d viewers", p.menu, len(m.viewers), len(again.viewers))
	}
}

// TestOnlineFlagFollowsOnline checks the reader's copy of online follows the game loop's.
func TestOnlineFlagFollowsOnline(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	if !p.onlineFlag.Load() {
		t.Fatal("not online after joining")
	}
	s.handle(event{kind: evQuit, p: p})
	if p.onlineFlag.Load() {
		t.Fatal("still online after leaving")
	}
}
