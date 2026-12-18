package server

import "math"

// Entity physics and hits: gravity and drag per entity type (the vanilla values), block
// collision, item pickup, projectile hits and the TNT fuse.
//
// The server does not run vanilla movement exactly; an entity moves in a straight line each
// tick, stops at blocks and loses speed by the vanilla gravity and drag factors.

// entityPhysicsOf returns the gravity (blocks per tick squared), the air drag and the ground
// friction multiplier of an entity type.
func entityPhysicsOf(k EntityKind) (gravity, drag, friction float64) {
	switch k {
	case KindItem, KindFallingBlock, KindTNT:
		return 0.04, 0.98, 0.6 // ItemEntity, FallingBlockEntity, PrimedTnt
	case KindArrow:
		return 0.05, 0.99, 0.6 // AbstractArrow
	case KindSnowball, KindEgg, KindEnderPearl:
		return 0.03, 0.99, 0.6 // ThrowableProjectile
	case KindFireball, KindSmallFireball, KindWindCharge:
		return 0, 0.95, 0 // AbstractHurtingProjectile
	case KindFirework:
		return 0, 0, 0 // FireworkRocketEntity accelerates instead
	case KindArmorStand, KindVillager:
		return 0.08, 0.98, 0.6 // LivingEntity (the gravity attribute)
	}
	return 0, 0, 0
}

// accelerationOf is how much a projectile speeds up along its flight each tick: 0.1 for the
// fireballs (AbstractHurtingProjectile.INITAL_ACCELERATION_POWER).
func accelerationOf(k EntityKind) float64 {
	switch k {
	case KindFireball, KindSmallFireball:
		return 0.1
	}
	return 0
}

// projectileKind reports whether the entity flies and reports hits.
func projectileKind(k EntityKind) bool {
	switch k {
	case KindArrow, KindSnowball, KindEgg, KindFireball, KindSmallFireball, KindWindCharge, KindEnderPearl:
		return true
	}
	return false
}

// stepPhysics moves one entity for a tick and handles what it runs into.
func (w *World) stepPhysics(e *Entity) {
	switch e.kind {
	case KindFirework:
		w.stepFirework(e)
		return
	case KindTNT:
		if e.fuse > 0 {
			e.fuse--
		}
		if e.fuse <= 0 {
			w.explodeTNT(e)
			return
		}
	}

	gravity, drag, friction := entityPhysicsOf(e.kind)
	if e.noGravity {
		gravity = 0
	}
	e.vy -= gravity

	if projectileKind(e.kind) {
		w.stepProjectile(e)
		return
	}

	hit := w.moveEntity(e, e.vx, e.vy, e.vz)
	if hit.y {
		e.vy = 0
	}
	if hit.x {
		e.vx = 0
	}
	if hit.z {
		e.vz = 0
	}
	if hit.ground {
		e.onGround = true
	} else if e.vy != 0 {
		e.onGround = false
	}

	// The order is vanilla's: gravity, move, then drag (and the block friction under the
	// entity while it stands on the ground).
	e.vx *= drag
	e.vy *= drag
	e.vz *= drag
	if e.onGround {
		switch e.kind {
		case KindTNT: // PrimedTnt slides and bounces instead
			e.vx *= 0.7
			e.vz *= 0.7
			e.vy *= -0.5
		case KindItem, KindFallingBlock, KindArmorStand, KindVillager:
			e.vx *= friction
			e.vz *= friction
		}
	}

	if e.kind == KindItem {
		w.pickupNear(e)
	}
	if e.y < worldMinY-32 {
		e.Remove() // fell out of the world
		return
	}
	if !e.removed && (e.x != e.lastX || e.y != e.lastY || e.z != e.lastZ) {
		e.sendMoved(false)
	}
}

// stepFirework flies like a rocket: it speeds up sideways and rises 0.04 a tick, and explodes
// when its life runs out.
func (w *World) stepFirework(e *Entity) {
	e.vx = limitVelocity(e.vx * 1.15)
	e.vz = limitVelocity(e.vz * 1.15)
	e.vy = limitVelocity(e.vy + 0.04)
	hit := w.moveEntity(e, e.vx, e.vy, e.vz)
	if hit.x || hit.z {
		e.vx, e.vz = 0, 0
	}
	if e.x != e.lastX || e.y != e.lastY || e.z != e.lastZ {
		e.sendMoved(true)
	}
	if e.life > 0 {
		e.life--
	}
	if e.life <= 0 {
		w.explodeFirework(e)
	}
}

// explodeFirework shows the explosion (the client draws it from the item's fireworks) and
// removes the rocket.
func (w *World) explodeFirework(e *Entity) {
	e.sendToSeen(func(v *version) []byte { return v.entityEventPacket(e.eid, 17) })
	e.Remove()
}

// TNTExplosionHandler receives a primed TNT explosion before its visual effect.
type TNTExplosionHandler interface {
	OnTNTExplosion(x, y, z, radius float64)
}

