package server

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"slices"
	"testing"
	"time"
)

// TestConnWrites writes queued packets in order, plain and encrypted, and sends a batch as
// one run of packets.
func TestConnWrites(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		a, b := net.Pipe()
		c := newConn(a)
		var dec *cfb8
		if encrypted {
			key := bytes.Repeat([]byte{7}, 16)
			enc, _ := newCFB8(key, key, false)
			dec, _ = newCFB8(key, key, true)
			c.enc.Store(enc)
		}
		var want []byte
		for i := range 300 {
			pkt := bytes.Repeat([]byte{byte(i)}, 1+i*37%5000)
			want = append(want, pkt...)
			if i%3 == 0 {
				c.sendBatch([][]byte{pkt[:1], pkt[1:]})
			} else {
				c.send(pkt)
			}
		}
		got := make([]byte, len(want))
		if _, err := io.ReadFull(b, got); err != nil {
			t.Fatal(err)
		}
		if dec != nil {
			dec.XORKeyStream(got, got)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("encrypted %v: bytes written differ", encrypted)
		}
		c.close()
		b.Close()
	}
}

// TestConnQueueLimit lets one batch in however large, and closes a connection that still has
// more than maxQueued bytes waiting.
func TestConnQueueLimit(t *testing.T) {
	c := newQueue(discardNet{})
	full := 0
	c.onFull = func() { full++ }
	big := make([]byte, maxQueued+1)
	if !c.sendBatch([][]byte{big, {1}}) {
		t.Fatal("a large batch to an empty queue was refused")
	}
	if c.send([]byte{2}) || full != 1 {
		t.Fatalf("send to an overflowing queue: full %d", full)
	}
	waitClosed(t, c, "the connection was not closed")
	if c.send([]byte{3}) || full != 1 || c.queue != nil {
		t.Fatal("a closed connection took a packet or kept its queue")
	}
}

// TestQuitClosesConn closes the connection of a test player who quits.
func TestQuitClosesConn(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("A")
	ts.Quit(p)
	waitClosed(t, p.conn, "the connection of a player who quit is open")
}

// TestFillSendsSections sends Fill as one packet per section to the players who have it, and
// nothing to the others.
func TestFillSendsSections(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 2})
	near := addPlayer(s, "Near")
	far := addPlayer(s, "Far")
	far.Teleport(Location{X: 1000, Y: 65, Z: 1000})
	take(t, near.conn)
	take(t, far.conn)
	stone := MustBlock("stone")
	s.world.Fill(0, 64, 0, 16, 64, 1, stone) // two sections
	fs := take(t, near.conn)
	sec := defaultVersion.playID("minecraft:section_blocks_update")
	if len(fs) != 2 || fs[0].id != sec || fs[1].id != sec {
		t.Fatalf("Fill sent %x", ids(fs))
	}
	s.world.SetBlock(5, 70, 5, stone)
	if got := ids(take(t, near.conn)); len(got) != 1 {
		t.Fatalf("SetBlock sent %x", got)
	}
	if got := take(t, far.conn); len(got) != 0 {
		t.Fatalf("a player without the chunk got %x", ids(got))
	}
}

// TestSetBlocksBitmap sends the blocks of a section once each, in index order.
func TestSetBlocksBitmap(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	take(t, p.conn)
	stone, glass := MustBlock("stone"), MustBlock("glass")
	s.world.SetBlocks([]BlockChange{{3, 64, 0, stone}, {1, 64, 0, stone}, {3, 64, 0, glass}, {1, 65, 0, stone}})
	fs := take(t, p.conn)
	if len(fs) != 1 {
		t.Fatalf("sent %x", ids(fs))
	}
	r := newReader(fs[0].body)
	r.i64()
	if n := r.varint(); n != 3 {
		t.Fatalf("%d blocks, want 3", n)
	}
	var got []string
	for range 3 {
		e := r.varlong()
		got = append(got, fmt.Sprintf("%d,%d,%d=%d", e>>8&15, e&15, e>>4&15, e>>12))
	}
	want := []string{
		fmt.Sprintf("1,0,0=%d", defaultVersion.block(stone)),
		fmt.Sprintf("3,0,0=%d", defaultVersion.block(glass)),
		fmt.Sprintf("1,1,0=%d", defaultVersion.block(stone)),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("blocks %v, want %v", got, want)
	}
}

