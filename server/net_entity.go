package server

import (
	"crypto/rand"
	"math"
)

// Network side of entities, player visibility, cameras and explosions.
//
// Entity types and the packet shapes are the 26.x ones. Metadata indices and value types come
// from the generated vanilla table (entitymeta_gen.go), one per version. Where the three
// supported versions differ (entity movement, explosions) the packet is built per version.

func randomUUID() UUID {
	var u UUID
	rand.Read(u[:])
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return u
}

// ---- showing and hiding entities ----

// showEntity sends the entity to the players who can see it.
func (w *World) showEntity(e *Entity) {
	for _, p := range w.s.players {
		if w.canSee(e, p) {
			e.showTo(p)
		}
	}
}

// hideEntity takes the entity away from every player that has it.
func (w *World) hideEntity(e *Entity) {
	for id := range e.seen {
		if p := w.s.players[id]; p != nil {
			p.conn.send(p.ver.entityDestroyPacket(e.eid))
		}
	}
	e.seen = nil
}

// canSee reports whether a player may see the entity now (view distance, ShowOnlyTo, HideFrom).
func (w *World) canSee(e *Entity, p *Player) bool {
	if e.removed || !p.online {
		return false
	}
	cx, cz := entityChunk(e)
	return e.VisibleTo(p) && w.inView(p, cx, cz)
}

func entityChunk(e *Entity) (int32, int32) {
	return chunkCoord(e.x), chunkCoord(e.z)
}

// showTo sends the spawn packet and the entity's data to one player, once.
func (e *Entity) showTo(p *Player) {
	if e.removed || !p.online {
		return
	}
	if e.seen[p.eid] {
		return
	}
	pkt := p.ver.spawnEntityKindPacket(e)
	if pkt == nil {
		return // this version has no such entity type
	}
	if e.seen == nil {
		e.seen = map[int32]bool{}
	}
	e.seen[p.eid] = true
	p.conn.send(pkt)
	e.sendMetaTo(p)
	for slot, s := range e.equipment {
		if eq := p.ver.equipmentPacket(e.eid, slot, s); eq != nil {
			p.conn.send(eq)
		}
	}
}

// hideFromPlayer takes the entity away from one player, once.
func (e *Entity) hideFromPlayer(p *Player) {
	if !e.seen[p.eid] {
		return
	}
	delete(e.seen, p.eid)
	if len(e.seen) == 0 {
		e.seen = nil
	}
	if p.online {
		p.conn.send(p.ver.entityDestroyPacket(e.eid))
	}
}

// refreshViewers shows or hides the entity again after ShowOnlyTo, HideFrom or a teleport.
func (e *Entity) refreshViewers() {
	if e.removed {
		return
	}
	w := e.s.world
	for _, p := range e.s.players {
		if w.canSee(e, p) {
			e.showTo(p)
		} else {
			e.hideFromPlayer(p)
		}
	}
}

// syncEntityViewers brings every entity's viewers up to date after players moved, joined or
// left. It does nothing while nobody plays or there are no entities.
func (w *World) syncEntityViewers() {
	if len(w.entities) == 0 || len(w.s.players) == 0 {
		return
	}
	vd := int32(w.s.cfg.ViewDistance)
	for _, e := range w.entities {
		if e.removed {
			continue
		}
		for id := range e.seen {
			if w.s.players[id] == nil {
				delete(e.seen, id) // the player left
			}
		}
		cx, cz := entityChunk(e)
		for _, p := range w.s.players {
			visible := !e.hiddenFrom[p.eid] && (e.viewers == nil || e.viewers[p.eid]) &&
				abs32(cx-p.chunkX) <= vd && abs32(cz-p.chunkZ) <= vd
			switch {
			case visible && !e.seen[p.eid]:
				e.showTo(p)
			case !visible && e.seen[p.eid]:
				e.hideFromPlayer(p)
			}
		}
	}
}

// ---- entity packets ----