// explodeTNT blows up a primed TNT with the vanilla radius and pushes nearby players. The
// handlers, the effect and the push all use the middle of the TNT as the centre.
func (w *World) explodeTNT(e *Entity) {
	const radius = 4.0
	cx, cy, cz := e.x, e.y+e.size()/2, e.z
	push := map[*Player][3]float64{}
	for _, p := range w.s.players {
		if p.dead || p.mode == Spectator {
			continue
		}
		d := math.Sqrt(distSq(p.x, p.y, p.z, cx, cy, cz))
		if d > radius {
			continue
		}
		// the strength vanilla gives a player (1 - distance/radius), in blocks per tick
		f := (1 - d/radius) * 0.5
		if d < 1e-4 {
			push[p] = [3]float64{0, f, 0}
			continue
		}
		push[p] = [3]float64{(p.x - cx) / d * f, (p.y - cy) / d * f, (p.z - cz) / d * f}
	}
	for _, mod := range w.s.modules {
		if h, ok := mod.(TNTExplosionHandler); ok {
			h.OnTNTExplosion(cx, cy, cz, radius)
		}
	}
	w.Explosion(cx, cy, cz, radius, push)
	e.Remove()
}

// size returns the entity's height (0 for a marker or an unknown kind).
func (e *Entity) size() float64 {
	_, h := entitySize(e.kind, e.small, e.marker)
	return h
}

// moveResult says which axes the entity was stopped on.
type moveResult struct {
	x, y, z bool
	ground  bool
}

// maxMoveSteps bounds the collision steps of one move (0.45 blocks each).
const maxMoveSteps = 64

// moveEntity moves the entity by a delta, a little at a time, and stops it at blocks. A delta
// that is not a finite number does not move it; a longer one than maxMoveSteps steps takes
// longer steps.
func (w *World) moveEntity(e *Entity, dx, dy, dz float64) moveResult {
	var res moveResult
	if !finite(dx) || !finite(dy) || !finite(dz) {
		return res
	}
	steps := int(math.Ceil(math.Max(math.Abs(dx), math.Max(math.Abs(dy), math.Abs(dz))) / 0.45))
	steps = min(max(steps, 1), maxMoveSteps)
	sx, sy, sz := dx/float64(steps), dy/float64(steps), dz/float64(steps)
	for range steps {
		if sy != 0 {
			if w.boxBlocked(e, 0, sy, 0) {
				res.y = true
				if sy < 0 {
					res.ground = true
				}
				sy = 0
			} else {
				e.y += sy
			}
		}
		if sx != 0 {
			if w.boxBlocked(e, sx, 0, 0) {
				res.x = true
				sx = 0
			} else {
				e.x += sx
			}
		}
		if sz != 0 {
			if w.boxBlocked(e, 0, 0, sz) {
				res.z = true
				sz = 0
			} else {
				e.z += sz
			}
		}
		if sx == 0 && sy == 0 && sz == 0 {
			break
		}
	}
	return res
}

// boxBlocked reports whether the entity's box would touch a block when moved by a delta.
func (w *World) boxBlocked(e *Entity, dx, dy, dz float64) bool {
	b := e.BoundingBox()
	if b.MaxX == b.MinX && b.MaxY == b.MinY {
		return false // a marker: no hitbox
	}
	b.MinX += dx
	b.MaxX += dx
	b.MinY += dy
	b.MaxY += dy
	b.MinZ += dz
	b.MaxZ += dz
	if !finite(b.MinX) || !finite(b.MaxX) || !finite(b.MinY) || !finite(b.MaxY) || !finite(b.MinZ) || !finite(b.MaxZ) {
		return true
	}
	if math.Abs(b.MinX) > 3e7 || math.Abs(b.MaxX) > 3e7 || math.Abs(b.MinZ) > 3e7 || math.Abs(b.MaxZ) > 3e7 {
		return true // outside the world border
	}
	const eps = 1e-7
	x0, y0, z0 := int(math.Floor(b.MinX)), int(math.Floor(b.MinY)), int(math.Floor(b.MinZ))
	x1, y1, z1 := int(math.Floor(b.MaxX-eps)), int(math.Floor(b.MaxY-eps)), int(math.Floor(b.MaxZ-eps))
	// above and below the world there are no blocks to look at
	y0, y1 = max(y0, worldMinY), min(y1, worldMinY+worldHeight-1)
	for y := y0; y <= y1; y++ {
		for z := z0; z <= z1; z++ {
			for x := x0; x <= x1; x++ {
				if w.Block(x, y, z) != Air {
					return true
				}
			}
		}
	}
	return false
}

// pickupNear lets the closest player who touches a dropped item pick it up.
func (w *World) pickupNear(e *Entity) {
	if e.pickupDelay > 0 {
		return
	}
	var best *Player
	bestDist := math.Inf(1)
	box := e.BoundingBox().Expand(1)
	for _, p := range w.s.players {
		if p.dead || p.mode == Spectator {
			continue
		}
		if !box.Intersects(p.BoundingBox()) {
			continue
		}
		d := distSq(p.x, p.y, p.z, e.x, e.y, e.z)
		if d < bestDist {
			best, bestDist = p, d
		}
	}
	if best != nil {
		w.s.firePickup(best, e)
	}
}

