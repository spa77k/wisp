package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
	"unicode/utf16"
)

// Handshake, status, login and configuration. Play packets are read in readPlay.

func (s *Server) handleConn(nc net.Conn) {
	c := newConn(nc)
	defer c.close()
	nc.SetReadDeadline(time.Now().Add(30 * time.Second))

	id, data, err := c.readPacket()
	if err != nil || id != 0x00 {
		return
	}
	r := newReader(data)
	protocol := r.varint()
	r.str() // server address
	r.i16() // port
	next := r.varint()
	if r.err != nil {
		return
	}
	v := versionFor(protocol)
	switch next {
	case 1:
		s.handleStatus(c, protocol)
	case 2:
		if v == nil {
			// Same wording as vanilla: the client is too old, or newer than the server.
			key := "multiplayer.disconnect.outdated_server"
			if protocol < versions[0].protocol {
				key = "multiplayer.disconnect.outdated_client"
			}
			c.kick(defaultVersion.loginDisconnect(Translate(key, Text(Version))))
			return
		}
		s.handleLogin(c, v)
	}
}

type statusResponse struct {
	Version struct {
		Name     string `json:"name"`
		Protocol int    `json:"protocol"`
	} `json:"version"`
	Players struct {
		Max    int `json:"max"`
		Online int `json:"online"`
	} `json:"players"`
	Description        Component `json:"description"`
	EnforcesSecureChat bool      `json:"enforcesSecureChat"`
}

// handleStatus answers a server list ping. A client of a supported version is told its own
// protocol, so it does not show the server as incompatible.
func (s *Server) handleStatus(c *Conn, protocol int32) {
	if _, _, err := c.readPacket(); err != nil { // status request
		return
	}
	v := defaultVersion
	var resp statusResponse
	resp.Version.Name = VersionRange
	resp.Version.Protocol = ProtocolVersion
	if versionFor(protocol) != nil {
		resp.Version.Protocol = int(protocol)
	}
	resp.Players.Max = s.cfg.MaxPlayers
	resp.Players.Online = int(s.online.Load())
	resp.Description = Text(s.cfg.MOTD)
	js, _ := json.Marshal(resp)
	c.send(buildPacket(v.statusID("minecraft:status_response"), func(w *writer) { w.str(string(js)) }))

	id, data, err := c.readPacket()
	if err != nil || id != v.statusServerID("minecraft:ping_request") {
		return
	}
	t := newReader(data).i64()
	c.send(buildPacket(v.statusID("minecraft:pong_response"), func(w *writer) { w.i64(t) }))
	time.Sleep(50 * time.Millisecond) // let the pong go out before closing
}

// maxNameLength is the longest player name the protocol carries, in UTF-16 code units.
const maxNameLength = 16

// validName reports whether a player name fits the protocol: at most 16 UTF-16 code units (one
// per letter or kana, two above U+FFFF), which take at most three bytes each. Names forwarded by
// a proxy may be Bedrock gamertags, so they are not only ASCII.
func validName(name string) bool {
	if name == "" || len(name) > maxNameLength*3 {
		return false
	}
	n := 0
	for _, r := range name {
		n += utf16.RuneLen(r)
	}
	return n <= maxNameLength
}

