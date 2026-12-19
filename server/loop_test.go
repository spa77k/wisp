package server

import (
	"io"
	"slices"
	"sync"
	"testing"
	"time"
)

type frame struct {
	id   int32
	body []byte
}

func splitFrames(t *testing.T, b []byte) []frame {
	t.Helper()
	var out []frame
	r := newReader(b)
	for r.off < len(b) {
		n := r.varint()
		if r.err != nil || n < 0 || r.off+int(n) > len(b) {
			t.Fatalf("bad frame at %d", r.off)
		}
		body := b[r.off : r.off+int(n)]
		r.off += int(n)
		rr := newReader(body)
		out = append(out, frame{id: rr.varint(), body: body[rr.off:]})
	}
	return out
}

// newTestConn keeps what is sent so tests can look at it with take.
func newTestConn() *Conn {
	return newQueue(discardNet{})
}

// pop takes the first packet queued on a test connection (nil when none is).
func pop(c *Conn) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queue) == 0 {
		return nil
	}
	b := c.queue[0]
	c.queue = c.queue[1:]
	c.queued -= len(b)
	return b
}

func take(t *testing.T, c *Conn) []frame {
	t.Helper()
	var out []frame
	for _, b := range c.take(nil) {
		out = append(out, splitFrames(t, b)...)
	}
	return out
}

func ids(fs []frame) []int32 {
	out := make([]int32, len(fs))
	for i, f := range fs {
		out[i] = f.id
	}
	return out
}

func newTestServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	s, err := New(cfg, &Logger{out: io.Discard, now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func addPlayer(s *Server, name string) *Player {
	p := &Player{s: s, eid: s.eid.Add(1), uuid: OfflineUUID(name), name: name, conn: newTestConn(), ver: defaultVersion, messages: []Component{}}
	s.handle(event{kind: evJoin, p: p})
	s.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
	return p
}

func waitClosed(t *testing.T, c *Conn, msg string) {
	t.Helper()
	select {
	case <-c.closed:
	case <-time.After(time.Second):
		t.Fatal(msg)
	}
}

func plainMessages(p *Player) []string {
	out := make([]string, len(p.messages))
	for i, m := range p.messages {
		out[i] = m.PlainText()
	}
	p.messages = p.messages[:0]
	return out
}

func TestJoinAndLeave(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 2})
	a := addPlayer(s, "A")
	got := ids(take(t, a.conn))
	for _, id := range []int32{defaultVersion.playID("minecraft:login"), defaultVersion.playID("minecraft:commands"), defaultVersion.playID("minecraft:player_position"), defaultVersion.playID("minecraft:set_chunk_cache_center"), defaultVersion.playID("minecraft:chunk_batch_start"), defaultVersion.playID("minecraft:level_chunk_with_light"), defaultVersion.playID("minecraft:chunk_batch_finished"), defaultVersion.playID("minecraft:player_info_update")} {
		if !slices.Contains(got, id) {
			t.Fatalf("join is missing packet %#x: %x", id, got)
		}
	}
	if n := len(slices.DeleteFunc(slices.Clone(got), func(id int32) bool { return id != defaultVersion.playID("minecraft:level_chunk_with_light") })); n != 25 {
		t.Fatalf("sent %d chunks, want 25 for view distance 2", n)
	}
	b := addPlayer(s, "B")
	if got := ids(take(t, b.conn)); !slices.Contains(got, defaultVersion.playID("minecraft:player_info_update")) || !slices.Contains(got, defaultVersion.playID("minecraft:add_entity")) {
		t.Fatalf("the newcomer did not learn about A: %x", got)
	}
	if got := ids(take(t, a.conn)); !slices.Contains(got, defaultVersion.playID("minecraft:player_info_update")) || !slices.Contains(got, defaultVersion.playID("minecraft:add_entity")) {
		t.Fatalf("A did not learn about the newcomer: %x", got)
	}
	if msgs := plainMessages(a); !slices.Contains(msgs, "B joined the game") {
		t.Fatalf("no join message: %q", msgs)
	}
	s.handle(event{kind: evQuit, p: b})
	if b.Online() || len(s.players) != 1 {
		t.Fatal("B is still online")
	}
	if got := ids(take(t, a.conn)); !slices.Contains(got, defaultVersion.playID("minecraft:player_info_remove")) || !slices.Contains(got, defaultVersion.playID("minecraft:remove_entities")) {
		t.Fatalf("A was not told B left: %x", got)
	}
	if msgs := plainMessages(a); !slices.Contains(msgs, "B left the game") {
		t.Fatalf("no leave message: %q", msgs)
	}
}

