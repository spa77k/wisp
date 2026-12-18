package server

import "math"

// Entities other than players: armor stands, villagers, dropped items, projectiles, fireworks,
// falling blocks, TNT and display entities.
//
// The server does not run AI or vanilla physics. An entity stands still unless it is a
// projectile, a dropped item or has gravity set, in which case the server moves it with simple
// ballistic physics (gravity, drag, block collision) every tick.

// EntityKind is an entity type, such as "armor_stand". Players are not entities of this kind.
type EntityKind string

const (
	KindArmorStand    EntityKind = "armor_stand"
	KindVillager      EntityKind = "villager"
	KindItem          EntityKind = "item"
	KindArrow         EntityKind = "arrow"
	KindSnowball      EntityKind = "snowball"
	KindEgg           EntityKind = "egg"
	KindFireball      EntityKind = "fireball"
	KindSmallFireball EntityKind = "small_fireball"
	KindFirework      EntityKind = "firework_rocket"
	KindFallingBlock  EntityKind = "falling_block"
	KindTNT           EntityKind = "tnt"
	KindBlockDisplay  EntityKind = "block_display"
	KindItemDisplay   EntityKind = "item_display"
	KindTextDisplay   EntityKind = "text_display"
	KindInteraction   EntityKind = "interaction"
	KindWindCharge    EntityKind = "wind_charge"
	KindEnderPearl    EntityKind = "ender_pearl"
)

// Entity is a non-player entity in the world. Its methods must be called from the game loop.
type Entity struct {
	s    *Server
	eid  int32
	uuid UUID
	kind EntityKind

	x, y, z             float64
	yaw, pitch          float32
	vx, vy, vz          float64
	onGround            bool
	removed             bool
	lastX, lastY, lastZ float64

	// metadata
	name        Component
	nameVisible bool
	invisible   bool
	glowing     bool
	noGravity   bool
	silent      bool
	small       bool              // armor stand
	marker      bool              // armor stand
	arms        bool              // armor stand
	noBasePlate bool              // armor stand
	block       BlockState        // falling block / block display
	item        ItemStack         // dropped item, item display, firework
	text        Component         // text display
	fuse        int               // TNT
	scale       float32           // display entities, 0 means 1
	width       float32           // interaction entity, 0 for the default
	height      float32           // interaction entity, 0 for the default
	firework    Firework          // firework explosions
	life        int               // fireworks: ticks until it explodes
	fireTicks   int               // burning ticks
	viewers     map[int32]bool    // when non-nil, only these players see the entity
	hiddenFrom  map[int32]bool    // players who do not see the entity
	seen        map[*Player]bool  // players the entity is shown to; nil when nobody sees it
	equipment   map[int]ItemStack // equipment by protocol slot, sent again when someone starts seeing it

	chunkX, chunkZ int32 // the chunk the viewers were last worked out for

	shooter     *Player // projectiles
	age         int
	pickupDelay int // dropped items: ticks before it can be picked up
	physics     bool
	Data        any // free for modules
}

// SpawnEntity adds an entity at a location and shows it to players in range.
func (w *World) SpawnEntity(kind EntityKind, loc Location) *Entity {
	e := &Entity{s: w.s, eid: w.s.eid.Add(1), uuid: randomUUID(), kind: kind,
		x: loc.X, y: loc.Y, z: loc.Z, yaw: loc.Yaw, pitch: loc.Pitch}
	e.lastX, e.lastY, e.lastZ = e.x, e.y, e.z
	switch kind {
	case KindItem, KindArrow, KindSnowball, KindEgg, KindFallingBlock, KindTNT, KindEnderPearl:
		e.physics = true
	case KindFireball, KindSmallFireball, KindFirework, KindWindCharge:
		e.physics = true
		e.noGravity = true
	}
	if kind == KindItem {
		e.pickupDelay = 10
	}
	if kind == KindTNT {
		e.fuse = 80
	}
	if kind == KindFirework {
		e.life = 20
	}
	w.addEntity(e)
	return e
}

// DropItem spawns a dropped item that players can pick up (see PickupHandler).
func (w *World) DropItem(loc Location, s ItemStack, vx, vy, vz float64) *Entity {
	e := w.SpawnEntity(KindItem, loc)
	e.item = s
	e.vx, e.vy, e.vz = vx, vy, vz
	e.sendMeta()
	e.sendVelocity()
	return e
}

// LaunchProjectile spawns a projectile (arrow, snowball, fireball, ...) with a velocity in
// blocks per tick. shooter may be nil. Hits are passed to ProjectileHandler.
func (w *World) LaunchProjectile(kind EntityKind, from Location, vx, vy, vz float64, shooter *Player) *Entity {
	e := w.SpawnEntity(kind, from)
	e.vx, e.vy, e.vz = vx, vy, vz
	e.shooter = shooter
	e.physics = true
	e.sendVelocity()
	return e
}