// maxProjectileAge is how many ticks a projectile flies (5 minutes) before it is removed.
const maxProjectileAge = 6000

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// stepProjectile moves a flying projectile and reports the first thing it hits.
func (w *World) stepProjectile(e *Entity) {
	ox, oy, oz := e.x, e.y, e.z
	dx, dy, dz := e.vx, e.vy, e.vz
	if !finite(ox) || !finite(oy) || !finite(oz) || !finite(dx) || !finite(dy) || !finite(dz) || e.age > maxProjectileAge {
		e.Remove() // broken, or flying (or hanging still without gravity) for too long
		return
	}
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if length < 1e-9 {
		return
	}
	ux, uy, uz := dx/length, dy/length, dz/length
	// face the way it flies (the same yaw and pitch convention as Direction)
	e.yaw = float32(math.Atan2(-ux, uz) * 180 / math.Pi)
	e.pitch = float32(math.Asin(-uy) * 180 / math.Pi)

	// blocks
	hitDist := length
	var hitBlock bool
	var bx, by, bz int
	if x, y, z, _, d, ok := w.RayTraceBlock(ox, oy, oz, ux, uy, uz, length); ok {
		hitDist = d
		hitBlock = true
		bx, by, bz = x, y, z
	}
	// players and entities
	var target *Player
	var entity *Entity
	for _, p := range w.s.players {
		if p == e.shooter || !p.online || p.dead || p.mode == Spectator {
			continue
		}
		if d, ok := p.BoundingBox().Expand(0.3).RayHit(ox, oy, oz, ux, uy, uz, hitDist); ok && d < hitDist {
			hitDist, target, entity, hitBlock = d, p, nil, false
			bx, by, bz = p.BlockPos()
		}
	}
	for _, other := range w.entities {
		if other == e || other.removed || other.kind == KindItem || other.kind == KindTNT ||
			other.kind == KindFallingBlock || projectileKind(other.kind) {
			continue // projectiles fly through dropped items, TNT, falling blocks and each other
		}
		if e.shooter != nil && !other.VisibleTo(e.shooter) {
			continue // the shooter does not see it
		}
		if _, h := entitySize(other.kind, other.small, other.marker); h == 0 {
			continue
		}
		if d, ok := other.BoundingBox().Expand(0.3).RayHit(ox, oy, oz, ux, uy, uz, hitDist); ok && d < hitDist {
			hitDist, target, entity, hitBlock = d, nil, other, false
			bx, by, bz = int(math.Floor(other.x)), int(math.Floor(other.y)), int(math.Floor(other.z))
		}
	}

	if target == nil && entity == nil && !hitBlock {
		e.x, e.y, e.z = ox+dx, oy+dy, oz+dz
		if math.Abs(e.x) > 3e7 || math.Abs(e.y) > 3e7 || math.Abs(e.z) > 3e7 || e.y < worldMinY-32 {
			e.Remove() // gone too far, or fell out of the world
			return
		}
		if e.x != e.lastX || e.y != e.lastY || e.z != e.lastZ {
			e.sendMoved(true)
		}
		// drag like vanilla: 0.99 for arrows and thrown items, 0.95 for fireballs, which also
		// speed up along their flight (AbstractHurtingProjectile.accelerationPower), as the
		// client does with them
		_, drag, _ := entityPhysicsOf(e.kind)
		if a := accelerationOf(e.kind); a > 0 {
			e.vx += ux * a
			e.vy += uy * a
			e.vz += uz * a
		}
		e.vx *= drag
		e.vy *= drag
		e.vz *= drag
		return
	}

	e.x, e.y, e.z = ox+ux*hitDist, oy+uy*hitDist, oz+uz*hitDist
	if hitBlock {
		// back off a little so the projectile is not inside the block
		e.x, e.y, e.z = ox+ux*(hitDist-0.05), oy+uy*(hitDist-0.05), oz+uz*(hitDist-0.05)
	}
	e.sendMoved(true)
	w.s.fireProjectileHit(e, target, entity, hitBlock, bx, by, bz)
}

// tickEntities moves entities with physics and handles item pickup, projectile hits, fuses and
// fireworks, and brings the viewers up to date. It does nothing when there are no entities.
func (w *World) tickEntities() {
	if len(w.entities) == 0 {
		return
	}
	// the entities of the tick start: one a handler spawns waits for the next tick
	for _, e := range w.Entities() {
		if e.removed {
			continue
		}
		e.age++
		if e.pickupDelay > 0 {
			e.pickupDelay--
		}
		if e.fireTicks > 0 {
			e.fireTicks--
			if e.fireTicks == 0 {
				e.sendMeta()
			}
		}
		if e.physics {
			w.stepPhysics(e)
		}
	}
	w.syncEntityViewers()
}