// spawnEntityKindPacket is Add Entity with the entity's type, position and object data (the
// block state for a falling block). It is nil when the version has no such type.
func (v *version) spawnEntityKindPacket(e *Entity) []byte {
	t := v.id("entity_type", string(e.kind))
	if t < 0 {
		return nil
	}
	return buildPacket(v.playID("minecraft:add_entity"), func(w *writer) {
		w.varint(e.eid)
		w.uuid(e.uuid)
		w.varint(t)
		w.f64(e.x)
		w.f64(e.y)
		w.f64(e.z)
		w.lpVec(e.vx, e.vy, e.vz)
		w.i8(angle8(e.pitch))
		w.i8(angle8(e.yaw))
		w.i8(angle8(e.yaw))
		if e.kind == KindFallingBlock {
			w.varint(int32(v.block(e.block)))
		} else {
			w.varint(0)
		}
	})
}

// lpVec writes a position or velocity in the packed low precision form 26.x uses for velocity
// fields (vanilla LpVec3): a zero vector is one zero byte, otherwise 3 bytes hold a scale and
// three 15 bit components, and a fourth field follows when the scale does not fit.
func (w *writer) lpVec(x, y, z float64) {
	x, y, z = sanitizeVec(x), sanitizeVec(y), sanitizeVec(z)
	m := math.Max(math.Abs(x), math.Max(math.Abs(y), math.Abs(z)))
	if m < 3.051944088384301e-5 {
		w.u8(0)
		return
	}
	scale := int64(math.Ceil(m))
	more := scale&3 != scale
	head := scale
	if more {
		head = scale&3 | 4
	}
	bits := uint64(head) |
		uint64(packLP(x/float64(scale)))<<3 |
		uint64(packLP(y/float64(scale)))<<18 |
		uint64(packLP(z/float64(scale)))<<33
	w.u8(byte(bits))
	w.u8(byte(bits >> 8))
	w.i32(int32(bits >> 16))
	if more {
		w.varint(int32(scale >> 2))
	}
}

func sanitizeVec(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, -1.7179869183e10), 1.7179869183e10)
}

// packLP quantizes one component of an lp vector to 15 bits.
func packLP(v float64) int64 {
	return int64(math.Round((v*0.5 + 0.5) * 32766))
}

// entityMeta writes one metadata entry header. The index and the value type are the vanilla
// data item named field on entity (an entity id such as "armor_stand" or "player") for this version.
func entityMeta(w *writer, v *version, entity, field string) {
	index, typ := v.entityMetaField(entity, field)
	w.u8(index)
	w.varint(typ)
}

// entityMetaField returns the protocol index and serializer id of one data item. The item is
// looked up on the entity type's class and then on each superclass that defines data of its own.
func (v *version) entityMetaField(entity, field string) (byte, int32) {
	classes := entityMetaClasses[v.packetIndex]
	class := entityMetaOwner[v.packetIndex][entity]
	for range 64 {
		if class == "" {
			break
		}
		c, ok := classes[class]
		if !ok {
			break
		}
		if f, ok := c.fields[field]; ok {
			return f.index, f.typ
		}
		class = c.parent
	}
	panic("entity metadata " + v.name + " " + entity + "." + field)
}

