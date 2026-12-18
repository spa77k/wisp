package server

import "math"

// World features beyond blocks: sounds and particles for nearby players, explosions, signs,
// time, and entity bookkeeping.

type blockPos struct{ x, y, z int }

// Sign is the text of a sign block. The block itself is set with SetBlock (e.g. "oak_sign").
type Sign struct {
	Front, Back [4]Component
	Color       string // dye color of the text, "" for black
	Glowing     bool
	Waxed       bool // players cannot edit
}

// SetSign sets the text of the sign block at a position. The block must already be a sign;
// call it after SetBlock. Setting the block again removes the text.
func (w *World) SetSign(x, y, z int, sign Sign) {
	sg := sign
	w.signs[blockPos{x, y, z}] = &sg
	// the chunk carries its block entities, so the cached packets are now stale
	w.dropPackets(chunkPos{floorDiv16(x), floorDiv16(z)})
	w.sendBlockEntity(x, y, z)
}

// SendBlockChange shows one player a different block at a position without changing the
// world. The client keeps it until the block changes or its chunk is sent again.
func (p *Player) SendBlockChange(x, y, z int, b BlockState) { p.sendBlockChange(x, y, z, b) }

// SignAt returns the text of a sign, or nil.
func (w *World) SignAt(x, y, z int) *Sign { return w.signs[blockPos{x, y, z}] }

// soundRange is how far away (in blocks) players hear sounds played with World.PlaySound.
const soundRange = 32

// PlaySound plays a sound to every player within range of a position.
func (w *World) PlaySound(name, category string, x, y, z float64, volume, pitch float32) {
	r := soundRange * math.Max(1, float64(volume))
	short := trimNamespace(name)
	var pv perVersion
	for _, p := range w.s.players {
		if distSq(p.x, p.y, p.z, x, y, z) <= r*r {
			p.recordSound(short)
			pv.send(p, func(v *version) []byte { return v.soundPacket(short, category, x, y, z, volume, pitch) })
		}
	}
}

// SpawnParticle shows particles to every player within 64 blocks (or everyone if Force).
func (w *World) SpawnParticle(pt Particle) {
	var pv perVersion
	for _, p := range w.s.players {
		if pt.Force || distSq(p.x, p.y, p.z, pt.X, pt.Y, pt.Z) <= 64*64 {
			pv.send(p, func(v *version) []byte { return v.particlePacket(pt) })
		}
	}
}

// Explosion shows an explosion (particles and sound) at a position to nearby players and
// pushes each listed player by the given velocity. It changes no blocks and deals no damage:
// modules remove blocks with SetBlock and damage players themselves.
func (w *World) Explosion(x, y, z float64, radius float32, push map[*Player][3]float64) {
	for _, p := range w.s.players {
		if distSq(p.x, p.y, p.z, x, y, z) <= 64*64 {
			v := push[p]
			p.sendExplosion(x, y, z, radius, v)
		}
	}
}

// PlayersNear returns the players within radius of a position.
func (w *World) PlayersNear(x, y, z, radius float64) []*Player {
	var out []*Player
	for _, p := range w.s.players {
		if distSq(p.x, p.y, p.z, x, y, z) <= radius*radius {
			out = append(out, p)
		}
	}
	return out
}

// EntitiesNear returns the entities within radius of a position.
func (w *World) EntitiesNear(x, y, z, radius float64) []*Entity {
	var out []*Entity
	for _, e := range w.entities {
		if distSq(e.x, e.y, e.z, x, y, z) <= radius*radius {
			out = append(out, e)
		}
	}
	return out
}

// SetTime sets the world's time of day and sends it to everyone online (see Player.SetTime).
func (w *World) SetTime(timeOfDay int64, advance bool) {
	w.timeOfDay = timeOfDay
	w.timeAdvance = advance
	for _, p := range w.s.players {
		p.SetTime(timeOfDay, advance)
	}
}

// Time returns the world's time of day and whether it advances, as set by SetTime.
func (w *World) Time() (timeOfDay int64, advance bool) {
	return w.timeOfDay, w.timeAdvance
}

// RayTraceBlock follows a ray (origin, unit direction) through the world and returns the first
// non-air block within maxDist, the face it entered through (0 down, 1 up, 2 north, 3 south,
// 4 west, 5 east) and the distance.
func (w *World) RayTraceBlock(ox, oy, oz, dx, dy, dz, maxDist float64) (x, y, z int, face int8, dist float64, ok bool) {
	for _, v := range [...]float64{ox, oy, oz, dx, dy, dz, maxDist} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, 0, 0, -1, 0, false
		}
	}
	if maxDist < 0 {
		return 0, 0, 0, -1, 0, false
	}
	x, y, z = int(math.Floor(ox)), int(math.Floor(oy)), int(math.Floor(oz))
	step := func(d float64) int {
		if d > 0 {
			return 1
		}
		if d < 0 {
			return -1
		}
		return 0
	}
	sx, sy, sz := step(dx), step(dy), step(dz)
	next := func(o, d float64, c int) float64 {
		if d == 0 {
			return math.Inf(1)
		}
		b := float64(c)
		if d > 0 {
			b++
		}
		return (b - o) / d
	}
	delta := func(d float64) float64 {
		if d == 0 {
			return math.Inf(1)
		}
		return math.Abs(1 / d)
	}
	tx, ty, tz := next(ox, dx, x), next(oy, dy, y), next(oz, dz, z)
	ddx, ddy, ddz := delta(dx), delta(dy), delta(dz)
	t := 0.0
	face = -1
	for t <= maxDist {
		if w.Block(x, y, z) != Air {
			return x, y, z, face, t, true
		}
		switch {
		case tx < ty && tx < tz:
			x += sx
			t = tx
			tx += ddx
			face = 4
			if sx < 0 {
				face = 5
			}
		case ty < tz:
			y += sy
			t = ty
			ty += ddy
			face = 0
			if sy < 0 {
				face = 1
			}
		default:
			z += sz
			t = tz
			tz += ddz
			face = 2
			if sz < 0 {
				face = 3
			}
		}
	}
	return 0, 0, 0, -1, 0, false
}

func distSq(ax, ay, az, bx, by, bz float64) float64 {
	dx, dy, dz := ax-bx, ay-by, az-bz
	return dx*dx + dy*dy + dz*dz
}

func (w *World) addEntity(e *Entity) {
	w.entities[e.eid] = e
	e.refreshViewers()
}

func (w *World) removeEntity(e *Entity) {
	delete(w.entities, e.eid)
	w.hideEntity(e)
}