// Firework launches a firework rocket that explodes after lifetime ticks.
// The item must be a firework_rocket with its explosions in Firework.
func (w *World) Firework(loc Location, fw Firework, lifetime int) *Entity {
	e := w.SpawnEntity(KindFirework, loc)
	e.item = ItemStack{Type: MustItem("firework_rocket"), Count: 1}
	e.fireworkData(fw, lifetime)
	return e
}

// Firework describes a firework's explosions.
type Firework struct {
	Explosions []FireworkExplosion
}

// FireworkExplosion is one firework explosion.
type FireworkExplosion struct {
	Shape      string  // "small_ball", "large_ball", "star", "creeper", "burst"
	Colors     []int32 // 0xRRGGBB
	FadeColors []int32
	Trail      bool
	Twinkle    bool
}

// Entities returns the entities in the world.
func (w *World) Entities() []*Entity {
	out := make([]*Entity, 0, len(w.entities))
	for _, e := range w.entities {
		out = append(out, e)
	}
	return out
}

// EntityByID returns the entity with an id, or nil.
func (w *World) EntityByID(id int32) *Entity { return w.entities[id] }

// EntityID returns the entity id.
func (e *Entity) EntityID() int32 { return e.eid }

// UUID returns the entity's UUID.
func (e *Entity) UUID() UUID { return e.uuid }

// Kind returns the entity type.
func (e *Entity) Kind() EntityKind { return e.kind }

// Removed reports whether the entity was removed.
func (e *Entity) Removed() bool { return e.removed }

// Location returns the entity's position and facing.
func (e *Entity) Location() Location {
	return Location{X: e.x, Y: e.y, Z: e.z, Yaw: e.yaw, Pitch: e.pitch}
}

// Shooter returns the player who launched a projectile, or nil.
func (e *Entity) Shooter() *Player { return e.shooter }

// Item returns a dropped item's or display's item.
func (e *Entity) Item() ItemStack { return e.item }

// Velocity returns the entity's velocity in blocks per tick.
func (e *Entity) Velocity() (vx, vy, vz float64) { return e.vx, e.vy, e.vz }

// Age returns the number of ticks the entity has existed.
func (e *Entity) Age() int { return e.age }

// Remove takes the entity out of the world.
func (e *Entity) Remove() {
	if e.removed {
		return
	}
	e.removed = true
	e.s.world.removeEntity(e)
}

// Teleport moves the entity. A short move of an entity at rest is sent as a relative move.
func (e *Entity) Teleport(loc Location) {
	e.x, e.y, e.z, e.yaw, e.pitch = loc.X, loc.Y, loc.Z, loc.Yaw, loc.Pitch
	if e.vx == 0 && e.vy == 0 && e.vz == 0 {
		e.sendMoved(true)
	} else {
		e.sendTeleport()
	}
	e.moved()
}

// moved brings the viewers up to date when the entity went into another chunk.
func (e *Entity) moved() {
	if cx, cz := entityChunk(e); cx != e.chunkX || cz != e.chunkZ {
		e.refreshViewers()
	}
}

// SetVelocity sets the velocity in blocks per tick (used by entities with physics). A NaN or
// infinite component counts as 0, and each is held within maxVelocity.
func (e *Entity) SetVelocity(vx, vy, vz float64) {
	e.vx, e.vy, e.vz = limitVelocity(vx), limitVelocity(vy), limitVelocity(vz)
	e.sendVelocity()
}

// maxVelocity is the most an entity moves along one axis in a tick, in blocks.
const maxVelocity = 100

// limitVelocity makes one velocity component a finite value within maxVelocity.
func limitVelocity(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return min(max(v, -maxVelocity), maxVelocity)
}

// SetCustomName sets the name tag; visible shows it without looking at the entity.
func (e *Entity) SetCustomName(name Component, visible bool) {
	if visible == e.nameVisible && sameComponent(name, e.name) {
		return
	}
	e.name, e.nameVisible = cloneComponent(name), visible
	e.sendMeta()
}

// PlayHurt shows the entity being hurt to everyone who sees it: the red flash and, with a
// source, the direction the hit came from. It changes nothing else.
func (e *Entity) PlayHurt(source *Player) {
	yaw := float32(0)
	typ := int32(damageTypeGeneric)
	sourceID := int32(0)
	var sx, sy, sz float64
	if source != nil {
		dx, dz := e.x-source.x, e.z-source.z
		yaw = float32(math.Atan2(-dx, dz) * 180 / math.Pi)
		typ = damageTypePlayerAttack
		sourceID = source.eid
		sx, sy, sz = source.x, source.y, source.z
	}
	e.sendToSeen(func(v *version) []byte {
		return append(v.hurtAnimationPacket(e.eid, yaw), v.damageEventPacket(e.eid, typ, sourceID, sx, sy, sz, source != nil)...)
	})
}

