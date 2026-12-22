package server

import (
	"math"
	"sync/atomic"
	"time"
)

// The game loop owns players, the world and the modules, and handles everything at 20 ticks a second.

type eventKind int

const (
	evJoin eventKind = iota
	evQuit
	evMove
	evLook
	evDig
	evKeepAlive
	evTeleportConfirm
	evChat
	evCommand
	evExec
	evFunc
)

type event struct {
	kind       eventKind
	p          *Player
	x, y, z    float64
	yaw, pitch float32
	hasPos     bool
	hasRot     bool
	dig        Dig
	seq        int32
	keepAlive  int64
	teleportID int32
	text       string
	exec       *execRequest
	onGround   bool
	fn         func()
}

// execRequest runs a console or RCON command on the loop and returns its output.
type execRequest struct {
	sender    *bufferSender
	line      string
	done      chan struct{}
	dropped   atomic.Bool // the queue was full, so the command was not run
	cancelled atomic.Bool // the caller gave up waiting, so the command is not to be run
}

// post queues an event without waiting. It is for callers that must not block (Post may be
// called from the game loop itself); when the queue is full the event is dropped.
func (s *Server) post(e event) {
	select {
	case s.events <- e:
	default:
		s.log.Warnf("event queue is full: an event was dropped")
		if e.exec != nil {
			e.exec.dropped.Store(true)
			close(e.exec.done)
		}
	}
}

// postFrom queues an event from a player's reader goroutine. When the queue is full it waits,
// so the reader stops reading and only that client is slowed down; no event is lost, the quit
// included. It returns false, without queueing, once the game loop has ended.
func (s *Server) postFrom(e event) bool {
	select {
	case <-s.loopDone:
		return false
	default:
	}
	select {
	case s.events <- e:
		return true
	case <-s.loopDone:
		return false
	}
}

func (s *Server) loop() {
	defer close(s.loopDone)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			s.shutdown()
			return
		case now := <-ticker.C:
			s.step(now)
		}
	}
}

func (s *Server) step(now time.Time) {
	s.tick++
	// only the events queued so far: readers keep adding while they are handled
	for n := len(s.events); n > 0; n-- {
		e := <-s.events
		s.safeCall("event handler", func() { s.handle(e) })
	}
	s.tickPlayers()
	for _, p := range s.players {
		if len(p.effects) > 0 || p.fireTicks > 0 {
			p.tickEffects()
		}
		if p.usingSince != 0 {
			s.tickUseItem(p)
		}
	}
	s.safeCall("entity tick", s.world.tickEntities)
	s.runTasks()
	s.safeCall("block tick", s.world.tickBlockTicks)
	for _, m := range s.modules {
		if h, ok := m.(TickHandler); ok {
			s.safeCall("module "+m.Name()+" OnTick", func() { h.OnTick(s.tick) })
		}
	}
	s.tps.tick(now)
}

func (s *Server) shutdown() {
	s.log.Infof("Stopping server")
	s.closeListeners()
	for _, m := range s.modules {
		if h, ok := m.(StopHandler); ok {
			h.OnStop()
		}
	}
	reason := Translate("multiplayer.disconnect.server_shutdown")
	for _, p := range s.Players() {
		p.Kick(reason)
	}
	// answer commands still queued, and turn away players who were about to join
	for {
		select {
		case e := <-s.events:
			if e.exec != nil {
				close(e.exec.done)
			}
			if e.kind == evJoin && e.p != nil && e.p.conn != nil {
				e.p.conn.kickLater(e.p.ver.disconnectPacket(reason))
			}
		default:
			return
		}
	}
}

func (s *Server) handle(e event) {
	if e.kind == evExec {
		defer close(e.exec.done)
		if !e.exec.cancelled.Load() {
			s.cmds.dispatch(s, e.exec.sender, e.exec.line)
		}
		return
	}
	if e.kind == evFunc {
		e.fn()
		return
	}
	if e.kind == evJoin {
		s.join(e.p)
		return
	}
	p := e.p
	if !p.online {
		return
	}
	switch e.kind {
	case evQuit:
		s.removePlayer(p, nil)
	case evMove:
		s.move(p, e)
	case evLook:
		s.move(p, e)
	case evDig:
		s.dig(p, e.dig, e.seq)
	case evKeepAlive:
		if e.keepAlive == p.kaID && p.kaAt != 0 {
			p.kaAt = 0
			p.ping = int32(min(time.Now().UnixMilli()-p.kaSentAt, math.MaxInt32))
		}
	case evTeleportConfirm:
		if p.pendingTeleport && e.teleportID == p.tid {
			p.pendingTeleport = false
		}
	case evChat:
		s.chat(p, e.text)
	case evCommand:
		s.playerCommand(p, e.text)
	}
}

