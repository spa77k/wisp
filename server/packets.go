package server

import (
	"encoding/json"
	"math"
	"math/bits"
)

// Packet builders for the play, configuration and login states. Each version builds the packet
// with the ids and fields it uses, looked up by packet name (see packets_gen.go).

func (v *version) playLoginPacket(eid int32, maxPlayers, viewDistance int, mode GameMode, online bool) []byte {
	return buildPacket(v.playID("minecraft:login"), func(w *writer) {
		w.i32(eid)
		w.bool(false) // hardcore
		w.varint(3)   // world names
		w.str("minecraft:overworld")
		w.str("minecraft:the_nether")
		w.str("minecraft:the_end")
		w.varint(int32(maxPlayers))
		w.varint(int32(viewDistance))
		w.varint(int32(viewDistance)) // simulation distance
		w.bool(false)                 // reduced debug info
		w.bool(true)                  // respawn screen
		w.bool(false)                 // limited crafting
		// spawn info
		w.varint(0) // dimension type (minecraft:overworld)
		w.str("minecraft:overworld")
		if v.protocol < 778 {
			w.i64(0) // hashed seed
		}
		w.i8(int8(mode))
		if v.protocol >= 777 {
			w.varint(0) // previous game mode: none (26.3 made it an optional varint)
		} else {
			w.u8(0xff) // previous game mode: none
		}
		if v.protocol < 778 {
			w.bool(false) // debug world
		}
		w.bool(false) // flat world
		w.bool(false) // death location
		w.varint(0)   // portal cooldown
		w.varint(63)  // sea level
		w.bool(online)
		w.bool(false) // enforces secure chat
	})
}

func (v *version) spawnPositionPacket(l Location) []byte {
	return buildPacket(v.playID("minecraft:set_default_spawn_position"), func(w *writer) {
		w.str("minecraft:overworld")
		w.position(int(math.Floor(l.X)), int(math.Floor(l.Y)), int(math.Floor(l.Z)))
		w.f32(l.Yaw)
		w.f32(l.Pitch)
	})
}

func (v *version) updateViewPositionPacket(cx, cz int32) []byte {
	return buildPacket(v.playID("minecraft:set_chunk_cache_center"), func(w *writer) {
		w.varint(cx)
		w.varint(cz)
	})
}

func (v *version) unloadChunkPacket(cx, cz int32) []byte {
	return buildPacket(v.playID("minecraft:forget_level_chunk"), func(w *writer) {
		w.i32(cz)
		w.i32(cx)
	})
}

// levelChunksLoadStartPacket tells the client that the chunks around it are on their way. The
// client stays on the "Loading terrain" screen after a login or respawn until it gets this.
func (v *version) levelChunksLoadStartPacket() []byte {
	return buildPacket(v.playID("minecraft:game_event"), func(w *writer) {
		w.u8(13) // event: level chunks load start
		w.f32(0)
	})
}

func (v *version) chunkBatchStartPacket() []byte {
	return buildPacket(v.playID("minecraft:chunk_batch_start"), func(*writer) {})
}

func (v *version) chunkBatchFinishedPacket(n int32) []byte {
	return buildPacket(v.playID("minecraft:chunk_batch_finished"), func(w *writer) { w.varint(n) })
}

func (v *version) healthPacket() []byte {
	return buildPacket(v.playID("minecraft:set_health"), func(w *writer) {
		w.f32(20)
		w.varint(20)
		w.f32(5)
	})
}

func (v *version) gameModeChangePacket(m GameMode) []byte {
	return buildPacket(v.playID("minecraft:game_event"), func(w *writer) {
		w.u8(3) // event: change game mode
		w.f32(float32(m))
	})
}

func (v *version) positionPacket(teleportID int32, l Location) []byte {
	return buildPacket(v.playID("minecraft:player_position"), func(w *writer) {
		w.varint(teleportID)
		w.f64(l.X)
		w.f64(l.Y)
		w.f64(l.Z)
		w.f64(0)
		w.f64(0)
		w.f64(0)
		w.f32(l.Yaw)
		w.f32(l.Pitch)
		w.i32(0) // flags: all absolute
	})
}

func (v *version) keepAlivePacket(id int64) []byte {
	return buildPacket(v.playID("minecraft:keep_alive"), func(w *writer) { w.i64(id) })
}

func (v *version) disconnectPacket(reason Component) []byte {
	return buildPacket(v.playID("minecraft:disconnect"), func(w *writer) { w.component(reason) })
}

func (v *version) systemChatPacket(msg Component, actionBar bool) []byte {
	return buildPacket(v.playID("minecraft:system_chat"), func(w *writer) {
		w.component(msg)
		w.bool(actionBar)
	})
}

func (v *version) blockChangePacket(x, y, z int, state BlockState) []byte {
	return buildPacket(v.playID("minecraft:block_update"), func(w *writer) {
		w.position(x, y, z)
		w.varint(int32(v.block(state)))
	})
}