// metaPacket builds Set Entity Data with the entity's values. It is nil when there is nothing
// to send (every value at its default).
func (e *Entity) metaPacket(v *version) []byte {
	w := newWriter()
	w.varint(e.eid)
	n := 0

	var flags byte
	if e.fireTicks > 0 {
		flags |= 0x01
	}
	if e.invisible {
		flags |= 0x20
	}
	if e.glowing {
		flags |= 0x40
	}
	id := string(e.kind)
	if flags != 0 {
		entityMeta(w, v, id, "DATA_SHARED_FLAGS_ID")
		w.u8(flags)
		n++
	}
	if e.name != nil {
		entityMeta(w, v, id, "DATA_CUSTOM_NAME")
		w.bool(true)
		w.b = append(w.b, e.name.nbt()...)
		n++
	}
	if e.nameVisible {
		entityMeta(w, v, id, "DATA_CUSTOM_NAME_VISIBLE")
		w.bool(true)
		n++
	}
	if e.silent {
		entityMeta(w, v, id, "DATA_SILENT")
		w.bool(true)
		n++
	}
	if e.noGravity {
		entityMeta(w, v, id, "DATA_NO_GRAVITY")
		w.bool(true)
		n++
	}

	switch e.kind {
	case KindArmorStand:
		var f byte
		if e.small {
			f |= 0x01
		}
		if e.arms {
			f |= 0x04
		}
		if e.noBasePlate {
			f |= 0x08
		}
		if e.marker {
			f |= 0x10
		}
		if f != 0 {
			entityMeta(w, v, id, "DATA_CLIENT_FLAGS")
			w.u8(f)
			n++
		}
	case KindItem:
		if !e.item.IsEmpty() {
			entityMeta(w, v, id, "DATA_ITEM")
			v.writeItem(w, e.item)
			n++
		}
	case KindTNT:
		entityMeta(w, v, id, "DATA_FUSE_ID")
		w.varint(int32(e.fuse))
		entityMeta(w, v, id, "DATA_BLOCK_STATE_ID")
		w.varint(int32(v.block(MustBlock("tnt"))))
		n += 2
	case KindFirework:
		entityMeta(w, v, id, "DATA_ID_FIREWORKS_ITEM")
		e.writeFireworkItem(v, w)
		n++
	case KindInteraction:
		if e.width > 0 {
			entityMeta(w, v, id, "DATA_WIDTH_ID")
			w.f32(e.width)
			entityMeta(w, v, id, "DATA_HEIGHT_ID")
			w.f32(e.height)
			n += 2
		}
	case KindBlockDisplay:
		entityMeta(w, v, id, "DATA_BLOCK_STATE_ID")
		w.varint(int32(v.block(e.block)))
		n++
		e.writeDisplayScale(v, w, &n)
	case KindItemDisplay:
		entityMeta(w, v, id, "DATA_ITEM_STACK_ID")
		v.writeItem(w, e.item)
		n++
		e.writeDisplayScale(v, w, &n)
	case KindTextDisplay:
		if e.text != nil {
			entityMeta(w, v, id, "DATA_TEXT_ID")
			w.b = append(w.b, e.text.nbt()...)
			n++
		}
		e.writeDisplayScale(v, w, &n)
	}

	if n == 0 {
		return nil
	}
	w.u8(0xff)
	return packet(v.playID("minecraft:set_entity_data"), w.b)
}

// writeDisplayScale adds the Display scale (DATA_SCALE_ID) when it is not 1.
func (e *Entity) writeDisplayScale(v *version, w *writer, n *int) {
	s := e.scale
	if s == 0 {
		s = 1
	}
	if s == 1 {
		return
	}
	entityMeta(w, v, string(e.kind), "DATA_SCALE_ID")
	w.f32(s)
	w.f32(s)
	w.f32(s)
	*n++
}

// perVersion builds a packet at most once per version, for sending one packet to many
// players. A nil packet is not sent.
type perVersion struct {
	built [3][]byte
	done  [3]bool
}

func (pv *perVersion) get(v *version, build func(v *version) []byte) []byte {
	i := v.packetIndex
	if !pv.done[i] {
		pv.built[i], pv.done[i] = build(v), true
	}
	return pv.built[i]
}

// sendToSeen sends a packet, built once per version, to every player that has the entity.
func (e *Entity) sendToSeen(build func(v *version) []byte) {
	var pv perVersion
	for id := range e.seen {
		if p := e.s.players[id]; p != nil {
			if pkt := pv.get(p.ver, build); pkt != nil {
				p.conn.send(pkt)
			}
		}
	}
}

// sendMeta sends the entity's current metadata to every player that has it.
func (e *Entity) sendMeta() {
	var pv perVersion
	for id := range e.seen {
		p := e.s.players[id]
		if p == nil {
			delete(e.seen, id)
			continue
		}
		if pkt := pv.get(p.ver, e.metaPacket); pkt != nil {
			p.conn.send(pkt)
		}
	}
}

func (e *Entity) sendMetaTo(p *Player) {
	if pkt := e.metaPacket(p.ver); pkt != nil {
		p.conn.send(pkt)
	}
}