// clearWorld builds a world with blocks in whole and partial sections, a sign, a block
// entity and a fence that joins the stone.
func clearWorld(t *testing.T) (*TestServer, *tickTestModule) {
	m := &tickTestModule{}
	ts, err := NewTestServer(Config{ViewDistance: 2}, m)
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	w.Fill(0, 48, 0, 47, 81, 31, MustBlock("stone"))
	w.SetBlock(5, 50, 5, MustBlock("oak_sign"))
	w.SetSign(5, 50, 5, Sign{Front: [4]Component{Text("x")}})
	w.SetBlock(48, 60, 5, MustBlock("oak_fence"))
	w.SetBlock(-1, 70, 3, MustBlock("glass_pane"))
	m.changes = nil
	return ts, m
}

// TestClearBox leaves the world as Fill with air does and tells the modules the same, sending
// the chunks of whole sections again.
func TestClearBox(t *testing.T) {
	t.Parallel()
	box := [6]int{0, 48, 0, 47, 80, 31} // whole sections, then y 80 of section 9
	ref, refMod := clearWorld(t)
	ref.World().Fill(box[0], box[1], box[2], box[3], box[4], box[5], Air)

	ts, m := clearWorld(t)
	w := ts.World()
	p := addPlayer(ts.Server, "A")
	take(t, p.conn)
	w.ClearBox(box[3], box[4], box[5], box[0], box[1], box[2])

	if a, b := fmt.Sprint(w.Snapshot()), fmt.Sprint(ref.World().Snapshot()); a != b {
		t.Fatalf("ClearBox left\n%s\nFill left\n%s", a, b)
	}
	slices.Sort(m.changes)
	slices.Sort(refMod.changes)
	if !slices.Equal(m.changes, refMod.changes) {
		t.Fatalf("%d change events, Fill gave %d", len(m.changes), len(refMod.changes))
	}
	if east, _ := w.Block(48, 60, 5).Property("west"); east != "false" {
		t.Fatal("the fence next to the box still joins it")
	}
	if w.SignAt(5, 50, 5) != nil || w.derivedBlocks != ref.World().derivedBlocks {
		t.Fatal("the sign or the derived count was kept")
	}
	for pos := range w.chunks {
		if w.chunks[pos].empty() {
			t.Fatalf("empty chunk %v kept", pos)
		}
	}
	chunk := defaultVersion.playID("minecraft:level_chunk_with_light")
	n := 0
	for _, f := range take(t, p.conn) {
		if f.id == chunk {
			n++
		}
	}
	if n != 16 { // chunks -1..3 x -1..2 around the sections, of which -1..2 x -1..2 in view
		t.Fatalf("%d chunks sent again, want 16", n)
	}
	// light of the chunks sent again is the light of the cleared world
	for _, v := range versions {
		if got, want := w.chunkPacket(1, 1, v), ref.World().chunkPacket(1, 1, v); !bytes.Equal(got, want) {
			t.Fatalf("%s: chunk packet after ClearBox differs from one after Fill", v.name)
		}
	}
}

// TestClearBoxPartial clears inside sections only, block by block.
func TestClearBoxPartial(t *testing.T) {
	t.Parallel()
	ref, _ := clearWorld(t)
	ref.World().Fill(-1, 49, 1, 48, 60, 30, Air)
	ts, _ := clearWorld(t)
	ts.World().ClearBox(-1, 49, 1, 48, 60, 30)
	if a, b := fmt.Sprint(ts.World().Snapshot()), fmt.Sprint(ref.World().Snapshot()); a != b {
		t.Fatal("ClearBox differs from Fill with air")
	}
	ts.World().ClearBox(0, 400, 0, 10, 500, 10) // above the world
}

