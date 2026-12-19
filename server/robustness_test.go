package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMoveFarAwayIsClamped(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("a")
	// a chunk coordinate that would make the view loops run past the end of int32
	x := (float64(1<<31-1) - float64(ts.cfg.ViewDistance)) * 16
	done := make(chan struct{})
	go func() {
		ts.Move(p, x, 65, 0.5)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the move did not return")
	}
	if p.x != maxHorizontal {
		t.Fatalf("x = %v, want %v", p.x, maxHorizontal)
	}
}

func TestChunkCoordStaysInRange(t *testing.T) {
	for _, v := range []float64{1e300, -1e300, 34359738224} {
		if c := chunkCoord(v); c > maxChunkCoord || c < -maxChunkCoord {
			t.Fatalf("chunkCoord(%v) = %d", v, c)
		}
	}
	if c := chunkCoord(-1); c != -1 {
		t.Fatalf("chunkCoord(-1) = %d", c)
	}
}

func TestClosingMenuReturnsCursor(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("a")
	m := &Menu{Rows: 1, Storage: true, Items: []ItemStack{NewItem("stone", 10)}}
	p.OpenMenu(m)
	p.containerClicked(clickPacket{windowID: p.openWindow(), slot: 0, mode: clickPickup})
	if p.inv.cursor.Count != 10 {
		t.Fatalf("cursor %v", p.inv.cursor)
	}
	p.menuClosedByClient()
	if !p.inv.cursor.IsEmpty() || p.inv.Item(0).Count != 10 {
		t.Fatalf("cursor %v, hotbar %v", p.inv.cursor, p.inv.Item(0))
	}

	// opening another menu also puts the cursor back
	p.OpenMenu(m)
	p.containerClicked(clickPacket{windowID: p.openWindow(), slot: m.slotCount() + 27, mode: clickPickup})
	if p.inv.cursor.Count != 10 {
		t.Fatalf("cursor %v", p.inv.cursor)
	}
	p.OpenMenu(&Menu{Rows: 1})
	if !p.inv.cursor.IsEmpty() || p.inv.Item(0).Count != 10 {
		t.Fatalf("cursor %v, hotbar %v", p.inv.cursor, p.inv.Item(0))
	}
}

func TestCannotAttackSelf(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("a")
	if e, other := ts.entityTarget(p, p.eid); e != nil || other != nil {
		t.Fatal("a player can target themselves")
	}
}

func TestPacketLimiter(t *testing.T) {
	var l packetLimiter
	now := time.Now()
	for i := 0; i < packetLimit; i++ {
		if !l.allow(now) {
			t.Fatalf("packet %d refused", i)
		}
	}
	if l.allow(now) {
		t.Fatal("a packet over the limit was allowed")
	}
	if !l.allow(now.Add(packetWindow)) {
		t.Fatal("the limit did not reset")
	}
}

func TestStepHandlesOnlyQueuedEvents(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	var again func()
	again = func() {
		ran++
		ts.post(event{kind: evFunc, fn: again}) // queues another event while being handled
	}
	ts.post(event{kind: evFunc, fn: again})
	ts.step(time.Now())
	if ran != 1 {
		t.Fatalf("handled %d events in one tick, want 1", ran)
	}
}