func (s *Server) handleLogin(c *Conn, v *version) {
	nc := c.nc
	id, data, err := c.readPacket()
	if err != nil || id != v.loginServerID("minecraft:hello") { // login start
		return
	}
	r := newReader(data)
	name := r.str()
	r.uuid() // the UUID the client sends is not used
	if r.err != nil || !validName(name) {
		return
	}
	if s.stopping() {
		c.kick(v.loginDisconnect(Translate("multiplayer.disconnect.server_shutdown")))
		return
	}

	var prof *profile
	addr := nc.RemoteAddr().String()
	if a, ok := nc.RemoteAddr().(*net.TCPAddr); ok {
		addr = a.IP.String()
	}
	switch {
	case s.fwd != nil:
		// Velocity limits logins itself, and players switching servers reconnect quickly,
		// so the per-IP throttle is not used here.
		prof, addr, err = s.fwd.login(c, v)
		if err != nil {
			s.log.Warnf("%s (%s) was not forwarded by Velocity: %v", name, nc.RemoteAddr(), err)
			c.kick(v.loginDisconnect(Text("This server requires you to connect with Velocity.")))
			return
		}
	case !s.thr.allow(nc.RemoteAddr()):
		c.kick(v.loginDisconnect(Text("Connection throttled! Please wait before reconnecting.")))
		return
	}
	// Someone who is still online reconnects into their own place: join drops the old connection.
	account := name
	if prof != nil {
		account = prof.name
	}
	if _, back := s.names.Load(account); !back && int(s.online.Load()) >= s.cfg.MaxPlayers {
		c.kick(v.loginDisconnect(Translate("multiplayer.disconnect.server_full")))
		return
	}
	if prof == nil && s.auth != nil {
		select {
		case s.authSem <- struct{}{}:
		default:
			c.kick(v.loginDisconnect(Text("The server is busy. Please try again.")))
			return
		}
		prof, err = s.auth.login(c, v, name)
		<-s.authSem
		if err != nil {
			s.log.Warnf("%s (%s) failed to verify: %v", name, addr, err)
			c.kick(v.loginDisconnect(Translate("multiplayer.disconnect.unverified_username")))
			return
		}
	}
	if prof == nil {
		prof = &profile{uuid: OfflineUUID(name), name: name}
	}
	if !s.access.allows(prof.uuid, prof.name) {
		s.log.Infof("%s (%s) is not whitelisted", prof.name, prof.uuid)
		c.kick(v.loginDisconnect(Translate("multiplayer.disconnect.not_whitelisted")))
		return
	}
	s.log.Infof("UUID of player %s is %s", prof.name, prof.uuid)
	// From here to the join nothing else tells that the player gave up, or why.
	lost := func(stage string, err error) {
		s.log.Infof("%s lost connection while %s: %v", prof.name, stage, err)
	}

	// Login Success (no compression)
	c.send(v.loginSuccessPacket(prof, 0))
	id, _, err = c.readPacket()
	if err == nil && id != v.loginServerID("minecraft:login_acknowledged") {
		err = fmt.Errorf("unexpected packet 0x%02x", id)
	}
	if err != nil {
		lost("logging in", err)
		return
	}

	// configuration
	c.send(v.knownPacksRequest())
	known := false
	for {
		pid, pdata, err := c.readPacket()
		if err != nil {
			lost("choosing data packs", err)
			return
		}
		if pid == v.configServerID("minecraft:select_known_packs") {
			known = clientKnowsCore(pdata, v)
			break
		}
	}
	c.send(v.featureFlagsPacket())
	if known {
		c.send(v.names)
	} else {
		c.send(v.full)
	}
	c.send(v.tags)
	c.send(v.finishConfigurationPacket())
	for {
		pid, _, err := c.readPacket()
		if err != nil {
			lost("loading the registries", err)
			return
		}
		if pid == v.configServerID("minecraft:finish_configuration") {
			break
		}
	}

	nc.SetReadDeadline(time.Time{})
	p := &Player{s: s, eid: s.eid.Add(1), uuid: prof.uuid, name: prof.name, props: prof.props, addr: addr, conn: c, ver: v}
	c.onFull = func() { s.log.Warnf("%s: send queue overflowed, disconnecting", p.name) }
	c.trail.start()
	if !s.postFrom(event{kind: evJoin, p: p}) {
		return // the server has stopped
	}
	s.readPlay(p)
	s.postFrom(event{kind: evQuit, p: p})
}