func TestDuplicateLoginKicksOld(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{})
	old := addPlayer(s, "A")
	addPlayer(s, "B")
	newer := addPlayer(s, "A")
	if old.Online() || !newer.Online() || len(s.players) != 2 {
		t.Fatalf("expected the new A and B online, have %d players", len(s.players))
	}
	if !slices.Contains(ids(take(t, old.conn)), defaultVersion.playID("minecraft:disconnect")) {
		t.Fatal("the old connection was not told why")
	}
	waitClosed(t, old.conn, "the old connection was not closed")
	s.handle(event{kind: evQuit, p: old}) // the old connection's reader ending
	if !newer.Online() || len(s.players) != 2 {
		t.Fatal("cleaning up the old connection removed the new one")
	}
}

func TestServerFull(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{MaxPlayers: 2})
	addPlayer(s, "A")
	addPlayer(s, "B")
	c := addPlayer(s, "C")
	if c.Online() || len(s.players) != 2 {
		t.Fatalf("joined a full server: %d players", len(s.players))
	}
	waitClosed(t, c.conn, "a player over the limit was not disconnected")
}

func TestKeepAlive(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	take(t, p.conn)
	s.tick = 200
	s.tickPlayers()
	if p.kaAt == 0 || !slices.Contains(ids(take(t, p.conn)), defaultVersion.playID("minecraft:keep_alive")) {
		t.Fatal("no keep alive sent")
	}
	s.handle(event{kind: evKeepAlive, p: p, keepAlive: p.kaID})
	if p.kaAt != 0 {
		t.Fatal("the answer was not taken")
	}
	s.tick = 400
	s.tickPlayers()
	if p.kaAt != 400 {
		t.Fatal("the next keep alive was not sent")
	}
	s.tick = 701 // more than 15 seconds without an answer
	s.tickPlayers()
	if p.Online() {
		t.Fatal("still online without answering")
	}
	waitClosed(t, p.conn, "not disconnected after the timeout")
}

func TestMovesIgnoredUntilTeleportConfirmed(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	p.Teleport(Location{X: 100, Y: 70, Z: 100})
	s.handle(event{kind: evMove, p: p, x: 1, y: 65, z: 1, hasPos: true})
	if p.x != 100 {
		t.Fatal("moved before confirming the teleport")
	}
	s.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
	s.handle(event{kind: evMove, p: p, x: 101, y: 70, z: 100, hasPos: true})
	if p.x != 101 {
		t.Fatal("the move after confirming was ignored")
	}
}

func TestChunksFollowThePlayer(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 2})
	p := addPlayer(s, "A")
	take(t, p.conn)
	s.handle(event{kind: evMove, p: p, x: 16.5, y: 65, z: 0.5, hasPos: true}) // into chunk (1, 0)
	var chunks, unloads int
	for _, f := range take(t, p.conn) {
		switch f.id {
		case defaultVersion.playID("minecraft:level_chunk_with_light"):
			chunks++
		case defaultVersion.playID("minecraft:forget_level_chunk"):
			unloads++
		}
	}
	if chunks != 5 || unloads != 5 {
		t.Fatalf("sent %d chunks and unloaded %d, want 5 and 5", chunks, unloads)
	}
}