// sendTeleport moves the entity for everyone that has it. Teleport Entity carries the
// velocity; Position Sync then moves the base later relative movements are added to, which
// Teleport Entity leaves at the old position.
func (e *Entity) sendTeleport() {
	e.lastX, e.lastY, e.lastZ = e.x, e.y, e.z
	var tp, sync perVersion
	for id := range e.seen {
		if p := e.s.players[id]; p != nil {
			p.conn.send(tp.get(p.ver, func(v *version) []byte { return v.entityTeleportKindPacket(e) }))
			p.conn.send(sync.get(p.ver, func(v *version) []byte {
				return v.positionSyncPacket(e.eid, e.x, e.y, e.z, e.yaw, e.pitch)
			}))
		}
	}
}

func (v *version) entityTeleportKindPacket(e *Entity) []byte {
	return buildPacket(v.playID("minecraft:teleport_entity"), func(w *writer) {
		w.varint(e.eid)
		w.f64(e.x)
		w.f64(e.y)
		w.f64(e.z)
		w.f64(e.vx)
		w.f64(e.vy)
		w.f64(e.vz)
		w.f32(e.yaw)
		w.f32(e.pitch)
		w.i32(0)      // flags: all absolute
		w.bool(false) // on ground
	})
}

// sendVelocity sends Set Entity Motion.
func (e *Entity) sendVelocity() {
	e.sendToSeen(e.entityVelocityPacketFor)
}

func (e *Entity) entityVelocityPacketFor(v *version) []byte { return v.entityVelocityPacket(e) }

func (v *version) entityVelocityPacket(e *Entity) []byte {
	return buildPacket(v.playID("minecraft:set_entity_motion"), func(w *writer) {
		w.varint(e.eid)
		w.lpVec(e.vx, e.vy, e.vz)
	})
}

// sendMoved sends how far the entity moved since the last packet: a relative move, or a
// teleport when it is too far for the short deltas.
func (e *Entity) sendMoved(rot bool) {
	dx := math.Round((e.x - e.lastX) * 4096)
	dy := math.Round((e.y - e.lastY) * 4096)
	dz := math.Round((e.z - e.lastZ) * 4096)
	if math.Abs(dx) > 32767 || math.Abs(dy) > 32767 || math.Abs(dz) > 32767 {
		e.sendTeleport()
		return
	}
	e.lastX, e.lastY, e.lastZ = e.x, e.y, e.z
	e.sendToSeen(func(v *version) []byte {
		return v.entityMovePacket(e, int16(dx), int16(dy), int16(dz), rot)
	})
}

// entityMovePacket is Move Entity (with rotation for projectiles).
func (v *version) entityMovePacket(e *Entity, dx, dy, dz int16, rot bool) []byte {
	name := "minecraft:move_entity_pos"
	if rot {
		name = "minecraft:move_entity_pos_rot"
	}
	return buildPacket(v.playID(name), func(w *writer) {
		w.varint(e.eid)
		if v.protocol >= 777 {
			w.varint(0) // on ground false, no movement steps
		}
		w.i16(dx)
		w.i16(dy)
		w.i16(dz)
		if rot {
			w.i8(angle8(e.yaw))
			w.i8(angle8(e.pitch))
		}
		if v.protocol < 777 {
			w.bool(false) // on ground
		}
	})
}

// sendEquipment shows an item in an equipment slot of the entity.
// slot is SlotHelmet..SlotBoots, SlotOffhand, or -1 for the main hand.
func (e *Entity) sendEquipment(slot int, s ItemStack) {
	eq := equipmentSlot(slot)
	if eq < 0 {
		return
	}
	if e.equipment == nil {
		e.equipment = map[int]ItemStack{}
	}
	e.equipment[eq] = s
	e.sendToSeen(func(v *version) []byte { return v.equipmentPacket(e.eid, eq, s) })
}

// equipmentSlot converts an inventory slot to the protocol's equipment slot
// (0 main hand, 1 off hand, 2 feet, 3 legs, 4 chest, 5 head), or -1.
func equipmentSlot(slot int) int {
	switch slot {
	case -1:
		return 0
	case SlotOffhand:
		return 1
	case SlotBoots:
		return 2
	case SlotLegs:
		return 3
	case SlotChest:
		return 4
	case SlotHelmet:
		return 5
	}
	return -1
}