func (s *Server) join(p *Player) {
	// the same account is already online: the old connection goes
	if old := s.byUUID[p.uuid]; old != nil {
		old.Kick(Translate("multiplayer.disconnect.duplicate_login"))
	}
	if len(s.players) >= s.cfg.MaxPlayers {
		p.conn.kickLater(p.ver.disconnectPacket(Translate("multiplayer.disconnect.server_full")))
		return
	}
	if p.inv == nil {
		p.initState()
	}
	spawn := s.world.spawn
	p.x, p.y, p.z, p.yaw, p.pitch = spawn.X, spawn.Y, spawn.Z, spawn.Yaw, spawn.Pitch
	p.lastX, p.lastY, p.lastZ = p.x, p.y, p.z
	p.sentYaw, p.sentPitch = angle8(p.yaw), angle8(p.pitch) // as the others are about to spawn it
	p.tid = 1
	p.pendingTeleport = true
	p.op = s.access.isOp(p.uuid, p.name)

	c := p.conn
	v := p.ver
	c.send(v.playLoginPacket(p.eid, s.cfg.MaxPlayers, s.cfg.ViewDistance, p.mode, s.cfg.OnlineMode))
	c.send(v.declareCommandsPacket(s.cmds.visible(p.op)))
	c.send(v.spawnPositionPacket(spawn))
	c.send(v.positionPacket(p.tid, spawn))
	c.send(v.healthPacket())
	c.send(v.gameModeChangePacket(p.mode))
	p.sendInventory()
	p.sendHeldSlot()
	p.sendTime(s.world.timeOfDay, s.world.timeAdvance)
	s.world.sendInitialChunks(p)

	// the newcomer learns about everyone else
	if len(s.players) > 0 {
		existing := s.Players()
		c.send(v.playerInfoPacket(existing))
		for _, other := range existing {
			if p.seesBody(other) {
				c.send(v.spawnEntityPacket(other))
				c.send(v.playerMetaPacket(other))
			}
		}
	}
	s.players[p.eid] = p
	s.byUUID[p.uuid] = p
	s.names.Store(p.name, true)
	p.setOnline(true)
	s.online.Store(int32(len(s.players)))

	// everyone, the newcomer included, learns about the newcomer
	s.broadcastPacket(func(v *version) []byte { return v.playerInfoPacket([]*Player{p}) }, nil, nil)
	s.broadcastPacket(func(v *version) []byte { return v.spawnEntityPacket(p) }, p, func(o *Player) bool { return o.seesBody(p) })
	// the skin layers are not part of the spawn and default to none on the client
	s.broadcastPacket(func(v *version) []byte { return v.playerMetaPacket(p) }, p, func(o *Player) bool { return o.seesBody(p) })
	s.log.Infof("%s[/%s] logged in with entity id %d at (%.1f, %.1f, %.1f)", p.name, p.addr, p.eid, p.x, p.y, p.z)
	s.Broadcast(Translate("multiplayer.player.joined", Text(p.name)).Color("yellow"))
	for _, m := range s.modules {
		if h, ok := m.(JoinHandler); ok {
			h.OnJoin(p)
		}
	}
}

// removePlayer takes a player off the server. reason is logged when not nil.
func (s *Server) removePlayer(p *Player, reason Component) {
	if !p.online {
		return
	}
	// as when a window closes: the menu lets go of the player and the item on the cursor
	// stays in the game where the player stood
	if m := p.menu; m != nil {
		p.menu = nil
		m.removeViewer(p)
		if m.OnClose != nil {
			m.OnClose(p)
		}
		// OnClose may have opened a menu again
		if m := p.menu; m != nil {
			p.menu = nil
			m.removeViewer(p)
		}
	}
	if c := normStack(p.inv.cursor); !c.IsEmpty() {
		p.inv.cursor = ItemStack{}
		p.inv.dragMode, p.inv.dragSlots = 0, nil
		p.throwIntoWorld(c)
	}
	p.setOnline(false)
	for b := range p.bossBars {
		delete(b.players, p)
	}
	delete(s.players, p.eid)
	delete(s.byUUID, p.uuid)
	s.names.Delete(p.name)
	s.forgetPlayer(p)
	s.online.Store(int32(len(s.players)))
	s.broadcastPacket(func(v *version) []byte { return v.playerRemovePacket(p.uuid) }, nil, nil)
	s.broadcastPacket(func(v *version) []byte { return v.entityDestroyPacket(p.eid) }, nil, nil)
	if reason != nil {
		s.log.Infof("%s lost connection: %s", p.name, reason.PlainText())
	} else {
		s.log.Infof("%s lost connection: Disconnected", p.name)
		if t := p.conn.trail.describe(p.ver); t != "" {
			s.log.Infof("%s: last packets sent (%s, oldest first): %s", p.name, p.ver.name, t)
		}
	}
	s.Broadcast(Translate("multiplayer.player.left", Text(p.name)).Color("yellow"))
	for _, m := range s.modules {
		if h, ok := m.(QuitHandler); ok {
			h.OnQuit(p)
		}
	}
}