func TestLogKeepsLinesWhenArchiveFails(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC)
	now := day
	l, err := newLogger(io.Discard, dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Infof("first day")
	// the archive name is taken by a directory, so archiving fails
	if err := os.Mkdir(filepath.Join(dir, "2026-01-01-1.log.gz"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	now = day.Add(2 * time.Minute)
	l.Infof("second day")
	b, err := os.ReadFile(filepath.Join(dir, "latest.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "first day") || !strings.Contains(string(b), "second day") {
		t.Fatalf("latest.log = %q", b)
	}
}

// flakyListener fails Accept with errs, one by one, and then reports itself closed.
type flakyListener struct {
	mu    sync.Mutex
	errs  []error
	calls int
}

func (l *flakyListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if len(l.errs) == 0 {
		return nil, net.ErrClosed
	}
	err := l.errs[0]
	l.errs = l.errs[1:]
	return nil, err
}

func (l *flakyListener) Close() error   { return nil }
func (l *flakyListener) Addr() net.Addr { return &net.TCPAddr{} }

// lockedBuffer is a log output several goroutines may write to.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// TestAcceptRetriesAfterErrors checks a failing Accept (such as running out of file
// descriptors) does not stop the server from accepting: it waits and tries again.
func TestAcceptRetriesAfterErrors(t *testing.T) {
	t.Parallel()
	for _, serve := range []struct {
		name string
		run  func(s *Server, ln net.Listener)
	}{
		{"game", (*Server).accept},
		{"rcon", (*Server).serveRCON},
	} {
		t.Run(serve.name, func(t *testing.T) {
			var out lockedBuffer
			s := newTestServer(t, Config{})
			s.log = &Logger{out: &out, now: time.Now}
			fail := errors.New("too many open files")
			ln := &flakyListener{errs: []error{fail, fail, fail}}
			done := make(chan struct{})
			go func() { serve.run(s, ln); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("accept did not end once the listener was closed")
			}
			if ln.calls != 4 {
				t.Fatalf("Accept was called %d times, want 4 (3 failures, then closed)", ln.calls)
			}
			if n := strings.Count(out.String(), "too many open files"); n != 3 {
				t.Fatalf("logged %d failures, want 3: %q", n, out.String())
			}
		})
	}
	if got := []time.Duration{acceptBackoff(0), acceptBackoff(5 * time.Millisecond), acceptBackoff(800 * time.Millisecond), acceptBackoff(time.Second)}; !slices.Equal(got, []time.Duration{5 * time.Millisecond, 10 * time.Millisecond, time.Second, time.Second}) {
		t.Fatalf("backoff %v", got)
	}
}

// TestAcceptStopsWhenStopping checks a failing Accept does not keep retrying once the server
// is stopping.
func TestAcceptStopsWhenStopping(t *testing.T) {
	s := newTestServer(t, Config{})
	s.Stop()
	ln := &flakyListener{errs: []error{errors.New("boom"), errors.New("boom")}}
	s.accept(ln)
	if ln.calls != 1 {
		t.Fatalf("Accept was called %d times after Stop", ln.calls)
	}
}

type lifecycleModule struct {
	name    string
	initErr error
	log     *[]string
}

func (m *lifecycleModule) Name() string { return m.name }
func (m *lifecycleModule) Init(*Server) error {
	*m.log = append(*m.log, "init "+m.name)
	return m.initErr
}
func (m *lifecycleModule) OnStop() { *m.log = append(*m.log, "stop "+m.name) }

// TestFailedStartStopsInitializedModules checks the modules already initialized are stopped
// again, last first, when a later module or the listener fails.
func TestFailedStartStopsInitializedModules(t *testing.T) {
	var log []string
	s := newTestServer(t, Config{})
	s.Use(&lifecycleModule{name: "a", log: &log}, &lifecycleModule{name: "b", log: &log},
		&lifecycleModule{name: "c", initErr: errors.New("broken"), log: &log}, &lifecycleModule{name: "d", log: &log})
	if err := s.Run(); err == nil || !strings.Contains(err.Error(), "module c") {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"init a", "init b", "init c", "stop b", "stop a"}; !slices.Equal(log, want) {
		t.Fatalf("got %q, want %q", log, want)
	}

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	for _, cfg := range []Config{
		{Addr: busy.Addr().String()},
		{Addr: "127.0.0.1:0", RCONPassword: "pw", RCONAddr: busy.Addr().String()},
	} {
		log = nil
		s := newTestServer(t, cfg)
		s.Use(&lifecycleModule{name: "a", log: &log}, &lifecycleModule{name: "b", log: &log})
		if err := s.Run(); err == nil {
			t.Fatal("Run succeeded on a port in use")
		}
		if want := []string{"init a", "init b", "stop b", "stop a"}; !slices.Equal(log, want) {
			t.Fatalf("%+v: got %q, want %q", cfg, log, want)
		}
		if len(s.listeners) != 0 {
			t.Fatal("a listener was left open")
		}
	}
}

type panicTicker struct{ ticks int }

func (*panicTicker) Name() string { return "panicky" }
func (m *panicTicker) OnTick(int64) {
	m.ticks++
	panic("tick broke")
}

// TestLoopRecoversFromPanics checks a panic in an event, a task, a module or a command is
// logged with its stack and the loop goes on, once the server runs for real.
func TestLoopRecoversFromPanics(t *testing.T) {
	var out lockedBuffer
	s := newTestServer(t, Config{})
	s.log = &Logger{out: &out, now: time.Now}
	s.catchPanic = true
	mod := &panicTicker{}
	s.Use(mod)
	ran := 0
	s.post(event{kind: evFunc, fn: func() { panic("event broke") }})
	s.post(event{kind: evFunc, fn: func() { ran++ }})
	s.Later(1, func() { panic("task broke") })
	s.step(time.Now())
	s.step(time.Now())
	if ran != 1 || mod.ticks != 2 {
		t.Fatalf("the loop did not go on: ran %d, ticks %d", ran, mod.ticks)
	}
	log := out.String()
	for _, want := range []string{"panic in event handler: event broke", "panic in scheduled task: task broke", "panic in module panicky OnTick: tick broke", "runtime/debug.Stack"} {
		if !strings.Contains(log, want) {
			t.Errorf("log is missing %q", want)
		}
	}

	s.RegisterCommand(Command{Name: "boom", Run: func(*CommandContext) error { panic("command broke") }})
	if got := console(s, "boom"); len(got) != 1 || !strings.Contains(got[0], "unexpected error") {
		t.Fatalf("boom replied %q", got)
	}
	if !strings.Contains(out.String(), "panic in command /boom: command broke") {
		t.Fatal("the command's panic was not logged")
	}
}

// TestTestServerPanics checks panics are not caught on test servers, so tests see them.
func TestTestServerPanics(t *testing.T) {
	s := newTestServer(t, Config{})
	s.post(event{kind: evFunc, fn: func() { panic("event broke") }})
	defer func() {
		if recover() == nil {
			t.Fatal("the panic was caught")
		}
	}()
	s.step(time.Now())
}

// TestBadRotationIsIgnored checks a NaN or infinite facing is not taken and the pitch is
// kept within straight up and straight down.
func TestBadRotationIsIgnored(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "A")
	o := addPlayer(s, "B")
	take(t, o.conn)
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	for _, r := range [][2]float32{{nan, 0}, {0, nan}, {inf, 0}, {0, -inf}} {
		s.handle(event{kind: evLook, p: p, yaw: r[0], pitch: r[1], hasRot: true})
		if p.yaw != 0 || p.pitch != 0 {
			t.Fatalf("took facing %v: %v %v", r, p.yaw, p.pitch)
		}
	}
	if got := take(t, o.conn); len(got) != 0 {
		t.Fatalf("a bad facing was sent on: %x", ids(got))
	}
	s.handle(event{kind: evLook, p: p, yaw: 30, pitch: 200, hasRot: true})
	if p.yaw != 30 || p.pitch != 90 {
		t.Fatalf("facing %v %v, want 30 90", p.yaw, p.pitch)
	}
	s.handle(event{kind: evLook, p: p, yaw: 30, pitch: -1000, hasRot: true})
	if p.pitch != -90 {
		t.Fatalf("pitch %v, want -90", p.pitch)
	}
}

// TestShutdownTurnsAwayQueuedJoins checks a player whose join was still queued at shutdown
// is disconnected rather than left connected to a stopped server.
func TestShutdownTurnsAwayQueuedJoins(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{})
	p := &Player{s: s, eid: s.eid.Add(1), uuid: OfflineUUID("Late"), name: "Late", conn: newTestConn(), ver: defaultVersion}
	s.post(event{kind: evJoin, p: p})
	s.shutdown()
	waitClosed(t, p.conn, "the queued player was not disconnected")
	if p.online {
		t.Fatal("the queued player joined")
	}
}

// TestPostFromAfterLoopEnds checks a reader gets told the loop has ended rather than
// queueing an event no one will handle.
func TestPostFromAfterLoopEnds(t *testing.T) {
	s := newTestServer(t, Config{})
	if !s.postFrom(event{kind: evFunc, fn: func() {}}) {
		t.Fatal("postFrom failed while the loop runs")
	}
	close(s.loopDone)
	for range 100 {
		if s.postFrom(event{kind: evFunc, fn: func() {}}) {
			t.Fatal("postFrom queued after the loop ended")
		}
	}
	if len(s.events) != 1 {
		t.Fatalf("%d events queued", len(s.events))
	}
}

// TestExecuteWhenQueueIsFull checks a command that could not be queued reports so instead of
// an empty reply.
func TestExecuteWhenQueueIsFull(t *testing.T) {
	s := newTestServer(t, Config{})
	for len(s.events) < cap(s.events) {
		s.events <- event{kind: evFunc, fn: func() {}}
	}
	if out, err := s.Execute("Server", "list"); !errors.Is(err, ErrQueueFull) || out != nil {
		t.Fatalf("Execute: %q, %v", out, err)
	}
}

// TestCancelledCommandDoesNotRun checks a command whose caller timed out is not run later.
func TestCancelledCommandDoesNotRun(t *testing.T) {
	s := newTestServer(t, Config{})
	ran := false
	s.RegisterCommand(Command{Name: "mark", Run: func(*CommandContext) error { ran = true; return nil }})
	req := &execRequest{sender: &bufferSender{name: "Server"}, line: "mark", done: make(chan struct{})}
	req.cancelled.Store(true)
	s.handle(event{kind: evExec, exec: req})
	select {
	case <-req.done:
	default:
		t.Fatal("the request was not answered")
	}
	if ran {
		t.Fatal("a cancelled command ran")
	}
}

// TestStatusAnswersWithClientProtocol checks the server list ping answers a supported
// client with its own protocol, and others with the newest.
func TestStatusAnswersWithClientProtocol(t *testing.T) {
	s := newTestServer(t, Config{})
	for _, c := range []struct{ asked, want int32 }{
		{versions[0].protocol, versions[0].protocol},
		{ProtocolVersion, ProtocolVersion},
		{1, ProtocolVersion},
	} {
		a, b := net.Pipe()
		go s.handleStatus(newConn(b), c.asked)
		a.SetDeadline(time.Now().Add(5 * time.Second))
		client := newConn(a)
		client.send(buildPacket(0, func(*writer) {}))
		_, data, err := client.readPacket()
		if err != nil {
			t.Fatal(err)
		}
		r := newReader(data)
		var resp struct {
			Version struct{ Protocol int }
		}
		if err := json.Unmarshal([]byte(r.str()), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Version.Protocol != int(c.want) {
			t.Errorf("asked with %d: protocol %d, want %d", c.asked, resp.Version.Protocol, c.want)
		}
		client.close()
	}
}

// TestLoggerReopensAfterFailedOpen checks a log that lost latest.log, as when opening it
// failed at a change of day, opens it again on the next line and appends to it.
func TestLoggerReopensAfterFailedOpen(t *testing.T) {
	dir := t.TempDir()
	l, err := newLogger(io.Discard, dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	l.Infof("before")
	l.file.Close()
	l.file = nil
	l.Infof("after")
	l.Close()
	l.Infof("closed")
	b, err := os.ReadFile(filepath.Join(dir, "latest.log"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, "before") || !strings.Contains(got, "after") || strings.Contains(got, "closed") {
		t.Fatalf("latest.log = %q", got)
	}
}

// TestRegisteredModuleNil checks a factory that returns no module counts as not available.
func TestRegisteredModuleNil(t *testing.T) {
	RegisterModuleInfo(ModuleInfo{Name: "test-nil-module"}, func(Settings) (Module, error) { return nil, nil })
	t.Cleanup(func() {
		regMu.Lock()
		delete(regMods, "test-nil-module")
		regMu.Unlock()
	})
	if m, ok := RegisteredModule("test-nil-module"); ok || m != nil {
		t.Fatalf("got %v, %v", m, ok)
	}
}