// sendCollect shows the item flying into the player who picked it up.
// The body is three varints on every supported version, but the packet id is not.
// 26.3's take_item_entity is 127, which a 26.2 client reads as ticking_state and then
// tries to read a float from the three remaining bytes.
func (e *Entity) sendCollect(p *Player) {
	count := e.item.Count
	if count < 1 {
		count = 1
	}
	item, who := e.eid, p.eid
	e.sendToSeen(func(v *version) []byte { return v.takeItemPacket(item, who, int32(count)) })
}

func (v *version) takeItemPacket(item, collector, count int32) []byte {
	return buildPacket(v.playID("minecraft:take_item_entity"), func(w *writer) {
		w.varint(item)
		w.varint(collector)
		w.varint(count)
	})
}

// fireworkData makes the entity a firework that explodes after lifetime ticks, with the given
// explosions, and shows it to the players that already see it.
func (e *Entity) fireworkData(fw Firework, lifetime int) {
	e.firework = fw
	e.life = max(lifetime, 1)
	e.item = ItemStack{Type: MustItem("firework_rocket"), Count: 1}
	e.sendMeta()
}

// writeFireworkItem writes a firework_rocket with its fireworks component (flight duration and
// explosions). The shared item writer cannot add components, so the item is built here.
func (e *Entity) writeFireworkItem(v *version, w *writer) {
	item := v.id("item", "firework_rocket")
	comp := v.id("data_component_type", "fireworks")
	if item < 0 || comp < 0 {
		w.varint(0)
		return
	}
	flight := e.life / 10
	w.varint(1) // count
	w.varint(item)
	w.varint(1) // one added component
	w.varint(0) // no removed components
	w.varint(comp)
	w.varint(int32(flight))
	w.varint(int32(len(e.firework.Explosions)))
	for _, ex := range e.firework.Explosions {
		w.varint(int32(fireworkShape(ex.Shape)))
		w.varint(int32(len(ex.Colors)))
		for _, c := range ex.Colors {
			w.i32(c)
		}
		w.varint(int32(len(ex.FadeColors)))
		for _, c := range ex.FadeColors {
			w.i32(c)
		}
		w.bool(ex.Trail)
		w.bool(ex.Twinkle)
	}
}

func fireworkShape(name string) int32 {
	switch trimNamespace(name) {
	case "large_ball":
		return 1
	case "star":
		return 2
	case "creeper":
		return 3
	case "burst":
		return 4
	}
	return 0 // small_ball
}

// ---- players' own metadata and visibility ----

// metaChanged sends this player's metadata (fire, crouching, sprinting, invisibility, glowing,
// the item in use and the skin layers) to the other players.
func (p *Player) metaChanged() {
	if !p.online {
		return
	}
	p.s.broadcastPacket(func(v *version) []byte { return v.playerMetaPacket(p) }, p, nil)
}

func (v *version) playerMetaPacket(p *Player) []byte {
	w := newWriter()
	w.varint(p.eid)
	var flags byte
	if p.fireTicks > 0 {
		flags |= 0x01
	}
	if p.sneaking {
		flags |= 0x02
	}
	if p.sprinting {
		flags |= 0x08
	}
	if _, ok := p.effects["invisibility"]; ok {
		flags |= 0x20
	}
	if _, ok := p.effects["glowing"]; ok {
		flags |= 0x40
	}
	entityMeta(w, v, "player", "DATA_SHARED_FLAGS_ID")
	w.u8(flags)
	pose := int32(0) // standing
	if p.sneaking {
		pose = 5 // crouching
	}
	entityMeta(w, v, "player", "DATA_POSE")
	w.varint(pose)
	entityMeta(w, v, "player", "DATA_LIVING_ENTITY_FLAGS")
	w.u8(livingFlags(p))
	entityMeta(w, v, "player", "DATA_PLAYER_MODE_CUSTOMISATION")
	w.u8(0x7f) // all skin layers
	w.u8(0xff)
	return packet(v.playID("minecraft:set_entity_data"), w.b)
}