// setFlag sets a metadata flag and sends the metadata when it changed.
func (e *Entity) setFlag(f *bool, v bool) {
	if *f == v {
		return
	}
	*f = v
	e.sendMeta()
}

// SetInvisible hides the entity's body (the name tag still shows).
func (e *Entity) SetInvisible(v bool) { e.setFlag(&e.invisible, v) }

// SetGlowing outlines the entity.
func (e *Entity) SetGlowing(v bool) { e.setFlag(&e.glowing, v) }

// SetGravity turns falling on or off. Turning it on gives the entity physics.
func (e *Entity) SetGravity(v bool) {
	if v {
		e.physics = true
	}
	e.setFlag(&e.noGravity, !v)
}

// SetSilent mutes the entity.
func (e *Entity) SetSilent(v bool) { e.setFlag(&e.silent, v) }

// SetArmorStand sets the armor stand flags.
func (e *Entity) SetArmorStand(small, marker bool) {
	if e.small == small && e.marker == marker {
		return
	}
	e.small, e.marker = small, marker
	e.sendMeta()
}

// SetArmorStandParts shows an armor stand's arms and hides its base plate.
func (e *Entity) SetArmorStandParts(arms, basePlate bool) {
	if e.arms == arms && e.noBasePlate == !basePlate {
		return
	}
	e.arms, e.noBasePlate = arms, !basePlate
	e.sendMeta()
}

// SetBlock sets the block of a falling block or block display.
func (e *Entity) SetBlock(b BlockState) {
	if e.block == b {
		return
	}
	e.block = b
	if e.kind == KindFallingBlock {
		// a falling block only carries its block in the spawn packet; the new one starts
		// without the metadata and equipment, so those go again
		e.sendToSeen(func(v *version) []byte {
			spawn := v.spawnEntityKindPacket(e)
			pkt := append(v.entityDestroyPacket(e.eid), spawn...)
			if spawn == nil {
				return pkt
			}
			pkt = append(pkt, e.metaPacket(v, false)...)
			for slot, s := range e.equipment {
				pkt = append(pkt, v.equipmentPacket(e.eid, slot, s)...)
			}
			return pkt
		})
		return
	}
	e.sendMeta()
}

// SetItem sets the item of a dropped item, item display or firework.
func (e *Entity) SetItem(s ItemStack) { e.item = s; e.sendMeta() }

// SetText sets the text of a text display.
func (e *Entity) SetText(c Component) {
	if sameComponent(c, e.text) {
		return
	}
	e.text = cloneComponent(c)
	e.sendMeta()
}

// SetScale sets the scale of a display entity.
func (e *Entity) SetScale(s float32) {
	if s != e.scale {
		e.scale = s
		e.sendMeta()
	}
}

// SetInteractionSize sets the width and height of an interaction entity's hitbox.
func (e *Entity) SetInteractionSize(width, height float32) {
	if width != e.width || height != e.height {
		e.width, e.height = width, height
		e.sendMeta()
	}
}

// SetFireTicks shows the entity burning for ticks (0 puts the fire out).
func (e *Entity) SetFireTicks(ticks int) {
	was := e.fireTicks > 0
	e.fireTicks = max(ticks, 0)
	if was != (e.fireTicks > 0) {
		e.sendMeta()
	}
}

// FireTicks returns the remaining burning ticks.
func (e *Entity) FireTicks() int { return e.fireTicks }

// SetFuse sets a TNT entity's fuse in ticks; when it runs out the entity explodes. A negative
// fuse is 0, which explodes on the next tick.
func (e *Entity) SetFuse(ticks int) {
	ticks = max(ticks, 0)
	if ticks != e.fuse {
		e.fuse = ticks
		e.sendMeta()
	}
}

// SetPickupDelay sets how many ticks a dropped item waits before it can be picked up.
func (e *Entity) SetPickupDelay(ticks int) { e.pickupDelay = ticks }

// SetEquipment shows an item in an equipment slot (armor stands, villagers):
// slot is SlotHelmet..SlotBoots, SlotOffhand, or -1 for the main hand.
func (e *Entity) SetEquipment(slot int, s ItemStack) { e.sendEquipment(slot, s) }

