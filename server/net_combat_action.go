package server

import (
	"math"
	"strings"
)

// The client's actions: using and releasing items, placing blocks, dropping them, sneaking,
// sprinting, flying, asking to respawn and swinging. The readers only decode; everything else
// runs on the game loop.

func init() {
	onPlay("minecraft:use_item", readUseItem)
	onPlay("minecraft:use_item_on", readUseItemOn)
	onPlay("minecraft:player_action", readPlayerAction)
	onPlay("minecraft:player_input", readPlayerInput)
	onPlay("minecraft:player_command", readPlayerCommand)
	onPlay("minecraft:player_abilities", readClientAbilities)
	onPlay("minecraft:client_command", readClientCommand)
	onPlay("minecraft:swing", readSwing) // 26.2
	onPlay("minecraft:punch", readPunch) // 26.3 and later: no fields
}

// readHand reads the hand of an action: 1 is the off hand, anything else the main hand.
func readHand(r *reader) Hand {
	if r.varint() == 1 {
		return OffHand
	}
	return MainHand
}

// handSlot is the inventory slot of the hand an action was made with.
func (p *Player) handSlot(hand Hand) int {
	if hand == OffHand {
		return SlotOffhand
	}
	return p.inv.held
}

// readUseItem reads the right click in the air: hand, sequence, and where the player looked.
func readUseItem(s *Server, p *Player, r *reader) {
	hand := readHand(r)
	r.varint() // sequence
	r.f32()    // yaw
	r.f32()    // pitch
	if r.err != nil {
		return
	}
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online {
			return
		}
		s.fireUseItem(p, hand)
		// a bow, a shield or food keeps being used until the button is released
		p.startUsing(hand)
	}})
}

// readUseItemOn reads the right click on a block: hand, block position, face, where on the face
// the player clicked, and the sequence the client wants acknowledged.
func readUseItemOn(s *Server, p *Player, r *reader) {
	hand := readHand(r)
	x, y, z := decodePosition(r.i64())
	face := r.varint()
	_, cy, _ := r.f32(), r.f32(), r.f32()
	r.bool() // inside a block
	border := r.bool()
	seq := r.varint()
	if r.err != nil {
		return
	}
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online {
			return
		}
		// a face that does not exist clicks nothing, but the client still waits for the answer
		if face >= 0 && face <= 5 {
			s.fireInteractBlock(p, x, y, z, int8(face), hand)
			s.placeBlock(p, hand, x, y, z, int8(face), float64(cy), border)
		}
		p.conn.send(p.ver.ackDigPacket(seq))
	}})
}

// readPlayerAction reads digging and the other actions the packet carries. 26.3 inserted the
// changing of the digging direction and 26.4 a cancel use item, so later ids moved.
func readPlayerAction(s *Server, p *Player, r *reader) {
	status := r.varint()
	x, y, z := decodePosition(r.i64())
	face := r.i8()
	seq := r.varint()
	if r.err != nil {
		return
	}
	if dig, ok := digStatus(p.ver, status); ok {
		s.postFrom(event{kind: evDig, p: p, seq: seq, dig: Dig{X: x, Y: y, Z: z, Status: dig, Face: face}})
		return
	}
	if act, ok := actionStatus(p.ver, status); ok {
		s.postFrom(event{kind: evFunc, fn: func() {
			if !p.online {
				return
			}
			s.playerAction(p, act)
		}})
	}
}

// actionKind is a player action that is not digging.
type actionKind int

const (
	actionRelease actionKind = iota
	actionDropAll
	actionDrop
	actionSwapHands
)

// actionStatus maps the status of a player action that is not digging. 26.2: drop all 3, drop 4,
// release 5, swap 6; 26.3 shifted them by one; 26.4 added cancel use item, which also ends use.
func actionStatus(v *version, status int32) (actionKind, bool) {
	var dropAll, drop, release, swap int32
	switch {
	case v.protocol >= 778:
		dropAll, drop, release, swap = 4, 5, 6, 8
	case v.protocol >= 777:
		dropAll, drop, release, swap = 4, 5, 6, 7
	default:
		dropAll, drop, release, swap = 3, 4, 5, 6
	}
	switch status {
	case dropAll:
		return actionDropAll, true
	case drop:
		return actionDrop, true
	case release:
		return actionRelease, true
	case swap:
		return actionSwapHands, true
	}
	if v.protocol >= 778 && status == 7 { // cancel use item
		return actionRelease, true
	}
	return 0, false
}

