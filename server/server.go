// Package server is a lightweight Minecraft: Java Edition server (26.1.2, protocol 775)
// with no gameplay of its own. Games are added as Modules.
package server

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Config holds the server settings.
type Config struct {
	Addr           string        // game listener, e.g. "0.0.0.0:25565"
	MOTD           string        // server list description
	MaxPlayers     int           // players allowed online at once
	MaxConnections int           // open connections, including status pings and logins in progress
	LoginThrottle  time.Duration // minimum time between logins from one IP (0 = no limit)
	OnlineMode     bool          // verify accounts with Mojang
	SessionServer  string        // Mojang session server (for tests)
	VelocitySecret string        // when set, accept only players forwarded by Velocity (modern forwarding)
	ViewDistance   int           // in chunks
	Whitelist      []string      // names or UUIDs
	WhitelistOn    bool          // whether the whitelist is enforced at start
	Ops            []string      // operators, as names or UUIDs
	RCONAddr       string        // RCON listener, e.g. "0.0.0.0:25575"
	RCONPassword   string        // RCON is disabled when empty
}

func (c *Config) setDefaults() {
	if c.Addr == "" {
		c.Addr = "0.0.0.0:25565"
	}
	if c.MOTD == "" {
		c.MOTD = "A Minecraft Server"
	}
	if c.MaxPlayers <= 0 {
		c.MaxPlayers = 20
	}
	if c.MaxConnections <= 0 {
		c.MaxConnections = c.MaxPlayers + 50
	}
	if c.SessionServer == "" {
		c.SessionServer = defaultSessionServer
	}
	if c.ViewDistance <= 0 {
		c.ViewDistance = 8
	}
	c.ViewDistance = min(c.ViewDistance, 32)
	if c.RCONAddr == "" {
		c.RCONAddr = "0.0.0.0:25575"
	}
}

// Server is a running server. Create it with New.
type Server struct {
	cfg     Config
	log     *Logger
	modules []Module
	world   *World
	cmds    *commandMap
	access  *access

	auth    *authenticator
	fwd     *forwarder
	thr     *throttle
	authSem chan struct{}
	conns   atomic.Int32
	online  atomic.Int32
	eid     atomic.Int32

	// owned by the game loop
	events   chan event
	players  map[int32]*Player
	byUUID   map[UUID]*Player
	names    sync.Map // the names online, for the logins, which are not on the loop
	tick     int64
	tps      tpsMeter
	autoSave bool
	tasks    []*Task

	inited     []Module // the modules whose Init succeeded, in order
	catchPanic bool     // recover from panics in the game loop and commands (set by Run)

	mu        sync.Mutex
	listeners []io.Closer
	stopOnce  sync.Once
	stopCh    chan struct{}
	loopDone  chan struct{}
}

// New creates a server. log may be nil to log to stdout only.
func New(cfg Config, log *Logger) (*Server, error) {
	cfg.setDefaults()
	if log == nil {
		log = &Logger{out: os.Stdout, now: time.Now}
	}
	s := &Server{
		cfg:      cfg,
		log:      log,
		cmds:     newCommandMap(),
		access:   &access{whitelist: newPlayerList(cfg.Whitelist), whitelistOn: cfg.WhitelistOn, ops: newPlayerList(cfg.Ops)},
		thr:      newThrottle(cfg.LoginThrottle),
		authSem:  make(chan struct{}, 32),
		events:   make(chan event, 4096),
		players:  map[int32]*Player{},
		byUUID:   map[UUID]*Player{},
		autoSave: true,
		stopCh:   make(chan struct{}),
		loopDone: make(chan struct{}),
	}
	s.world = newWorld(s)
	s.tps.reset(time.Now())
	switch {
	case cfg.VelocitySecret != "":
		s.fwd = &forwarder{secret: []byte(cfg.VelocitySecret)}
	case cfg.OnlineMode:
		a, err := newAuthenticator(cfg.SessionServer)
		if err != nil {
			return nil, err
		}
		s.auth = a
	}
	registerBuiltins(s)
	return s, nil
}

// Use adds modules. Call it before Run.
func (s *Server) Use(mods ...Module) { s.modules = append(s.modules, mods...) }

// Run initializes the modules, listens and runs the game loop until Stop is called.
func (s *Server) Run() error {
	s.catchPanic = true
	if err := s.initModules(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		s.stopInited()
		return err
	}
	s.addListener(ln)
	switch {
	case s.fwd != nil:
		s.log.Infof("Velocity modern forwarding is on: only players forwarded by Velocity can join")
	case s.auth != nil:
		s.log.Infof("Online mode: accounts are verified with %s", s.cfg.SessionServer)
	default:
		s.log.Warnf("Offline mode: accounts are not verified, so anyone can join under any name")
	}
	if s.cfg.RCONPassword != "" {
		rl, err := net.Listen("tcp", s.cfg.RCONAddr)
		if err != nil {
			s.closeListeners()
			s.stopInited()
			return fmt.Errorf("rcon: %w", err)
		}
		s.addListener(rl)
		s.log.Infof("RCON running on %s", rl.Addr())
		go s.serveRCON(rl)
	}
	s.log.Infof("Listening on %s (Minecraft %s, protocol %d-%d, max %d players, view distance %d)",
		ln.Addr(), VersionRange, versions[0].protocol, ProtocolVersion, s.cfg.MaxPlayers, s.cfg.ViewDistance)
	go s.accept(ln)
	s.loop()
	time.Sleep(300 * time.Millisecond) // let disconnect messages go out
	s.log.Infof("Server stopped")
	return nil
}

