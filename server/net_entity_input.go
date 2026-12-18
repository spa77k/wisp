package server

import "math"

// Serverbound entity packets: attack (left click on an entity) and interact (right click).
//
// 26.2, 26.3 and 26.4 all send attack and interact as separate packets: interact carries the
// hand, the position that was clicked and whether the player was sneaking, attack only the
// entity id.

// reach is how far a player can hit or use an entity: vanilla's 3 block interaction range and
// the 3 blocks the server allows on top (ServerGamePacketListenerImpl's isWithinRange buffer)
// for the client's position being a little ahead or behind.
const (
	reach       = 3.0
	reachMargin = 3.0
)

func init() {
	onPlay("minecraft:attack", func(s *Server, p *Player, r *reader) {
		id := r.varint()
		if r.err != nil {
			return
		}
		s.postFrom(event{kind: evFunc, fn: func() { s.attackEntity(p, id) }})
	})
	onPlay("minecraft:interact", func(s *Server, p *Player, r *reader) {
		id := r.varint()
		hand := r.varint()
		if r.err != nil {
			return
		}
		h := MainHand
		if hand == 1 {
			h = OffHand
		}
		s.postFrom(event{kind: evFunc, fn: func() { s.interactEntity(p, id, h) }})
	})
}

// entityTarget returns the entity or player with an id that the player can reach, or nil.
func (s *Server) entityTarget(p *Player, id int32) (*Entity, *Player) {
	if e := s.world.entities[id]; e != nil && !e.removed {
		if !e.VisibleTo(p) || !canReach(p, e.BoundingBox()) {
			return nil, nil
		}
		return e, nil
	}
	if other := s.players[id]; other != nil && other != p {
		if other.dead || other.mode == Spectator || !p.CanSee(other) || !canReach(p, other.BoundingBox()) {
			return nil, nil
		}
		return nil, other
	}
	return nil, nil
}

// canReach reports whether a box is within reach of the player's eyes.
func canReach(p *Player, b Box) bool {
	eye := p.EyeLocation()
	dx := math.Max(math.Max(b.MinX-eye.X, eye.X-b.MaxX), 0)
	dy := math.Max(math.Max(b.MinY-eye.Y, eye.Y-b.MaxY), 0)
	dz := math.Max(math.Max(b.MinZ-eye.Z, eye.Z-b.MaxZ), 0)
	const r = reach + reachMargin
	return dx*dx+dy*dy+dz*dz <= r*r
}

// attackEntity handles a left click on an entity or player.
func (s *Server) attackEntity(p *Player, id int32) {
	if !p.online || p.dead {
		return
	}
	e, other := s.entityTarget(p, id)
	switch {
	case other != nil:
		s.fireAttack(p, other)
	case e != nil:
		if e.kind == KindItem {
			return // as in vanilla, items cannot be attacked
		}
		s.fireAttackEntity(p, e)
	}
}

// interactEntity handles a right click on an entity or player.
func (s *Server) interactEntity(p *Player, id int32, hand Hand) {
	if !p.online || p.dead {
		return
	}
	e, other := s.entityTarget(p, id)
	if e == nil && other == nil {
		return
	}
	s.fireInteractEntity(p, e, other, hand)
}