func (s *Server) move(p *Player, e event) {
	if p.pendingTeleport {
		return // the client has not caught up with a teleport yet
	}
	if e.hasPos {
		if math.IsNaN(e.x) || math.IsNaN(e.y) || math.IsNaN(e.z) || math.IsInf(e.x+e.y+e.z, 0) {
			return
		}
		// as vanilla clamps them
		e.x = max(min(e.x, maxHorizontal), -maxHorizontal)
		e.z = max(min(e.z, maxHorizontal), -maxHorizontal)
		e.y = max(min(e.y, maxVertical), -maxVertical)
		dy := e.y - p.y
		p.velX, p.velY, p.velZ = e.x-p.x, dy, e.z-p.z
		p.moveTick = s.tick
		p.x, p.y, p.z = e.x, e.y, e.z
		s.world.updateView(p)
		s.trackFall(p, dy, e.onGround)
	} else {
		s.trackFall(p, 0, e.onGround)
	}
	if e.hasRot {
		if badAngle(e.yaw) || badAngle(e.pitch) {
			e.hasRot = false // a broken client: keep the old facing
		} else {
			p.yaw, p.pitch = e.yaw, max(min(e.pitch, 90), -90)
		}
	}
	tid := p.tid
	for _, m := range s.modules {
		if h, ok := m.(MoveHandler); ok {
			h.OnMove(p)
			if !p.online || p.tid != tid {
				return // teleported or kicked
			}
		}
	}
	s.broadcastMove(p, e.hasPos, e.hasRot)
}

func badAngle(a float32) bool { return math.IsNaN(float64(a)) || math.IsInf(float64(a), 0) }

// The coordinates a client may move to, as in vanilla.
const (
	maxHorizontal = 3.0e7
	maxVertical   = 2.0e7
)

// broadcastMove shows the others how a player moved: a move that rounds to no difference
// and a rotation whose angle bytes did not change are not sent, and a move with a rotation
// goes in one packet.
func (s *Server) broadcastMove(p *Player, moved, rotated bool) {
	var dx, dy, dz int16
	posChanged := false
	if moved {
		fx := math.Round((p.x - p.lastX) * 4096)
		fy := math.Round((p.y - p.lastY) * 4096)
		fz := math.Round((p.z - p.lastZ) * 4096)
		switch {
		case math.Abs(fx) > 32767 || math.Abs(fy) > 32767 || math.Abs(fz) > 32767:
			p.syncPosition()
		case fx != 0 || fy != 0 || fz != 0:
			dx, dy, dz = int16(fx), int16(fy), int16(fz)
			posChanged = true
			p.lastX, p.lastY, p.lastZ = p.x, p.y, p.z
		}
		// a move that rounds to nothing is kept in the difference to the next one
	}
	yaw, pitch := angle8(p.yaw), angle8(p.pitch)
	headChanged := rotated && yaw != p.sentYaw
	rotChanged := rotated && (headChanged || pitch != p.sentPitch)
	switch {
	case posChanged && rotChanged:
		s.broadcastPacket(func(v *version) []byte { return v.relMoveRotPacket(p, dx, dy, dz) }, p, nil)
	case posChanged:
		s.broadcastPacket(func(v *version) []byte { return v.relMovePacket(p, dx, dy, dz) }, p, nil)
	case rotChanged:
		s.broadcastPacket(func(v *version) []byte { return v.entityLookPacket(p) }, p, nil)
	}
	if headChanged {
		s.broadcastPacket(func(v *version) []byte { return v.headRotationPacket(p) }, p, nil)
	}
	if rotChanged {
		p.sentYaw, p.sentPitch = yaw, pitch
	}
}

func (s *Server) dig(p *Player, d Dig, seq int32) {
	for _, m := range s.modules {
		if h, ok := m.(DigHandler); ok {
			h.OnDig(p, d)
			if !p.online {
				return
			}
		}
	}
	if d.Status == DigStarted || d.Status == DigFinished {
		// the client may have predicted the break: tell it what the block really is
		p.conn.send(p.ver.blockChangePacket(d.X, d.Y, d.Z, s.world.Block(d.X, d.Y, d.Z)))
	}
	p.conn.send(p.ver.ackDigPacket(seq))
}

// tickPlayers handles keep-alives (sent every 10 seconds; no answer within 15 seconds
// disconnects), the chat spam counter and the ping shown in the player list.
func (s *Server) tickPlayers() {
	send := s.tick%200 == 0
	for _, p := range s.players {
		if p.chatSpam > 0 {
			p.chatSpam--
		}
		if p.kaAt > 0 && s.tick-p.kaAt > 300 {
			p.Kick(Translate("disconnect.timeout"))
			continue
		}
		if send && p.kaAt == 0 {
			p.kaID = s.tick*1000 + int64(p.eid)
			p.kaAt = s.tick
			p.kaSentAt = time.Now().UnixMilli()
			p.conn.send(p.ver.keepAlivePacket(p.kaID))
		}
	}
	if send && len(s.players) > 0 {
		ps := s.Players()
		s.broadcastPacket(func(v *version) []byte { return v.playerInfoLatencyPacket(ps) }, nil, nil)
	}
}
