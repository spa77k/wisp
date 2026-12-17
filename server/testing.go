package server

import (
	"io"
	"net"
	"time"
)

// TestServer runs a server without network or game loop, for testing modules.
// Each method handles one event at once, as the loop would.
type TestServer struct {
	*Server
}

// NewTestServer creates a server with the modules and calls their Init.
func NewTestServer(cfg Config, mods ...Module) (*TestServer, error) {
	s, err := New(cfg, &Logger{out: io.Discard, now: time.Now})
	if err != nil {
		return nil, err
	}
	s.Use(mods...)
	if err := s.initModules(); err != nil {
		return nil, err
	}
	return &TestServer{s}, nil
}

// Join adds a player called name and returns it. Its messages are recorded (see Messages).
func (t *TestServer) Join(name string) *Player {
	p := &Player{s: t.Server, eid: t.eid.Add(1), uuid: OfflineUUID(name), name: name, addr: "127.0.0.1", conn: newDiscardConn(), ver: defaultVersion, messages: []Component{}}
	t.handle(event{kind: evJoin, p: p})
	t.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
	return p
}

// Quit removes a player as if they disconnected, and closes its connection.
func (t *TestServer) Quit(p *Player) {
	t.handle(event{kind: evQuit, p: p})
	p.conn.close()
}

// Move moves a player as the client would, confirming any pending teleport first.
func (t *TestServer) Move(p *Player, x, y, z float64) {
	if p.pendingTeleport {
		t.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
	}
	t.handle(event{kind: evMove, p: p, x: x, y: y, z: z, hasPos: true})
}

// Dig sends a block-breaking action.
func (t *TestServer) Dig(p *Player, x, y, z int, status DigStatus) {
	t.handle(event{kind: evDig, p: p, dig: Dig{X: x, Y: y, Z: z, Status: status}})
}

// Chat sends a chat message from a player.
func (t *TestServer) Chat(p *Player, msg string) { t.handle(event{kind: evChat, p: p, text: msg}) }

// Command runs a command typed by a player (without the leading slash).
func (t *TestServer) Command(p *Player, line string) {
	t.handle(event{kind: evCommand, p: p, text: line})
}

// Console runs a command as the console and returns its replies.
func (t *TestServer) Console(line string) []string {
	b := &bufferSender{name: "Server"}
	t.cmds.dispatch(t.Server, b, line)
	return b.lines
}

// Tick advances the game by n ticks. Test players answer keep-alives at once.
func (t *TestServer) Tick(n int) {
	for range n {
		t.step(time.Now())
		for _, p := range t.players {
			p.kaAt = 0
		}
	}
}

// Messages returns the plain text of the chat messages the player got since the last call.
func (t *TestServer) Messages(p *Player) []string {
	out := make([]string, len(p.messages))
	for i, m := range p.messages {
		out[i] = m.PlainText()
	}
	p.messages = p.messages[:0]
	return out
}

// newDiscardConn is a connection whose packets are thrown away.
func newDiscardConn() *Conn {
	c := newQueue(discardNet{})
	go func() {
		var bufs [][]byte
		for {
			select {
			case <-c.wake:
				bufs = c.take(bufs)
				clear(bufs)
			case <-c.closed:
				return
			}
		}
	}()
	return c
}

type discardNet struct{}

func (discardNet) Read([]byte) (int, error)         { return 0, io.EOF }
func (discardNet) Write(b []byte) (int, error)      { return len(b), nil }
func (discardNet) Close() error                     { return nil }
func (discardNet) LocalAddr() net.Addr              { return nil }
func (discardNet) RemoteAddr() net.Addr             { return nil }
func (discardNet) SetDeadline(time.Time) error      { return nil }
func (discardNet) SetReadDeadline(time.Time) error  { return nil }
func (discardNet) SetWriteDeadline(time.Time) error { return nil }