// sectionBlocksPacket is Section Blocks Update: the section position as a long (x and z 22
// bits, y 20 bits), the count, then per block a varlong of state << 12 | x << 8 | z << 4 | y.
// Its layout is the same in 26.2, 26.3 and 26.4.
// The n blocks sent are the bits of changed (index y<<8 | z<<4 | x), as they are in sec.
func (v *version) sectionBlocksPacket(k sectionKey, changed *[64]uint64, n int, sec *section) []byte {
	return buildPacket(v.playID("minecraft:section_blocks_update"), func(w *writer) {
		w.i64(int64(uint64(uint32(k.x))&0x3fffff<<42 | uint64(uint32(k.z))&0x3fffff<<20 | uint64(uint32(k.y))&0xfffff))
		w.varint(int32(n))
		for j, word := range changed {
			for ; word != 0; word &= word - 1 {
				i := j<<6 | bits.TrailingZeros64(word)
				rel := int64((i&15)<<8 | (i>>4&15)<<4 | i>>8)
				w.varlong(int64(v.block(sec.at(i)))<<12 | rel)
			}
		}
	})
}

func (v *version) ackDigPacket(seq int32) []byte {
	return buildPacket(v.playID("minecraft:block_changed_ack"), func(w *writer) { w.varint(seq) })
}

const (
	infoAddPlayer         = 0x01
	infoUpdateGameMode    = 0x04
	infoUpdateListed      = 0x08
	infoUpdateLatency     = 0x10
	infoUpdateDisplayName = 0x20
)

func (v *version) playerInfoPacket(ps []*Player) []byte {
	actions := byte(infoAddPlayer | infoUpdateGameMode | infoUpdateListed | infoUpdateLatency)
	named := false
	for _, p := range ps {
		if len(p.listName) > 0 {
			named = true
			break
		}
	}
	if named {
		actions |= infoUpdateDisplayName
	}
	return buildPacket(v.playID("minecraft:player_info_update"), func(w *writer) {
		w.u8(actions)
		w.varint(int32(len(ps)))
		for _, p := range ps {
			w.uuid(p.uuid)
			w.str(p.name)
			writeProperties(w, p.props)
			w.varint(int32(p.mode))
			w.bool(true) // listed
			w.varint(p.ping)
			if named {
				writeListName(w, p)
			}
		}
	})
}

func (v *version) playerInfoGameModePacket(p *Player) []byte {
	return buildPacket(v.playID("minecraft:player_info_update"), func(w *writer) {
		w.u8(infoUpdateGameMode)
		w.varint(1)
		w.uuid(p.uuid)
		w.varint(int32(p.mode))
	})
}

func (v *version) playerInfoLatencyPacket(ps []*Player) []byte {
	return buildPacket(v.playID("minecraft:player_info_update"), func(w *writer) {
		w.u8(infoUpdateLatency)
		w.varint(int32(len(ps)))
		for _, p := range ps {
			w.uuid(p.uuid)
			w.varint(p.ping)
		}
	})
}

func (v *version) playerRemovePacket(u UUID) []byte {
	return buildPacket(v.playID("minecraft:player_info_remove"), func(w *writer) {
		w.varint(1)
		w.uuid(u)
	})
}

func (v *version) spawnEntityPacket(p *Player) []byte {
	return buildPacket(v.playID("minecraft:add_entity"), func(w *writer) {
		w.varint(p.eid)
		w.uuid(p.uuid)
		w.varint(v.playerType)
		w.f64(p.x)
		w.f64(p.y)
		w.f64(p.z)
		w.u8(0) // velocity (zero is one byte)
		w.i8(angle8(p.pitch))
		w.i8(angle8(p.yaw))
		w.i8(angle8(p.yaw))
		w.varint(0) // object data
	})
}

func (v *version) entityDestroyPacket(eids ...int32) []byte {
	return buildPacket(v.playID("minecraft:remove_entities"), func(w *writer) {
		w.varint(int32(len(eids)))
		for _, e := range eids {
			w.varint(e)
		}
	})
}

func (v *version) relMovePacket(p *Player, dx, dy, dz int16) []byte {
	return buildPacket(v.playID("minecraft:move_entity_pos"), func(w *writer) {
		w.varint(p.eid)
		if v.protocol >= 777 {
			props := int32(0) // on ground false, no steps
			w.varint(props)
			w.i16(dx)
			w.i16(dy)
			w.i16(dz)
		} else {
			w.i16(dx)
			w.i16(dy)
			w.i16(dz)
			w.bool(false) // on ground
		}
	})
}

