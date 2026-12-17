package server

import (
	"fmt"
	"testing"
)

// Benchmarks of the paths that grow with the world, the players and the entities.

// benchServer returns a server whose players' packets are thrown away by a real writeLoop.
func benchServer(b *testing.B, players int, far bool) *Server {
	b.Helper()
	s, err := NewTestServer(Config{ViewDistance: 8})
	if err != nil {
		b.Fatal(err)
	}
	for i := range players {
		p := &Player{s: s.Server, eid: s.eid.Add(1), uuid: OfflineUUID(fmt.Sprint("P", i)), name: fmt.Sprint("P", i), conn: newConn(discardNet{}), ver: defaultVersion}
		s.handle(event{kind: evJoin, p: p})
		s.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
		if far {
			p.Teleport(Location{X: 1e5, Y: 65, Z: 1e5})
			s.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
		}
	}
	b.Cleanup(func() {
		for _, p := range s.players {
			p.conn.close()
		}
	})
	return s.Server
}

func benchTerrain(w *World) {
	w.Fill(0, 60, 0, 47, 64, 47, MustBlock("stone"))
	w.SetBlock(20, 65, 20, MustBlock("glowstone"))
}

// BenchmarkJoinChunks sends the chunks around a joining player (view distance 8).
func BenchmarkJoinChunks(b *testing.B) {
	s := benchServer(b, 0, false)
	benchTerrain(s.world)
	p := &Player{s: s, eid: 1, conn: newConn(discardNet{}), ver: defaultVersion, x: 0.5, y: 65, z: 0.5}
	defer p.conn.close()
	s.world.sendInitialChunks(p) // build the caches
	b.ReportAllocs()
	for b.Loop() {
		s.world.sendInitialChunks(p)
	}
}

// BenchmarkSetBlocks changes 32x16x32 blocks in one batch next to a player.
func BenchmarkSetBlocks(b *testing.B) {
	s := benchServer(b, 1, false)
	stone := MustBlock("stone")
	changes := make([]BlockChange, 0, 32*16*32)
	for x := range 32 {
		for y := range 16 {
			for z := range 32 {
				changes = append(changes, BlockChange{x, 64 + y, z, stone})
			}
		}
	}
	clear := make([]BlockChange, len(changes))
	for i, c := range changes {
		c.Block = Air
		clear[i] = c
	}
	b.ReportAllocs()
	for b.Loop() {
		s.world.SetBlocks(changes)
		s.world.SetBlocks(clear)
	}
}

// BenchmarkFill fills 32x16x32 blocks and clears them with Fill next to a player.
func BenchmarkFill(b *testing.B) {
	s := benchServer(b, 1, false)
	stone := MustBlock("stone")
	b.ReportAllocs()
	for b.Loop() {
		s.world.Fill(0, 64, 0, 31, 79, 31, stone)
		s.world.Fill(0, 64, 0, 31, 79, 31, Air)
	}
}

// BenchmarkFillUnseen is BenchmarkFill with 20 players far away.
func BenchmarkFillUnseen(b *testing.B) {
	s := benchServer(b, 20, true)
	stone := MustBlock("stone")
	b.ReportAllocs()
	for b.Loop() {
		s.world.Fill(0, 64, 0, 31, 79, 31, stone)
		s.world.Fill(0, 64, 0, 31, 79, 31, Air)
	}
}

// BenchmarkClearArena fills an arena and clears it (with ClearBox).
func BenchmarkClearArena(b *testing.B) {
	s := benchServer(b, 1, false)
	snap := func() WorldSnapshot {
		benchTerrain(s.world)
		return s.world.Snapshot()
	}()
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		s.world.Restore(snap)
		b.StartTimer()
		s.world.ClearBox(-8, 40, -8, 63, 90, 63)
	}
}

// BenchmarkRestore restores a world of 48x5x48 blocks with nobody online.
func BenchmarkRestore(b *testing.B) {
	s := benchServer(b, 0, false)
	benchTerrain(s.world)
	snap := s.world.Snapshot()
	b.ReportAllocs()
	for b.Loop() {
		s.world.Restore(snap)
	}
}

// BenchmarkEmptyChunkPacket builds the packet of a chunk with nothing in or around it.
func BenchmarkEmptyChunkPacket(b *testing.B) {
	s := benchServer(b, 0, false)
	b.ReportAllocs()
	for b.Loop() {
		s.world.chunkPacket(100, 100, defaultVersion)
	}
}

// BenchmarkEntityTick ticks 200 still entities seen by 20 players.
func BenchmarkEntityTick(b *testing.B) {
	s := benchServer(b, 20, false)
	for i := range 200 {
		s.world.SpawnEntity(KindArmorStand, Location{X: float64(i % 40), Y: 65, Z: float64(i / 40)})
	}
	b.ReportAllocs()
	for b.Loop() {
		s.world.tickEntities()
	}
}

// BenchmarkEntityTeleport moves an entity a little, seen by 20 players.
func BenchmarkEntityTeleport(b *testing.B) {
	s := benchServer(b, 20, false)
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 0.5, Y: 65, Z: 0.5})
	i := 0
	b.ReportAllocs()
	for b.Loop() {
		i++
		e.Teleport(Location{X: 0.5 + float64(i%8)*0.1, Y: 65, Z: 0.5})
	}
}

// BenchmarkSetCustomNameSame sets an entity's name to the one it has, seen by 20 players.
func BenchmarkSetCustomNameSame(b *testing.B) {
	s := benchServer(b, 20, false)
	e := s.world.SpawnEntity(KindArmorStand, Location{X: 0.5, Y: 65, Z: 0.5})
	b.ReportAllocs()
	for b.Loop() {
		e.SetCustomName(Text("name").Color("red"), true)
	}
}

// BenchmarkSameComponent compares two equal translated components.
func BenchmarkSameComponent(b *testing.B) {
	a := Translate("chat.type.text", Text("A").Color("red"), Text("hello")).With("bold", true)
	c := Translate("chat.type.text", Text("A").Color("red"), Text("hello")).With("bold", true)
	b.ReportAllocs()
	for b.Loop() {
		if !sameComponent(a, c) {
			b.Fatal("not equal")
		}
	}
}

// BenchmarkBossBarSameTitle sets a boss bar title to an equal one.
func BenchmarkBossBarSameTitle(b *testing.B) {
	bar := NewBossBar(Translate("a.b", Text("x")).Color("red"), 1, "red", "progress")
	b.ReportAllocs()
	for b.Loop() {
		bar.SetTitle(Translate("a.b", Text("x")).Color("red"))
	}
}

// BenchmarkBroadcast sends a chat message to 20 players.
func BenchmarkBroadcast(b *testing.B) {
	s := benchServer(b, 20, false)
	msg := Text("hello")
	b.ReportAllocs()
	for b.Loop() {
		s.Broadcast(msg)
	}
}
