package server

import (
	"bufio"
	"bytes"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// startLogin sends the handshake and the login start of name and returns the first answer's id.
func startLogin(t *testing.T, s *Server, name string) (net.Conn, int32) {
	t.Helper()
	serverConn, nc := net.Pipe()
	t.Cleanup(func() { nc.Close() })
	go s.handleConn(serverConn)
	nc.SetDeadline(time.Now().Add(5 * time.Second))
	v := defaultVersion
	writeClientPacket(t, nc, 0x00, body(func(w *writer) {
		w.varint(v.protocol)
		w.str("localhost")
		w.u16(25565)
		w.varint(2)
	}))
	writeClientPacket(t, nc, v.loginServerID("minecraft:hello"), body(func(w *writer) {
		w.str(name)
		w.uuid(OfflineUUID(name))
	}))
	id, _ := readClientPacket(t, bufio.NewReader(nc))
	return nc, id
}

// A player whose connection dropped reconnects before the server notices: on a full server they
// must get their own place back, and nobody else may.
func TestReconnectToAFullServer(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{MaxPlayers: 1})
	old := addPlayer(s, "Alice")
	v := defaultVersion
	if _, id := startLogin(t, s, "Bob"); id != v.loginID("minecraft:login_disconnect") {
		t.Fatalf("Bob got packet %#x on a full server", id)
	}
	if _, id := startLogin(t, s, "Alice"); id != v.loginID("minecraft:login_finished") {
		t.Fatalf("Alice got packet %#x, not her place", id)
	}
	again := addPlayer(s, "Alice")
	if old.Online() || !again.Online() || len(s.players) != 1 {
		t.Fatalf("old online %v, new online %v, %d players", old.Online(), again.Online(), len(s.players))
	}
	s.handle(event{kind: evQuit, p: again})
	addPlayer(s, "Carol")
	if _, id := startLogin(t, s, "Alice"); id != v.loginID("minecraft:login_disconnect") {
		t.Fatalf("Alice got packet %#x after leaving a full server", id)
	}
}

// A player who gives up between the login and the join leaves a line saying so.
func TestLostLoginIsLogged(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{MaxPlayers: 1})
	out := &syncBuffer{}
	s.log = &Logger{out: out, now: time.Now}
	nc, _ := startLogin(t, s, "Alice")
	nc.Close()
	for i := 0; i < 200 && !strings.Contains(out.String(), "Alice lost connection while logging in"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(out.String(), "Alice lost connection while logging in") {
		t.Fatalf("log: %q", out.String())
	}
}