// relMoveRotPacket is Move Entity Position and Rotation for a player.
func (v *version) relMoveRotPacket(p *Player, dx, dy, dz int16) []byte {
	return buildPacket(v.playID("minecraft:move_entity_pos_rot"), func(w *writer) {
		w.varint(p.eid)
		if v.protocol >= 777 {
			w.varint(0) // on ground false, no steps
		}
		w.i16(dx)
		w.i16(dy)
		w.i16(dz)
		w.i8(angle8(p.yaw))
		w.i8(angle8(p.pitch))
		if v.protocol < 777 {
			w.bool(false) // on ground
		}
	})
}

func (v *version) entityLookPacket(p *Player) []byte {
	return buildPacket(v.playID("minecraft:move_entity_rot"), func(w *writer) {
		w.varint(p.eid)
		if v.protocol >= 777 {
			w.bool(false) // on ground
			w.i8(angle8(p.yaw))
			w.i8(angle8(p.pitch))
		} else {
			w.i8(angle8(p.yaw))
			w.i8(angle8(p.pitch))
			w.bool(false) // on ground
		}
	})
}

func (v *version) headRotationPacket(p *Player) []byte {
	return buildPacket(v.playID("minecraft:rotate_head"), func(w *writer) {
		w.varint(p.eid)
		w.i8(angle8(p.yaw))
	})
}

// Sync the observer's relative movement base as well as the rendered position.
func (v *version) playerPositionSyncPacket(p *Player) []byte {
	return v.positionSyncPacket(p.eid, p.x, p.y, p.z, p.yaw, p.pitch)
}

// positionSyncPacket is Entity Position Sync: unlike Teleport Entity, it also moves the base
// the observer adds the next relative movements to.
func (v *version) positionSyncPacket(eid int32, x, y, z float64, yaw, pitch float32) []byte {
	return buildPacket(v.playID("minecraft:entity_position_sync"), func(w *writer) {
		w.varint(eid)
		if v.protocol >= 777 {
			w.varint(0) // linear PositionPath
		}
		w.f64(x)
		w.f64(y)
		w.f64(z)
		if v.protocol < 777 {
			w.f64(0) // PositionMoveRotation velocity
			w.f64(0)
			w.f64(0)
		}
		w.f32(yaw)
		w.f32(pitch)
		if v.protocol >= 778 {
			w.f32(yaw) // head rotation
		}
		w.bool(false) // on ground
	})
}

// declareCommandsPacket sends the command tree: each name takes an optional greedy string,
// so the client recognizes the commands and sends them as typed.
func (v *version) declareCommandsPacket(names []string) []byte {
	const (
		nodeRoot     = 0
		nodeLiteral  = 1
		nodeArgument = 2
		executable   = 0x04
	)
	parser := int32(5) // brigadier:string
	if v.protocol >= 778 {
		parser = 20 // minecraft:greedy_string
	}
	return buildPacket(v.playID("minecraft:commands"), func(w *writer) {
		w.varint(int32(1 + 2*len(names)))
		w.u8(nodeRoot)
		w.varint(int32(len(names)))
		for i := range names {
			w.varint(int32(1 + 2*i))
		}
		for i, n := range names {
			w.u8(nodeLiteral | executable)
			w.varint(1)
			w.varint(int32(2 + 2*i))
			w.str(n)

			w.u8(nodeArgument | executable)
			w.varint(0)
			w.str("args")
			w.varint(parser)
			if v.protocol < 778 {
				w.varint(2) // brigadier:string: greedy
			}
		}
		w.varint(0) // root index
	})
}

// ---- configuration ----

func (v *version) knownPacksRequest() []byte {
	return buildPacket(v.configID("minecraft:select_known_packs"), func(w *writer) {
		w.varint(1)
		w.str("minecraft")
		w.str("core")
		w.str(v.name)
	})
}

func (v *version) featureFlagsPacket() []byte {
	return buildPacket(v.configID("minecraft:update_enabled_features"), func(w *writer) {
		w.varint(1)
		w.str("minecraft:vanilla")
	})
}

func (v *version) finishConfigurationPacket() []byte {
	return buildPacket(v.configID("minecraft:finish_configuration"), func(*writer) {})
}

// ---- login ----

func (v *version) loginDisconnect(reason Component) []byte {
	j, _ := json.Marshal(reason)
	return buildPacket(v.loginID("minecraft:login_disconnect"), func(w *writer) { w.str(string(j)) })
}

func (v *version) loginSuccessPacket(prof *profile, options byte) []byte {
	return buildPacket(v.loginID("minecraft:login_finished"), func(w *writer) {
		w.uuid(prof.uuid)
		w.str(prof.name)
		writeProperties(w, prof.props)
		w.b = append(w.b, make([]byte, 16)...) // session id (telemetry only)
		if v.protocol >= 778 {
			w.u8(options)
		}
	})
}

// writeProperties writes GameProfile properties (such as the skin).
func writeProperties(w *writer, props []property) {
	w.varint(int32(len(props)))
	for _, p := range props {
		w.str(p.Name)
		w.str(p.Value)
		w.bool(p.Signature != nil)
		if p.Signature != nil {
			w.str(*p.Signature)
		}
	}
}