func (s *Server) playerAction(p *Player, act actionKind) {
	switch act {
	case actionRelease:
		if p.usingSince != 0 {
			s.fireReleaseItem(p)
		}
	case actionDropAll:
		s.fireDrop(p, true)
	case actionDrop:
		s.fireDrop(p, false)
	case actionSwapHands:
		s.fireSwapHands(p)
	}
}

// readPlayerInput reads the keys the player holds: sneak and sprint are the ones the server
// shows to the others.
func readPlayerInput(s *Server, p *Player, r *reader) {
	flags := r.u8()
	if r.err != nil {
		return
	}
	const shift, sprint = 1 << 5, 1 << 6
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online {
			return
		}
		s.fireSneak(p, flags&shift != 0)
		s.fireSprint(p, flags&sprint != 0)
	}})
}

// readPlayerCommand reads the sprint start and stop (and the other entity actions, which this
// server has nothing to do for). Sneaking arrives in player_input since 26.2.
func readPlayerCommand(s *Server, p *Player, r *reader) {
	r.varint() // entity id
	action := r.varint()
	r.varint() // horse jump boost
	if r.err != nil {
		return
	}
	if action != 1 && action != 2 { // 1 start sprinting, 2 stop sprinting
		return
	}
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online {
			return
		}
		s.fireSprint(p, action == 1)
	}})
}

// readClientAbilities reads a double jump: the client asks to fly (or to stop) with the flying
// flag. The server decides whether it may.
func readClientAbilities(s *Server, p *Player, r *reader) {
	flags := r.u8()
	if r.err != nil {
		return
	}
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online {
			return
		}
		s.fireFly(p, flags&0x02 != 0)
	}})
}

// readClientCommand reads the respawn request from the death screen.
func readClientCommand(s *Server, p *Player, r *reader) {
	action := r.varint()
	if r.err != nil || action != 0 { // 0 perform respawn
		return
	}
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online || !p.dead {
			return
		}
		s.fireRespawnRequest(p)
	}})
}

// readSwing reads the arm swing of 26.2, which names the hand.
func readSwing(s *Server, p *Player, r *reader) {
	hand := readHand(r)
	if r.err != nil {
		return
	}
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online {
			return
		}
		s.fireSwing(p, hand)
	}})
}

// readPunch reads the arm swing of 26.3 and later, which has no fields. The client always
// swings its main hand.
func readPunch(s *Server, p *Player, r *reader) {
	s.postFrom(event{kind: evFunc, fn: func() {
		if !p.online {
			return
		}
		s.fireSwing(p, MainHand)
	}})
}

// ---- placing blocks ----

// placeBlock puts the block in the player's hand next to the clicked block or into it when it is
// replaceable. A refusal (by the handlers, or because the place is taken) is undone on the
// client, which has already shown the block.
func (s *Server) placeBlock(p *Player, hand Hand, x, y, z int, face int8, cursorY float64, border bool) {
	if border || face < 0 || face > 5 {
		return
	}
	item := p.inv.Item(p.handSlot(hand))
	if item.IsEmpty() {
		return
	}
	block, ok := Block(item.Type.Name())
	if !ok || block == Air {
		return
	}
	w := s.world
	clicked := w.Block(x, y, z)
	tx, ty, tz := x, y, z
	if !replaceableBlock(clicked) {
		tx, ty, tz = x+faceDX[face], y+faceDY[face], z+faceDZ[face]
	}
	current := w.Block(tx, ty, tz)
	refuse := func() {
		// the client predicted the placement: show it the real blocks again
		p.conn.send(p.ver.blockChangePacket(x, y, z, clicked))
		if tx != x || ty != y || tz != z {
			p.conn.send(p.ver.blockChangePacket(tx, ty, tz, current))
		}
	}
	if ty < worldMinY || ty >= worldMinY+worldHeight || !replaceableBlock(current) || s.blockHitsPlayers(tx, ty, tz) {
		refuse()
		return
	}
	if !s.firePlace(p, tx, ty, tz, placeState(block, face, p.yaw, cursorY), hand) {
		refuse()
	}
}

