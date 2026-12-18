package server

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
)

// GameMode is a player's game mode.
type GameMode int8

const (
	Survival  GameMode = 0
	Creative  GameMode = 1
	Adventure GameMode = 2
	Spectator GameMode = 3
)

var gameModeNames = []string{"survival", "creative", "adventure", "spectator"}

func (m GameMode) String() string {
	if m >= 0 && int(m) < len(gameModeNames) {
		return gameModeNames[m]
	}
	return fmt.Sprintf("GameMode(%d)", int8(m))
}

// ParseGameMode reads a game mode by name ("creative") or number ("1").
func ParseGameMode(s string) (GameMode, bool) {
	s = strings.ToLower(s)
	for i, n := range gameModeNames {
		if s == n || s == fmt.Sprint(i) {
			return GameMode(i), true
		}
	}
	return 0, false
}

// setOnline sets whether the player is online, for the game loop and the reader.
func (p *Player) setOnline(v bool) {
	p.online = v
	p.onlineFlag.Store(v)
}

// Location is a position with a facing.
type Location struct {
	X, Y, Z    float64
	Yaw, Pitch float32
}

// Player is an online player. Its methods must be called from the game loop.
type Player struct {
	s     *Server
	eid   int32
	uuid  UUID
	name  string
	props []property
	addr  string
	conn  *Conn
	ver   *version

	x, y, z    float64
	yaw, pitch float32
	mode       GameMode
	op         bool
	online     bool
	onlineFlag atomic.Bool // online, for the player's reader goroutine

	// the position last sent to other players (movement is sent as a difference)
	lastX, lastY, lastZ float64
	// the rotation the other players have, as angle bytes
	sentYaw, sentPitch int8
	pendingTeleport    bool
	tid                int32
	chunkX, chunkZ     int32 // center of the chunks the client has

	kaID     int64
	kaAt     int64 // tick the unanswered keep-alive was sent, 0 when answered
	kaSentAt int64 // unix ms, for the ping
	ping     int32
	chatSpam int

	messages []Component // what SendMessage sent, kept only on test servers

	playerState
}

// Name returns the player's name.
func (p *Player) Name() string { return p.name }

// UUID returns the player's UUID.
func (p *Player) UUID() UUID { return p.uuid }

// EntityID returns the player's entity id.
func (p *Player) EntityID() int32 { return p.eid }

// Address returns the client's IP address as the server sees it
// (behind Velocity, the address Velocity forwarded).
func (p *Player) Address() string { return p.addr }

// Online reports whether the player is still on the server.
func (p *Player) Online() bool { return p.online }

// IsOp reports whether the player is an operator.
func (p *Player) IsOp() bool { return p.op }

// Ping returns the last measured round trip in milliseconds.
func (p *Player) Ping() int32 { return p.ping }

// Location returns the player's position and facing.
func (p *Player) Location() Location {
	return Location{X: p.x, Y: p.y, Z: p.z, Yaw: p.yaw, Pitch: p.pitch}
}

// BlockPos returns the block the player's feet are in.
func (p *Player) BlockPos() (x, y, z int) {
	return int(math.Floor(p.x)), int(math.Floor(p.y)), int(math.Floor(p.z))
}

// GameMode returns the player's game mode.
func (p *Player) GameMode() GameMode { return p.mode }

// SetGameMode changes the player's game mode.
func (p *Player) SetGameMode(m GameMode) {
	if m == p.mode {
		return
	}
	if !p.online {
		p.setMode(m)
		return
	}
	others := p.s.Players()
	seen := make([]bool, len(others))
	sees := make([]bool, len(others))
	for i, o := range others {
		seen[i], sees[i] = o.seesBody(p), p.seesBody(o)
	}
	p.setMode(m)
	p.s.broadcastPacket(func(v *version) []byte { return v.playerInfoGameModePacket(p) }, nil, nil)
	for i, o := range others {
		syncBody(o, p, seen[i])
		syncBody(p, o, sees[i])
	}
}

// setMode changes the game mode and the flight that comes with it: a spectator always flies,
// as in vanilla.
func (p *Player) setMode(m GameMode) {
	p.mode = m
	p.flying = m == Spectator || p.flying && p.canFly()
	p.conn.send(p.ver.gameModeChangePacket(m))
	p.sendAbilities()
}

// syncBody spawns or removes other's body for viewer when whether it sees it has changed.
func syncBody(viewer, other *Player, saw bool) {
	switch now := viewer.seesBody(other); {
	case now && !saw:
		viewer.sendShowPlayer(other)
	case saw && !now:
		viewer.sendHidePlayer(other)
	}
}

// SendMessage shows a chat message to the player.
func (p *Player) SendMessage(msg Component) {
	if p.messages != nil {
		p.messages = append(p.messages, msg)
	}
	p.conn.send(p.ver.systemChatPacket(msg, false))
}

// SendActionBar shows a message above the hotbar.
func (p *Player) SendActionBar(msg Component) {
	if p.messages != nil {
		p.actionBars = append(p.actionBars, msg.PlainText())
	}
	p.conn.send(p.ver.systemChatPacket(msg, true))
}

// Kick disconnects the player with a reason.
func (p *Player) Kick(reason Component) {
	p.conn.kickLater(p.ver.disconnectPacket(reason))
	p.s.removePlayer(p, reason)
}

// Teleport moves the player. The client's moves are ignored until it confirms.
func (p *Player) Teleport(loc Location) {
	p.x, p.y, p.z = loc.X, loc.Y, loc.Z
	p.yaw, p.pitch = loc.Yaw, loc.Pitch
	p.tid++
	p.pendingTeleport = true
	p.conn.send(p.ver.positionPacket(p.tid, loc))
	p.syncPosition()
	if p.online {
		p.s.world.updateView(p)
	}
}

// syncPosition sends the others the player's position and rotation in full. 26.4 syncs the
// head with them; older versions get the head turned with its own packet.
func (p *Player) syncPosition() {
	yaw, pitch := angle8(p.yaw), angle8(p.pitch)
	turned := yaw != p.sentYaw
	p.lastX, p.lastY, p.lastZ = p.x, p.y, p.z
	p.sentYaw, p.sentPitch = yaw, pitch
	if !p.online {
		return
	}
	p.s.broadcastPacket(func(v *version) []byte {
		pkt := v.playerPositionSyncPacket(p)
		if turned && v.protocol < 778 {
			pkt = append(pkt, v.headRotationPacket(p)...)
		}
		return pkt
	}, p, nil)
}

func (p *Player) sender() CommandSender { return playerSender{p} }

type playerSender struct{ p *Player }

func (ps playerSender) Name() string              { return ps.p.name }
func (ps playerSender) SendMessage(msg Component) { ps.p.SendMessage(msg) }
func (ps playerSender) IsOp() bool                { return ps.p.op }
func (ps playerSender) Player() *Player           { return ps.p }