// initModules initializes the modules in order. When one fails, those already initialized
// are stopped again.
func (s *Server) initModules() error {
	names := make([]string, 0, len(s.modules))
	for _, m := range s.modules {
		if i, ok := m.(Initializer); ok {
			if err := i.Init(s); err != nil {
				s.stopInited()
				return fmt.Errorf("module %s: %w", m.Name(), err)
			}
			s.inited = append(s.inited, m)
		}
		names = append(names, m.Name())
	}
	if len(names) > 0 {
		s.log.Infof("Modules: %s", strings.Join(names, ", "))
	}
	return nil
}

// stopInited stops the initialized modules, last first, when Run fails before the game loop
// starts (the loop stops them itself in shutdown).
func (s *Server) stopInited() {
	for i := len(s.inited) - 1; i >= 0; i-- {
		if h, ok := s.inited[i].(StopHandler); ok {
			h.OnStop()
		}
	}
	s.inited = nil
}

// safeCall runs fn, part of the game loop or a command. Once the server runs for real, a
// panic in it is logged with its stack and the loop goes on; on test servers it is not
// caught, so tests see it. It reports whether fn returned normally.
func (s *Server) safeCall(where string, fn func()) (ok bool) {
	if !s.catchPanic {
		fn()
		return true
	}
	defer func() {
		if r := recover(); r != nil {
			s.log.Warnf("panic in %s: %v\n%s", where, r, debug.Stack())
			ok = false
		}
	}()
	fn()
	return true
}

func (s *Server) addListener(c io.Closer) {
	s.mu.Lock()
	s.listeners = append(s.listeners, c)
	s.mu.Unlock()
}

func (s *Server) closeListeners() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.listeners {
		l.Close()
	}
	s.listeners = nil
}

func (s *Server) accept(ln net.Listener) {
	var delay time.Duration
	for {
		nc, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || s.stopping() {
				return
			}
			// e.g. too many open files: wait and try again rather than stop accepting
			delay = acceptBackoff(delay)
			s.log.Warnf("accept: %v (retrying in %v)", err, delay)
			if !s.sleep(delay) {
				return
			}
			continue
		}
		delay = 0
		if int(s.conns.Add(1)) > s.cfg.MaxConnections {
			s.conns.Add(-1)
			nc.Close()
			continue
		}
		go func() {
			defer s.conns.Add(-1)
			s.handleConn(nc)
		}()
	}
}

// acceptBackoff returns how long to wait after a failed Accept: 5ms, doubling up to a second.
func acceptBackoff(d time.Duration) time.Duration {
	if d == 0 {
		return 5 * time.Millisecond
	}
	return min(2*d, time.Second)
}

// sleep waits for d, or returns false as soon as the server is stopping.
func (s *Server) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-s.stopCh:
		return false
	}
}

// Stop asks the server to stop. It may be called from any goroutine.
func (s *Server) Stop() {
	s.stopOnce.Do(func() { close(s.stopCh) })
}

func (s *Server) stopping() bool {
	select {
	case <-s.stopCh:
		return true
	default:
		return false
	}
}

// ---- for modules (game loop only) ----

// World returns the world.
func (s *Server) World() *World { return s.world }

// Log returns the server log.
func (s *Server) Log() *Logger { return s.log }

// Tick returns the number of ticks since start.
func (s *Server) Tick() int64 { return s.tick }

// MaxPlayers returns the player limit.
func (s *Server) MaxPlayers() int { return s.cfg.MaxPlayers }

// Players returns the online players in the order they joined.
func (s *Server) Players() []*Player {
	out := make([]*Player, 0, len(s.players))
	for _, p := range s.players {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].eid < out[j].eid })
	return out
}

// Player finds an online player by name (case-insensitive), or returns nil.
func (s *Server) Player(name string) *Player {
	for _, p := range s.players {
		if strings.EqualFold(p.name, name) {
			return p
		}
	}
	return nil
}

// PlayerByUUID finds an online player by UUID, or returns nil.
func (s *Server) PlayerByUUID(id UUID) *Player { return s.byUUID[id] }

// Broadcast sends a chat message to every player and the log.
func (s *Server) Broadcast(msg Component) {
	s.log.Infof("%s", msg.PlainText())
	var pv perVersion
	for _, p := range s.players {
		if p.messages != nil {
			p.messages = append(p.messages, msg)
		}
		pv.send(p, func(v *version) []byte { return v.systemChatPacket(msg, false) })
	}
}

// broadcastPacket sends a packet, built once per version, to every player but except that
// passes filter (nil for all).
func (s *Server) broadcastPacket(build func(v *version) []byte, except *Player, filter func(*Player) bool) {
	var pv perVersion
	for _, p := range s.players {
		if p != except && (filter == nil || filter(p)) {
			pv.send(p, build)
		}
	}
}

// perVersion builds a packet at most once per version, for sending one packet to many
// players: players on the same version share its bytes. A nil packet is not sent.
type perVersion struct {
	built [len(versions)][]byte
	done  [len(versions)]bool
}

func (pv *perVersion) get(v *version, build func(v *version) []byte) []byte {
	i := v.packetIndex
	if !pv.done[i] {
		pv.built[i], pv.done[i] = build(v), true
	}
	return pv.built[i]
}

// send sends the packet for p's version to p.
func (pv *perVersion) send(p *Player, build func(v *version) []byte) {
	if pkt := pv.get(p.ver, build); pkt != nil {
		p.conn.send(pkt)
	}
}

// RegisterCommand adds a command. Its name and aliases must not be taken already.
func (s *Server) RegisterCommand(c Command) error { return s.cmds.register(c) }
