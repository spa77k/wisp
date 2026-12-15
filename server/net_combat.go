package server

import "math"

// Network side of health, hunger, damage, death, respawn, velocity, abilities and arm swings.
// The client's own actions (using an item, placing a block, dropping, sneaking, sprinting,
// flying, respawning and swinging) are read in net_combat_action.go.

// The damage_type registry is part of the registry data the client receives (not of the static
// registries in ids.go). Its ids are the same in 26.2, 26.3 and 26.4.
const (
	damageTypeGeneric      = 18
	damageTypePlayerAttack = 34
)

// defaultConsumeSeconds is vanilla's 1.6 seconds for an item without its own consume time
// (ItemStack.ConsumeSeconds, which also makes an item edible without ItemStack.Food).
const defaultConsumeSeconds = 1.6

// ---- sending ----

func (p *Player) sendHealth() {
	p.conn.send(p.ver.setHealthPacket(p.health, p.food, p.saturation))
}

// sendHurt shows the player being hurt to everyone who can see them: the hurt animation (the
// red flash and the camera tilt) and the damage event (which way the damage came from).
func (p *Player) sendHurt(source *Player) {
	yaw := float32(0)
	typ := int32(damageTypeGeneric)
	sourceID := int32(0)
	var sx, sy, sz float64
	if source != nil {
		// the tilt points from the attacker to the player
		dx, dz := p.x-source.x, p.z-source.z
		yaw = float32(math.Atan2(-dx, dz) * 180 / math.Pi)
		typ = damageTypePlayerAttack
		sourceID = source.eid
		sx, sy, sz = source.x, source.y, source.z
	}
	hasPos := source != nil
	p.s.broadcastPacket(func(v *version) []byte {
		pkt := v.hurtAnimationPacket(p.eid, yaw)
		return append(pkt, v.damageEventPacket(p.eid, typ, sourceID, sx, sy, sz, hasPos)...)
	}, nil, func(o *Player) bool { return o.CanSee(p) })
}

func (p *Player) sendDeathScreen(msg Component) {
	p.conn.send(p.ver.combatKillPacket(p.eid, msg))
}

// sendRespawn sends the respawn packet and everything the client forgets when it rebuilds the
// player entity. Player.Respawn sends the new position right after.
func (p *Player) sendRespawn() {
	p.conn.send(p.ver.respawnPacket(p.mode))
	p.conn.send(p.ver.levelChunksLoadStartPacket())
	p.sendInventory()
	p.sendHeldSlot()
	p.equipmentChanged()
	for _, e := range p.effects {
		p.sendEffect(e)
	}
	p.sendAbilities()
	p.sendExperience()
	p.sendHealth()
}

func (p *Player) sendVelocity(vx, vy, vz float64) {
	p.conn.send(p.ver.motionPacket(p.eid, vx, vy, vz))
}

// sendAbilities tells the client what it may do: fly, break blocks at once (creative) and take
// no damage (creative and spectator).
func (p *Player) sendAbilities() {
	flags := byte(0)
	if p.mode == Creative || p.mode == Spectator {
		flags |= 0x01 // invulnerable
	}
	if p.flying {
		flags |= 0x02
	}
	if p.canFly() {
		flags |= 0x04
	}
	if p.mode == Creative {
		flags |= 0x08 // instant break
	}
	p.conn.send(p.ver.abilitiesPacket(flags, p.flySpeed, 0.1))
}

// sendSwing shows the player's arm swinging to everyone else (the player sees their own swing).
// sendSwing has no hand, so an off hand swing (only 26.2 names the hand) is shown as the main arm.
func (p *Player) sendSwing() {
	if !p.online {
		return
	}
	p.s.broadcastPacket(func(v *version) []byte { return v.swingPacket(p.eid, MainHand) }, p, func(o *Player) bool {
		return o.CanSee(p)
	})
}

// ---- packets ----

func (v *version) setHealthPacket(health float32, food int, saturation float32) []byte {
	return packet(v.playID("minecraft:set_health"), body(func(w *writer) {
		w.f32(health)
		w.varint(int32(food))
		w.f32(saturation)
	}))
}