// blockHitsPlayers reports whether a block at a position would stand in the box of a player
// who is alive and not a spectator: as in vanilla, a block cannot be placed inside a player.
func (s *Server) blockHitsPlayers(x, y, z int) bool {
	for _, o := range s.players {
		if o.online && !o.dead && o.mode != Spectator && blockHitsPlayer(x, y, z, o.BoundingBox()) {
			return true
		}
	}
	return false
}

// blockHitsPlayer reports whether a block at a position would stand in a box.
func blockHitsPlayer(x, y, z int, b Box) bool {
	block := Box{float64(x), float64(y), float64(z), float64(x) + 1, float64(y) + 1, float64(z) + 1}
	return block.Intersects(b)
}

var faceDX = [6]int{0, 0, 0, 0, -1, 1}
var faceDY = [6]int{-1, 1, 0, 0, 0, 0}
var faceDZ = [6]int{0, 0, -1, 1, 0, 0}

// replaceableBlocks are the blocks a placed block goes into instead of next to.
var replaceableBlocks = map[string]bool{
	"air": true, "cave_air": true, "void_air": true, "water": true, "lava": true,
	"seagrass": true, "tall_seagrass": true, "short_grass": true, "tall_grass": true,
	"fern": true, "large_fern": true, "dead_bush": true, "snow": true, "vine": true,
	"fire": true, "soul_fire": true, "light": true, "structure_void": true,
}

func replaceableBlock(b BlockState) bool {
	return b == Air || replaceableBlocks[b.Name()]
}

var faceNames = [6]string{"down", "up", "north", "south", "west", "east"}

var oppositeFacing = map[string]string{"north": "south", "south": "north", "east": "west", "west": "east"}

var horizontalFacings = [4]string{"south", "west", "north", "east"}

// horizontalFacing is the direction a yaw looks in, as a block property value. It is vanilla's
// Direction.fromYRot, so a yaw past ±180 (the client keeps adding up turns) works too.
func horizontalFacing(yaw float32) string {
	return horizontalFacings[int(math.Floor(float64(yaw)/90+0.5))&3]
}

// facesPlayerWay reports whether a block's facing is the way the player looks (stairs, doors,
// fence gates) instead of towards the player (furnaces, chests).
func facesPlayerWay(name string) bool {
	return strings.HasSuffix(name, "_stairs") || strings.HasSuffix(name, "_door") || strings.HasSuffix(name, "_fence_gate")
}

// placeState gives the placed block the turning the client would expect: logs along the clicked
// face, stairs and slabs top or bottom from where the player clicked, stairs, doors and fence
// gates the way the player looks, and the other blocks with a facing turned towards the player.
func placeState(b BlockState, face int8, yaw float32, cursorY float64) BlockState {
	if _, ok := b.Property("axis"); ok {
		axis := "y"
		switch face {
		case 2, 3:
			axis = "z"
		case 4, 5:
			axis = "x"
		}
		if s, ok := b.With("axis", axis); ok {
			b = s
		}
	}
	if _, ok := b.Property("facing"); ok {
		if _, up := b.With("facing", "up"); up {
			// points the way it is clicked (end rods, barrels)
			if s, ok := b.With("facing", faceNames[face]); ok {
				b = s
			}
		} else {
			facing := horizontalFacing(yaw)
			if !facesPlayerWay(b.Name()) {
				facing = oppositeFacing[facing]
			}
			if s, ok := b.With("facing", facing); ok {
				b = s
			}
		}
	}
	// the underside of a block takes the top half, as does the upper half of a side
	top := face == 0 || (face >= 2 && cursorY > 0.5)
	if _, ok := b.Property("half"); ok {
		if top {
			b, _ = b.With("half", "top")
		} else {
			b, _ = b.With("half", "bottom")
		}
	}
	if _, ok := b.Property("type"); ok {
		if top {
			b, _ = b.With("type", "top")
		} else {
			b, _ = b.With("type", "bottom")
		}
	}
	return b
}