func clientKnowsCore(data []byte, v *version) bool {
	r := newReader(data)
	n := int(r.varint())
	for i := 0; i < n && r.err == nil; i++ {
		ns, pack, ver := r.str(), r.str(), r.str()
		if ns == "minecraft" && pack == "core" && ver == v.name {
			return true
		}
	}
	return false
}

// readPlay reads play packets until the connection ends and hands them to the game loop.
func (s *Server) readPlay(p *Player) {
	c := p.conn
	v := p.ver
	acceptTeleportation := v.playServerID("minecraft:accept_teleportation")
	chatCommand := v.playServerID("minecraft:chat_command")
	chatCommandSigned := v.playServerID("minecraft:chat_command_signed")
	chatMessage := v.playServerID("minecraft:chat")
	keepAlive := v.playServerID("minecraft:keep_alive")
	movePos := v.playServerID("minecraft:move_player_pos")
	movePosRot := v.playServerID("minecraft:move_player_pos_rot")
	moveRot := v.playServerID("minecraft:move_player_rot")
	moveStatus := v.playServerID("minecraft:move_player_status_only")
	readers := v.playReaders()
	var limit packetLimiter
	for {
		id, data, err := c.readPacket()
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) && p.onlineFlag.Load() {
				s.log.Warnf("%s: read error: %v", p.name, err)
			}
			return
		}
		if !limit.allow(time.Now()) {
			s.log.Warnf("%s sent too many packets, disconnecting", p.name)
			c.kick(v.disconnectPacket(Text("Kicked for exceeding packet rate limit")))
			return
		}
		r := newReader(data)
		switch id {
		case acceptTeleportation:
			s.postFrom(event{kind: evTeleportConfirm, p: p, teleportID: r.varint()})
		case chatCommand, chatCommandSigned:
			if cmd := r.str(); r.err == nil {
				s.postFrom(event{kind: evCommand, p: p, text: cmd})
			}
		case chatMessage:
			if msg := r.str(); r.err == nil {
				s.postFrom(event{kind: evChat, p: p, text: msg})
			}
		case keepAlive:
			s.postFrom(event{kind: evKeepAlive, p: p, keepAlive: r.i64()})
		case movePos:
			x, y, z := r.f64(), r.f64(), r.f64()
			flags := r.u8()
			if r.err == nil {
				s.postFrom(event{kind: evMove, p: p, x: x, y: y, z: z, hasPos: true, onGround: flags&1 != 0})
			}
		case movePosRot:
			x, y, z := r.f64(), r.f64(), r.f64()
			yaw, pitch := r.f32(), r.f32()
			flags := r.u8()
			if r.err == nil {
				s.postFrom(event{kind: evMove, p: p, x: x, y: y, z: z, yaw: yaw, pitch: pitch, hasPos: true, hasRot: true, onGround: flags&1 != 0})
			}
		case moveRot:
			yaw, pitch := r.f32(), r.f32()
			flags := r.u8()
			if r.err == nil {
				s.postFrom(event{kind: evLook, p: p, yaw: yaw, pitch: pitch, hasRot: true, onGround: flags&1 != 0})
			}
		case moveStatus:
			flags := r.u8()
			if r.err == nil {
				s.postFrom(event{kind: evLook, p: p, onGround: flags&1 != 0})
			}
		default:
			if read := readers[id]; read != nil {
				read(s, p, r)
			}
		}
	}
}

// digStatus maps a player action status to a dig stage. 26.3 inserted "changed digging
// direction" after the start, so the ids of the later stages moved by one.
func digStatus(v *version, status int32) (DigStatus, bool) {
	if v.protocol >= 777 {
		switch status {
		case 0:
			return DigStarted, true
		case 2:
			return DigCancelled, true
		case 3:
			return DigFinished, true
		}
		return 0, false
	}
	if status >= 0 && status <= 2 {
		return DigStatus(status), true
	}
	return 0, false
}

func decodePosition(v int64) (x, y, z int) {
	return int(v >> 38), int((v << 52) >> 52), int((v << 26) >> 38)
}