// TestPlaceUnseenBuildsNothing builds no packet for a block nobody has in view.
func TestPlaceUnseenBuildsNothing(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 2})
	far := addPlayer(s, "Far")
	far.Teleport(Location{X: 1000, Y: 65, Z: 1000})
	take(t, far.conn)
	stone := MustBlock("stone")
	s.world.SetBlock(1, 64, 1, stone) // keeps the section
	if n := testing.AllocsPerRun(100, func() {
		s.world.SetBlock(0, 64, 0, stone)
		s.world.SetBlock(0, 64, 0, Air)
	}); n > 0 {
		t.Fatalf("%v allocations for blocks nobody sees", n)
	}
}

// TestPlayerByUUID finds online players by UUID only.
func TestPlayerByUUID(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	a := ts.Join("A")
	if ts.PlayerByUUID(a.UUID()) != a || ts.PlayerByUUID(OfflineUUID("B")) != nil {
		t.Fatal("lookup")
	}
	again := ts.Join("A") // the first connection goes
	if ts.PlayerByUUID(a.UUID()) != again || a.Online() {
		t.Fatal("duplicate login")
	}
	ts.Quit(again)
	if ts.PlayerByUUID(a.UUID()) != nil {
		t.Fatal("a player who left is found")
	}
}

// TestEntityViewersFollowChunks shows and hides entities as players and entities change chunks.
func TestEntityViewersFollowChunks(t *testing.T) {
	ts, err := NewTestServer(Config{ViewDistance: 2})
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	p := ts.Join("A")
	e := w.SpawnEntity(KindArmorStand, Location{X: 100, Y: 65, Z: 0.5})
	if e.seen[p] {
		t.Fatal("an entity out of view was shown")
	}
	ts.Move(p, 80, 65, 0.5)
	ts.Tick(1)
	if !e.seen[p] {
		t.Fatal("the entity was not shown after the player came near")
	}
	ball := w.LaunchProjectile(KindSnowball, Location{X: 80, Y: 200, Z: 0.5}, 3, 0, 0, nil)
	ts.Tick(1)
	if !ball.seen[p] {
		t.Fatal("projectile not shown")
	}
	for range 20 {
		ts.Tick(1)
	}
	if ball.Removed() || ball.seen[p] {
		t.Fatalf("a projectile %v blocks away is still shown", ball.x-p.x)
	}
	ts.Quit(p)
	if len(e.seen) != 0 {
		t.Fatal("the entity keeps a player who left")
	}
}

// TestEntitySettersUnchanged sends no metadata for values set to what they are.
func TestEntitySettersUnchanged(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	e := s.world.SpawnEntity(KindTextDisplay, Location{X: 0.5, Y: 65, Z: 0.5})
	take(t, p.conn)
	name := Translate("a.b", Text("x")).Color("red")
	e.SetCustomName(name, true)
	e.SetText(Text("t"))
	e.SetScale(2)
	if n := len(take(t, p.conn)); n != 3 {
		t.Fatalf("%d packets for 3 changes", n)
	}
	e.SetCustomName(Translate("a.b", Text("x")).Color("red"), true)
	e.SetText(Text("t"))
	e.SetScale(2)
	e.SetFuse(e.fuse)
	if n := len(take(t, p.conn)); n != 0 {
		t.Fatalf("%d packets with nothing changed", n)
	}
	name["color"] = "blue" // changed in place: still a change
	e.SetCustomName(name, true)
	e.SetCustomName(name, false)
	if n := len(take(t, p.conn)); n != 2 {
		t.Fatalf("%d packets for 2 changes", n)
	}
}