func TestDigCorrectsClient(t *testing.T) {
	s := newTestServer(t, Config{})
	stone := MustBlock("stone")
	s.world.SetBlock(0, 64, 0, stone)
	p := addPlayer(s, "A")
	take(t, p.conn)
	s.handle(event{kind: evDig, p: p, seq: 7, dig: Dig{X: 0, Y: 64, Z: 0, Status: DigFinished}})
	fs := take(t, p.conn)
	if len(fs) != 2 || fs[0].id != defaultVersion.playID("minecraft:block_update") || fs[1].id != defaultVersion.playID("minecraft:block_changed_ack") {
		t.Fatalf("want block change then ack, got %x", ids(fs))
	}
	r := newReader(fs[0].body)
	r.i64()
	if BlockState(r.varint()) != stone {
		t.Fatal("did not resend the real block")
	}
}

// Events from many connections while the loop runs must not race (run with -race).
func TestConcurrentEvents(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	go s.loop()
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 500 {
				switch j % 3 {
				case 0:
					s.post(event{kind: evDig, p: p, dig: Dig{X: j%48 - 24, Y: 64, Status: DigStarted}})
				case 1:
					s.post(event{kind: evChat, p: p, text: "hi"})
				default:
					s.post(event{kind: evMove, p: p, x: float64(j), y: 65, z: float64(i), hasPos: true})
				}
			}
		}()
	}
	wg.Wait()
	s.Stop()
	<-s.loopDone
}

func TestTestServerKeepsPlayersAcrossLongRuns(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("Steve")
	ts.Tick(2000)
	if !p.Online() {
		t.Fatal("test player was disconnected by the keep-alive timeout")
	}
}

// The client leaves the "Loading terrain" screen only after the level chunks load start game
// event, which vanilla sends before the first chunks.
func TestJoinStartsChunkLoading(t *testing.T) {
	for _, v := range versions {
		s := newTestServer(t, Config{ViewDistance: 2})
		p := &Player{s: s, eid: s.eid.Add(1), uuid: OfflineUUID("A"), name: "A", conn: newTestConn(), ver: v, messages: []Component{}}
		s.handle(event{kind: evJoin, p: p})
		start, batch := -1, -1
		for i, f := range take(t, p.conn) {
			switch f.id {
			case v.playID("minecraft:game_event"):
				if len(f.body) > 0 && f.body[0] == 13 && start < 0 {
					start = i
				}
			case v.playID("minecraft:chunk_batch_start"):
				if batch < 0 {
					batch = i
				}
			}
		}
		if start < 0 || batch < 0 || start > batch {
			t.Fatalf("%s: level chunks load start at %d, first chunk batch at %d", v.name, start, batch)
		}
	}
}

func TestRespawnStartsChunkLoading(t *testing.T) {
	s := newTestServer(t, Config{ViewDistance: 2})
	p := addPlayer(s, "A")
	take(t, p.conn)
	p.Respawn(s.world.spawn)
	fs := take(t, p.conn)
	v := p.ver
	if len(fs) < 2 || fs[0].id != v.playID("minecraft:respawn") || fs[1].id != v.playID("minecraft:game_event") || fs[1].body[0] != 13 {
		t.Fatalf("respawn did not start chunk loading: %x", ids(fs))
	}
}

// framePacket prefixes a packet (id + body) with its length.
func framePacket(body []byte) []byte {
	out := make([]byte, varintLen(int32(len(body)))+len(body))
	n := putVarint(out, int32(len(body)))
	copy(out[n:], body)
	return out
}

// packet frames a packet id and body parts.
func packet(id int32, body ...[]byte) []byte {
	return buildPacket(id, func(w *writer) {
		for _, b := range body {
			w.b = append(w.b, b...)
		}
	})
}

// body builds a packet body with f.
func body(f func(w *writer)) []byte {
	w := newWriter()
	f(w)
	return w.b
}