func (v *version) hurtAnimationPacket(eid int32, yaw float32) []byte {
	return packet(v.playID("minecraft:hurt_animation"), body(func(w *writer) {
		w.varint(eid)
		w.f32(yaw)
	}))
}

// damageEventPacket writes the damage type id from the client's damage_type registry, the
// attacker (0 for none, the id plus one otherwise, as the packet wants) and where it came from.
func (v *version) damageEventPacket(target, typ, source int32, x, y, z float64, hasPos bool) []byte {
	return packet(v.playID("minecraft:damage_event"), body(func(w *writer) {
		w.varint(target)
		w.varint(typ)
		if source == 0 {
			w.varint(0) // no source entity
			w.varint(0) // no direct source
		} else {
			w.varint(source + 1)
			w.varint(source + 1)
		}
		w.bool(hasPos)
		if hasPos {
			w.f64(x)
			w.f64(y)
			w.f64(z)
		}
	}))
}

func (v *version) combatKillPacket(eid int32, msg Component) []byte {
	return packet(v.playID("minecraft:player_combat_kill"), body(func(w *writer) {
		w.varint(eid)
	}), msg.nbt())
}

// respawnPacket sends the player to the overworld spawn with their game mode. 26.4 dropped the
// hashed seed and the debug world flag; 26.3 made the game mode and the previous game mode varints.
func (v *version) respawnPacket(mode GameMode) []byte {
	return packet(v.playID("minecraft:respawn"), body(func(w *writer) {
		w.varint(0) // dimension type: minecraft:overworld
		w.str("minecraft:overworld")
		if v.protocol < 778 {
			w.i64(0) // hashed seed
		}
		if v.protocol >= 777 {
			w.varint(int32(mode))
			w.varint(0) // previous game mode: none
		} else {
			w.i8(int8(mode))
			w.u8(0xff) // previous game mode: none
		}
		if v.protocol < 778 {
			w.bool(false) // debug world
		}
		w.bool(false) // flat world
		w.bool(false) // has death location
		w.varint(0)   // portal cooldown
		w.varint(63)  // sea level
		w.u8(3)       // keep attributes and metadata
	}))
}

func (v *version) motionPacket(eid int32, vx, vy, vz float64) []byte {
	return packet(v.playID("minecraft:set_entity_motion"), body(func(w *writer) {
		w.varint(eid)
		writeVelocity(w, vx, vy, vz)
	}))
}

func (v *version) abilitiesPacket(flags byte, flyingSpeed, walkingSpeed float32) []byte {
	return packet(v.playID("minecraft:player_abilities"), body(func(w *writer) {
		w.u8(flags)
		w.f32(flyingSpeed)
		w.f32(walkingSpeed)
	}))
}

// swingPacket animates an arm swing. 26.2 has it in "animate" (0 main arm, 3 off hand); 26.3
// moved it to "swing_animation" (entity, hand, animation type and its ticks).
func (v *version) swingPacket(eid int32, hand Hand) []byte {
	if v.protocol < 777 {
		anim := int32(0) // swing main arm
		if hand == OffHand {
			anim = 3 // swing off hand
		}
		return packet(v.playID("minecraft:animate"), body(func(w *writer) {
			w.varint(eid)
			w.varint(anim)
		}))
	}
	return packet(v.playID("minecraft:swing_animation"), body(func(w *writer) {
		w.varint(eid)
		w.varint(int32(hand))
		w.varint(1) // animation: whack
		w.varint(6) // ticks
	}))
}