func TestSameComponent(t *testing.T) {
	a := Translate("chat", Text("A").Color("red"), 5).With("bold", true).With("n", 1)
	for _, c := range []struct {
		b    Component
		want bool
	}{
		{Translate("chat", Text("A").Color("red"), 5).With("bold", true).With("n", 1), true},
		{Translate("chat", Text("A").Color("red"), 5).With("bold", true).With("n", 1.0), true},
		{Translate("chat", Text("A").Color("red"), 5).With("bold", true).With("n", int32(1)), true},
		{Translate("chat", Text("A").Color("blue"), 5).With("bold", true).With("n", 1), false},
		{Translate("chat", Text("A").Color("red"), 6).With("bold", true).With("n", 1), false},
		{Translate("chat", Text("A").Color("red"), 5).With("bold", false).With("n", 1), false},
		{Translate("chat", Text("A").Color("red"), 5).With("bold", true), false},
		{nil, false},
	} {
		if got := sameComponent(a, c.b); got != c.want {
			t.Errorf("sameComponent(%v, %v) = %v", a, c.b, got)
		}
	}
	if !sameComponent(nil, Component{}) || !sameComponent(Text("x").With("extra", []Component{Text("y")}), Text("x").With("extra", []Component{Text("y")})) {
		t.Fatal("equal components differ")
	}
	b := cloneComponent(a)
	if !sameComponent(a, b) {
		t.Fatal("a copy differs")
	}
	a["with"].([]any)[0].(Component)["color"] = "blue"
	if sameComponent(a, b) {
		t.Fatal("the copy changed with the original")
	}
	if n := testing.AllocsPerRun(100, func() { sameComponent(a, a) }); n != 0 {
		t.Fatalf("%v allocations", n)
	}
}

// restoreOnChange restores or clears the world while it is told about the first change.
type restoreOnChange struct {
	w       *World
	restore bool
	done    bool
}

func (*restoreOnChange) Name() string { return "restore-on-change" }

func (m *restoreOnChange) OnBlockChange(x, y, z int, old, new BlockState) {
	if m.done {
		return
	}
	m.done = true
	if m.restore {
		m.w.Restore(WorldSnapshot{})
	} else {
		m.w.Fill(16, 64, 0, 40, 64, 40, Air) // lets the chunks the box goes on to go
	}
}

// TestClearBoxChangedByHandler stops at a restore and skips chunks gone while a module was
// told about a change.
func TestClearBoxChangedByHandler(t *testing.T) {
	for _, restore := range []bool{true, false} {
		m := &restoreOnChange{restore: restore}
		ts, err := NewTestServer(Config{ViewDistance: 2}, m)
		if err != nil {
			t.Fatal(err)
		}
		w := ts.World()
		m.w = w
		w.Fill(0, 64, 0, 40, 64, 40, MustBlock("stone"))
		m.done = false
		w.ClearBox(0, 64, 0, 40, 64, 40)
		if !restore && w.Block(3, 64, 3) != Air {
			t.Fatal("the box was not cleared")
		}
		if restore && len(w.chunks) != 0 {
			t.Fatalf("%d chunks after the restore", len(w.chunks))
		}
	}
}

// TestClearBoxHuge clears a box far bigger than the world in reasonable time, deriving the
// shapes next to it as a small box does.
func TestClearBoxHuge(t *testing.T) {
	t.Parallel()
	ref, _ := clearWorld(t)
	ref.World().ClearBox(-1, 0, -1, 47, 100, 40)
	ts, _ := clearWorld(t)
	start := time.Now()
	ts.World().ClearBox(-50000, 0, -50000, 47, 100, 50000)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("ClearBox took %v", d)
	}
	if a, b := fmt.Sprint(ts.World().Snapshot()), fmt.Sprint(ref.World().Snapshot()); a != b {
		t.Fatalf("huge ClearBox left\n%s\nsmall one left\n%s", a, b)
	}
	if west, _ := ts.World().Block(48, 60, 5).Property("west"); west != "false" {
		t.Fatal("the fence next to the box still joins it")
	}
}