// sendHidePlayer removes another player's body for this player. The player list keeps them.
func (p *Player) sendHidePlayer(other *Player) {
	if p.online {
		p.conn.send(p.ver.entityDestroyPacket(other.eid))
	}
}

// sendShowPlayer puts another player's body back, with their metadata.
func (p *Player) sendShowPlayer(other *Player) {
	if p.online {
		other.rotSent = false
		p.conn.send(p.ver.spawnEntityPacket(other))
		p.conn.send(p.ver.playerMetaPacket(other))
		p.conn.send(p.ver.equipmentPacketAll(other.eid, other.equipment()))
	}
}

// sendBlockChange shows one player a different block without changing the world.
func (p *Player) sendBlockChange(x, y, z int, b BlockState) {
	if p.online {
		p.conn.send(p.ver.blockChangePacket(x, y, z, b))
	}
}

// sendCamera makes the player look through another entity's eyes (Set Camera).
func (p *Player) sendCamera(eid int32) {
	if p.online {
		p.conn.send(buildPacket(p.ver.playID("minecraft:set_camera"), func(w *writer) { w.varint(eid) }))
	}
}

// entityEventPacket is Entity Event (used for exploding fireworks).
func (v *version) entityEventPacket(eid int32, status byte) []byte {
	return buildPacket(v.playID("minecraft:entity_event"), func(w *writer) {
		w.i32(eid)
		w.u8(status)
	})
}

// sendExplosion shows an explosion to the player and pushes them by v (blocks per tick).
func (p *Player) sendExplosion(x, y, z float64, r float32, v [3]float64) {
	if !p.online {
		return
	}
	pushed := v[0] != 0 || v[1] != 0 || v[2] != 0
	pkt := p.ver.explosionPacket(x, y, z, r, pushed, v)
	p.conn.send(pkt)
	if pushed && p.ver.protocol >= 778 {
		// 26.4 moved the player knockback out of the explosion packet
		p.conn.send(buildPacket(p.ver.playID("minecraft:add_entity_motion"), func(w *writer) {
			w.varint(p.eid)
			w.lpVec(v[0], v[1], v[2])
		}))
	}
}

// explosionPacket is Explode. 26.2 has the player knockback as an optional vector, 26.3 adds
// the play sound flag, and 26.4 dropped the knockback and made the particle and sound optional.
func (v *version) explosionPacket(x, y, z float64, r float32, pushed bool, knock [3]float64) []byte {
	particle := v.id("particle_type", "explosion")
	sound := v.id("sound_event", "entity.generic.explode")
	return buildPacket(v.playID("minecraft:explode"), func(w *writer) {
		w.f64(x)
		w.f64(y)
		w.f64(z)
		w.f32(r)
		w.i32(0) // blocks broken (modules remove blocks themselves)
		switch {
		case v.protocol >= 778:
			w.bool(particle >= 0)
			if particle >= 0 {
				w.varint(particle)
			}
			w.bool(sound >= 0)
			if sound >= 0 {
				w.varint(sound + 1)
			}
		default:
			w.bool(pushed)
			if pushed {
				w.f64(knock[0])
				w.f64(knock[1])
				w.f64(knock[2])
			}
			w.varint(particle)
			w.varint(sound + 1)
		}
		w.varint(0) // no block particle list
		if v.protocol == 777 {
			w.bool(true) // play the explosion sound
		}
	})
}

// livingFlags is the LivingEntity flags byte: using an item (0x01), with the off hand (0x02).
func livingFlags(p *Player) byte {
	if p.usingSince == 0 {
		return 0
	}
	if p.usingHand == OffHand {
		return 0x03
	}
	return 0x01
}

// livingFlagsPacket sends only the LivingEntity flags of a player. Sent to the player itself,
// it starts or stops the use of an item on its client.
func (v *version) livingFlagsPacket(p *Player) []byte {
	w := newWriter()
	w.varint(p.eid)
	entityMeta(w, v, "player", "DATA_LIVING_ENTITY_FLAGS")
	w.u8(livingFlags(p))
	w.u8(0xff)
	return packet(v.playID("minecraft:set_entity_data"), w.b)
}