// ShowOnlyTo limits who sees the entity. nil shows it to everyone.
func (e *Entity) ShowOnlyTo(players ...*Player) {
	if players == nil {
		e.viewers = nil
	} else {
		e.viewers = map[int32]bool{}
		for _, p := range players {
			e.viewers[p.eid] = true
		}
	}
	e.refreshViewers()
}

// HideFrom hides the entity from some players, on top of ShowOnlyTo; ShowTo undoes it.
func (e *Entity) HideFrom(players ...*Player) {
	if e.hiddenFrom == nil {
		e.hiddenFrom = map[int32]bool{}
	}
	for _, p := range players {
		e.hiddenFrom[p.eid] = true
	}
	e.refreshViewers()
}

// ShowTo undoes HideFrom for some players.
func (e *Entity) ShowTo(players ...*Player) {
	for _, p := range players {
		delete(e.hiddenFrom, p.eid)
	}
	e.refreshViewers()
}

// VisibleTo reports whether a player may see the entity (ShowOnlyTo and HideFrom; the
// distance is not considered).
func (e *Entity) VisibleTo(p *Player) bool {
	if e.hiddenFrom[p.eid] {
		return false
	}
	return e.viewers == nil || e.viewers[p.eid]
}

// BoundingBox returns the entity's box.
func (e *Entity) BoundingBox() Box {
	if e.kind == KindInteraction && e.width > 0 {
		return Box{e.x - float64(e.width)/2, e.y, e.z - float64(e.width)/2,
			e.x + float64(e.width)/2, e.y + float64(e.height), e.z + float64(e.width)/2}
	}
	w, h := entitySize(e.kind, e.small, e.marker)
	return Box{e.x - w/2, e.y, e.z - w/2, e.x + w/2, e.y + h, e.z + w/2}
}

// Box is an axis-aligned box.
type Box struct{ MinX, MinY, MinZ, MaxX, MaxY, MaxZ float64 }

// Intersects reports whether two boxes overlap.
func (b Box) Intersects(o Box) bool {
	return b.MinX < o.MaxX && b.MaxX > o.MinX && b.MinY < o.MaxY && b.MaxY > o.MinY && b.MinZ < o.MaxZ && b.MaxZ > o.MinZ
}

// Expand returns the box grown by d on every side.
func (b Box) Expand(d float64) Box {
	return Box{b.MinX - d, b.MinY - d, b.MinZ - d, b.MaxX + d, b.MaxY + d, b.MaxZ + d}
}

// RayHit returns the distance along a ray (origin, unit direction) at which it enters the box,
// and whether it does within maxDist.
func (b Box) RayHit(ox, oy, oz, dx, dy, dz, maxDist float64) (float64, bool) {
	tmin, tmax := 0.0, maxDist
	for _, a := range [3][4]float64{{ox, dx, b.MinX, b.MaxX}, {oy, dy, b.MinY, b.MaxY}, {oz, dz, b.MinZ, b.MaxZ}} {
		o, d, lo, hi := a[0], a[1], a[2], a[3]
		if math.Abs(d) < 1e-12 {
			if o < lo || o > hi {
				return 0, false
			}
			continue
		}
		t1, t2 := (lo-o)/d, (hi-o)/d
		if t1 > t2 {
			t1, t2 = t2, t1
		}
		tmin, tmax = math.Max(tmin, t1), math.Min(tmax, t2)
		if tmin > tmax {
			return 0, false
		}
	}
	return tmin, true
}

// BoundingBox returns the player's box (0.6 wide, 1.8 tall, 1.5 when sneaking).
func (p *Player) BoundingBox() Box {
	h := 1.8
	if p.sneaking {
		h = 1.5
	}
	return Box{p.x - 0.3, p.y, p.z - 0.3, p.x + 0.3, p.y + h, p.z + 0.3}
}

// Direction returns the unit vector a yaw and pitch (degrees) face.
func Direction(yaw, pitch float32) (x, y, z float64) {
	ry, rp := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	return -math.Sin(ry) * math.Cos(rp), -math.Sin(rp), math.Cos(ry) * math.Cos(rp)
}

func entitySize(k EntityKind, small, marker bool) (w, h float64) {
	switch k {
	case KindArmorStand:
		if marker {
			return 0, 0
		}
		if small {
			return 0.25, 0.9875
		}
		return 0.5, 1.975
	case KindVillager:
		return 0.6, 1.95
	case KindItem:
		return 0.25, 0.25
	case KindArrow:
		return 0.5, 0.5
	case KindSnowball, KindEgg, KindSmallFireball, KindWindCharge, KindEnderPearl:
		return 0.3125, 0.3125
	case KindFireball:
		return 1, 1
	case KindFallingBlock, KindTNT:
		return 0.98, 0.98
	case KindInteraction:
		return 1, 1
	}
	return 0, 0
}