// writeVelocity writes a velocity in blocks per tick as the packed vector the protocol uses
// since 26.2: a scale of up to three in the low bits (a flag and a varint more when the scale is
// larger) and three 15-bit components between -1 and 1 of that scale. Other network files that
// send velocities (entities, projectiles) can use it too.
func writeVelocity(w *writer, x, y, z float64) {
	x, y, z = clampVelocity(x), clampVelocity(y), clampVelocity(z)
	m := math.Max(math.Abs(x), math.Max(math.Abs(y), math.Abs(z)))
	if m < 3.051944088384301e-5 {
		w.u8(0) // zero
		return
	}
	scale := int64(math.Ceil(m))
	flags := scale
	if scale&3 != scale {
		flags = scale&3 | 4
	}
	packed := flags |
		quantizeVelocity(x/float64(scale))<<3 |
		quantizeVelocity(y/float64(scale))<<18 |
		quantizeVelocity(z/float64(scale))<<33
	w.u8(byte(packed))
	w.u8(byte(packed >> 8))
	w.i32(int32(packed >> 16))
	if flags&4 != 0 {
		w.varint(int32(scale >> 2))
	}
}

// quantizeVelocity maps -1 to 1 onto the 15-bit range the packed vector stores.
func quantizeVelocity(v float64) int64 {
	return int64(math.Round((v*0.5 + 0.5) * 32766))
}

func clampVelocity(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, -1.7179869183e10), 1.7179869183e10)
}

// ---- consuming ----

// consumableNames are the vanilla items that are eaten or drunk. ItemStack.Food makes any other
// item consumable, so a module's own food works without a list here.
var consumableNames = map[string]bool{
	"apple": true, "baked_potato": true, "beef": true, "beetroot": true, "beetroot_soup": true,
	"bread": true, "carrot": true, "chicken": true, "chorus_fruit": true, "cod": true,
	"cooked_beef": true, "cooked_chicken": true, "cooked_cod": true, "cooked_mutton": true,
	"cooked_porkchop": true, "cooked_rabbit": true, "cooked_salmon": true, "cookie": true,
	"dried_kelp": true, "enchanted_golden_apple": true, "glow_berries": true, "golden_apple": true,
	"golden_carrot": true, "honey_bottle": true, "melon_slice": true, "milk_bucket": true,
	"mushroom_stew": true, "mutton": true, "ominous_bottle": true, "poisonous_potato": true,
	"porkchop": true, "potato": true, "potion": true, "pufferfish": true, "pumpkin_pie": true,
	"rabbit": true, "rabbit_stew": true, "rotten_flesh": true, "salmon": true,
	"splash_potion": true, "lingering_potion": true, "spider_eye": true, "suspicious_stew": true,
	"sweet_berries": true, "tropical_fish": true,
}

// useItemNames are items that are used over time without being eaten (a drawn bow, a shield).
var useItemNames = map[string]bool{
	"bow": true, "brush": true, "crossbow": true, "fishing_rod": true, "goat_horn": true,
	"shield": true, "spyglass": true, "trident": true,
}

// consumeTicks is how long using the item lasts before ConsumeHandler is called, or 0 when the
// item is not eaten or drunk. ItemStack.ConsumeSeconds overrides vanilla's 1.6 seconds.
func consumeTicks(s ItemStack) int {
	if s.IsEmpty() || !(s.Food || s.ConsumeSeconds > 0 || consumableNames[s.Type.Name()]) {
		return 0
	}
	seconds := s.ConsumeSeconds
	if seconds <= 0 {
		seconds = defaultConsumeSeconds
	}
	return int(math.Round(seconds * 20))
}

// usesOverTime reports whether using the item lasts more than a moment.
func usesOverTime(s ItemStack) bool {
	return consumeTicks(s) > 0 || useItemNames[s.Type.Name()]
}

// tickUseItem ends the use of an item that has been held for its whole consume time, and stops
// it without a release when the hand no longer holds that item, as vanilla's
// LivingEntity.updatingUsingItem does (the client stops on its own and sends nothing). It runs
// only for players who are using one (see the game loop).
func (s *Server) tickUseItem(p *Player) {
	hand := p.usingHand
	item := p.itemIn(hand)
	if item.IsEmpty() || item.Type.Name() != p.usingItem {
		p.stopUsing()
		return
	}
	ticks := consumeTicks(item)
	if ticks == 0 || p.UsingItemTicks() < ticks {
		return
	}
	s.fireConsume(p, hand, item)
	s.fireReleaseItem(p)
}
