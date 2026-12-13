package server

import (
	"strconv"
	"strings"
)

// Packet builders for what a client shows: titles, the player list, sounds, particles, boss bars,
// scoreboards, teams, effects, attributes, experience, resource packs, time, weather and block
// entities. The field layouts follow each version's vanilla protocol (see .ref/vanilla-<version>
// and Minestom); where a version changed a layout, the builders write both forms.

// ---- titles ----

func (v *version) titleTextPacket(c Component) []byte {
	return packet(v.playID("minecraft:set_title_text"), c.nbt())
}

func (v *version) subtitleTextPacket(c Component) []byte {
	return packet(v.playID("minecraft:set_subtitle_text"), c.nbt())
}

func (v *version) titlesAnimationPacket(fadeIn, stay, fadeOut int) []byte {
	return packet(v.playID("minecraft:set_titles_animation"), body(func(w *writer) {
		w.i32(int32(fadeIn))
		w.i32(int32(stay))
		w.i32(int32(fadeOut))
	}))
}

func (v *version) clearTitlesPacket(reset bool) []byte {
	return packet(v.playID("minecraft:clear_titles"), body(func(w *writer) { w.bool(reset) }))
}

func (v *version) tabListPacket(header, footer Component) []byte {
	if header == nil {
		header = Text("")
	}
	if footer == nil {
		footer = Text("")
	}
	return packet(v.playID("minecraft:tab_list"), header.nbt(), footer.nbt())
}

// ---- sounds ----

// soundCategories are the sound source names, in the order of the protocol's enum.
var soundCategories = map[string]int32{
	"master": 0, "music": 1, "record": 2, "weather": 3, "block": 4,
	"hostile": 5, "neutral": 6, "player": 7, "ambient": 8, "voice": 9,
}

func (v *version) soundPacket(name, category string, x, y, z float64, volume, pitch float32) []byte {
	return packet(v.playID("minecraft:sound"), body(func(w *writer) {
		if id := v.id("sound_event", name); id >= 0 {
			w.varint(id + 1)
		} else {
			// A sound the client only knows from a resource pack: sent inline by name.
			w.varint(0)
			if !strings.Contains(name, ":") {
				name = "minecraft:" + name
			}
			w.str(name)
			w.bool(false) // no fixed range
		}
		w.varint(soundCategories[strings.ToLower(category)])
		w.i32(int32(x * 8))
		w.i32(int32(y * 8))
		w.i32(int32(z * 8))
		w.f32(volume)
		w.f32(pitch)
		w.i64(0) // seed
	}))
}

// ---- particles ----

// particleDataTypes are the particles that carry data after their id. Types this server does
// not know how to write are dropped, which is better than sending a client a malformed packet.
var particleDataTypes = map[string]bool{
	"block": true, "block_marker": true, "falling_dust": true, "dust_pillar": true,
	"block_crumble": true, "dust": true, "dust_color_transition": true, "entity_effect": true,
	"item": true, "sculk_charge": true, "shriek": true, "vibration": true, "trail": true,
	"tinted_leaves": true, "flash": true, "dragon_breath": true, "effect": true,
	"instant_effect": true, "geyser": true, "geyser_base": true, "geyser_plume": true,
	"geyser_poof": true, "current_down": true, "bubble_column_up": true,
}

func (v *version) particlePacket(pt Particle) []byte {
	id := v.id("particle_type", pt.Name)
	if id < 0 || (particleDataTypes[pt.Name] && !particleDataKnown(pt.Name)) {
		return nil
	}
	st := pt.Count
	if st < 0 {
		st = 1
	}
	return packet(v.playID("minecraft:level_particles"), body(func(w *writer) {
		if v.protocol < 777 {
			// 26.2: positions and counts first, the particle (with its data) last.
			w.bool(pt.Force) // override limiter
			w.bool(pt.Force) // always show
			w.f64(pt.X)
			w.f64(pt.Y)
			w.f64(pt.Z)
			w.f32(pt.DX)
			w.f32(pt.DY)
			w.f32(pt.DZ)
			w.f32(pt.Speed)
			w.i32(int32(st))
			w.varint(id)
			v.writeParticleData(w, pt)
			return
		}
		// 26.3 made the particle come first, split the speed into three axes and added the
		// randomization type.
		w.varint(id)
		v.writeParticleData(w, pt)
		w.bool(pt.Force)
		w.bool(pt.Force)
		w.f64(pt.X)
		w.f64(pt.Y)
		w.f64(pt.Z)
		w.f32(pt.DX)
		w.f32(pt.DY)
		w.f32(pt.DZ)
		w.f32(pt.Speed)
		w.f32(pt.Speed)
		w.f32(pt.Speed)
		w.varint(int32(st))
		w.varint(0) // randomization: default
	}))
}

// particleDataKnown reports whether writeParticleData knows the shape of a particle's data.
func particleDataKnown(name string) bool {
	switch name {
	case "block", "block_marker", "falling_dust", "dust_pillar", "block_crumble",
		"dust", "dust_color_transition", "entity_effect", "item", "sculk_charge",
		"shriek", "vibration", "trail", "tinted_leaves", "flash",
		"effect", "instant_effect", "dragon_breath":
		return true
	}
	return false
}

// writeParticleData writes the data some particle types carry after their id.
func (v *version) writeParticleData(w *writer, pt Particle) {
	switch pt.Name {
	case "block", "block_marker", "falling_dust", "dust_pillar", "block_crumble":
		w.varint(int32(v.block(pt.Block)))
	case "dust":
		size := pt.Size
		if size == 0 {
			size = 1
		}
		w.i32(pt.Color)
		w.f32(size)
	case "dust_color_transition":
		w.i32(pt.Color)
		w.i32(pt.Color)
		w.f32(1)
	case "entity_effect":
		w.i32(int32(uint32(0xff000000) | uint32(pt.Color)))
	case "item":
		v.writeItem(w, pt.Item)
	case "sculk_charge":
		w.f32(0)
	case "shriek":
		w.varint(0)
	case "vibration":
		w.varint(0) // from a block
		w.position(int(pt.X), int(pt.Y), int(pt.Z))
		w.varint(0) // travel ticks
	case "trail":
		w.f64(pt.X + float64(pt.DX))
		w.f64(pt.Y + float64(pt.DY))
		w.f64(pt.Z + float64(pt.DZ))
		w.i32(pt.Color)
		w.varint(1)
	case "tinted_leaves", "flash":
		w.i32(pt.Color)
	case "effect", "instant_effect", "dragon_breath":
		w.i32(pt.Color)
		w.f32(1)
	}
}

// ---- boss bars ----

var bossBarColors = map[string]int32{
	"pink": 0, "blue": 1, "red": 2, "green": 3, "yellow": 4, "purple": 5, "white": 6,
}

var bossBarStyles = map[string]int32{
	"progress": 0, "notched_6": 1, "notched_10": 2, "notched_12": 3, "notched_20": 4,
}

// bossBarPacket writes one boss bar action: 0 add, 1 remove, 2 progress, 3 title, 4 style.
func (v *version) bossBarPacket(action int, b *BossBar) []byte {
	return packet(v.playID("minecraft:boss_event"), body(func(w *writer) {
		w.uuid(b.id)
		w.varint(int32(action))
		switch action {
		case 0:
			w.b = append(w.b, b.title.nbt()...)
			w.f32(b.progress)
			w.varint(bossBarColors[strings.ToLower(b.color)])
			w.varint(bossBarStyles[strings.ToLower(b.style)])
			w.u8(0) // flags: none
		case 2:
			w.f32(b.progress)
		case 3:
			w.b = append(w.b, b.title.nbt()...)
		case 4:
			w.varint(bossBarColors[strings.ToLower(b.color)])
			w.varint(bossBarStyles[strings.ToLower(b.style)])
		}
	}))
}

// ---- scoreboards ----

// objective names this server uses; modules can use both at once.
const (
	sidebarObjective   = "wisp_sidebar"
	belowNameObjective = "wisp_below_name"
)

// objectivePacket writes one scoreboard objective action: 0 create, 1 remove, 2 update.
func (v *version) objectivePacket(name string, action byte, title Component) []byte {
	return packet(v.playID("minecraft:set_objective"), body(func(w *writer) {
		w.str(name)
		w.u8(action)
		if action == 0 || action == 2 {
			w.b = append(w.b, title.nbt()...)
			w.varint(0)   // type: integer
			w.bool(false) // default number format
		}
	}))
}

// displayObjectivePacket shows an objective in a slot: 0 list, 1 sidebar, 2 below name.
// An empty name clears the slot.
func (v *version) displayObjectivePacket(position byte, name string) []byte {
	return packet(v.playID("minecraft:set_display_objective"), body(func(w *writer) {
		w.u8(position)
		w.str(name)
	}))
}

// scorePacket sets a score; display, when not nil, is the text shown for the holder.
func (v *version) scorePacket(holder, objective string, value int, display Component) []byte {
	return packet(v.playID("minecraft:set_score"), body(func(w *writer) {
		w.str(holder)
		w.str(objective)
		w.varint(int32(value))
		if display == nil {
			w.bool(false)
		} else {
			w.bool(true)
			w.b = append(w.b, display.nbt()...)
		}
		w.bool(false) // default number format
	}))
}

func (v *version) resetScorePacket(holder, objective string) []byte {
	return packet(v.playID("minecraft:reset_score"), body(func(w *writer) {
		w.str(holder)
		if objective == "" {
			w.bool(false)
		} else {
			w.bool(true)
			w.str(objective)
		}
	}))
}

// ---- teams ----

var teamColors = map[string]int32{
	"black": 0, "dark_blue": 1, "dark_green": 2, "dark_aqua": 3, "dark_red": 4,
	"dark_purple": 5, "gold": 6, "gray": 7, "dark_gray": 8, "blue": 9, "green": 10,
	"aqua": 11, "red": 12, "light_purple": 13, "yellow": 14, "white": 15,
}

var nameTagVisibilities = map[string]int32{
	"always": 0, "never": 1, "hideforotherteams": 2, "hideforownteam": 3,
}

var collisionRules = map[string]int32{
	"always": 0, "never": 1, "pushotherteams": 2, "pushownteam": 3,
}

func teamColor(name string) (int32, bool) {
	id, ok := teamColors[strings.ToLower(strings.ReplaceAll(name, " ", ""))]
	return id, ok
}

func teamSetting(name string, table map[string]int32) int32 {
	return table[strings.ToLower(strings.ReplaceAll(name, "_", ""))]
}

// writeTeamSettings writes the shared part of a team creation or update.
func writeTeamSettings(w *writer, t *Team) {
	name := t.Name
	prefix, suffix := t.Prefix, t.Suffix
	if prefix == nil {
		prefix = Text("")
	}
	if suffix == nil {
		suffix = Text("")
	}
	w.b = append(w.b, Text(name).nbt()...)
	w.b = append(w.b, prefix.nbt()...)
	w.b = append(w.b, suffix.nbt()...)
	w.varint(teamSetting(t.NameTags, nameTagVisibilities))
	w.varint(teamSetting(t.Collision, collisionRules))
	if id, ok := teamColor(t.Color); ok {
		w.bool(true)
		w.varint(id)
	} else {
		w.bool(false)
	}
	var flags byte
	if t.FriendlyFire {
		flags |= 0x01
	}
	if t.SeeInvisible {
		flags |= 0x02
	}
	w.u8(flags)
}

func (v *version) teamPacket(t *Team, action byte, members []string) []byte {
	return packet(v.playID("minecraft:set_player_team"), body(func(w *writer) {
		w.str(t.Name)
		w.u8(action)
		switch action {
		case 0:
			writeTeamSettings(w, t)
			w.varint(int32(len(members)))
			for _, m := range members {
				w.str(m)
			}
		case 2:
			writeTeamSettings(w, t)
		case 3, 4:
			w.varint(int32(len(members)))
			for _, m := range members {
				w.str(m)
			}
		}
	}))
}

// ---- effects, attributes, experience ----

func (v *version) effectPacket(eid int32, e PotionEffect) []byte {
	id := v.id("mob_effect", e.Type)
	if id < 0 {
		return nil
	}
	return packet(v.playID("minecraft:update_mob_effect"), body(func(w *writer) {
		w.varint(eid)
		w.varint(id)
		w.varint(int32(e.Amplifier))
		w.varint(int32(e.Duration))
		var flags byte
		if e.Particles {
			flags |= 0x02
		}
		if e.Icon {
			flags |= 0x04
		}
		w.u8(flags)
	}))
}

func (v *version) removeEffectPacket(eid int32, typ string) []byte {
	id := v.id("mob_effect", typ)
	if id < 0 {
		return nil
	}
	return packet(v.playID("minecraft:remove_mob_effect"), body(func(w *writer) {
		w.varint(eid)
		w.varint(id)
	}))
}

func (v *version) attributePacket(eid int32, name string, base float64) []byte {
	id := v.id("attribute", name)
	if id < 0 {
		return nil
	}
	return packet(v.playID("minecraft:update_attributes"), body(func(w *writer) {
		w.varint(eid)
		w.varint(1)
		w.varint(id)
		w.f64(base)
		w.varint(0) // no modifiers
	}))
}

func (v *version) experiencePacket(bar float32, level int) []byte {
	return packet(v.playID("minecraft:set_experience"), body(func(w *writer) {
		w.f32(bar)
		w.varint(int32(level))
		w.varint(0) // total experience: the API tracks only the level
	}))
}

// ---- resource packs ----

func (v *version) resourcePackPushPacket(id UUID, url, hash string, required bool, prompt Component) []byte {
	return packet(v.playID("minecraft:resource_pack_push"), body(func(w *writer) {
		w.uuid(id)
		w.str(url)
		w.str(hash)
		w.bool(required)
		if prompt == nil {
			w.bool(false)
		} else {
			w.bool(true)
			w.b = append(w.b, prompt.nbt()...)
		}
	}))
}

// ---- time and weather ----

// timePacket sets the world clock. 26.1.2 already replaced the old "time of day" field with a
// map of clocks, so every supported version uses this form.
func (v *version) timePacket(gameTime, timeOfDay int64, advance bool) []byte {
	return packet(v.playID("minecraft:set_time"), body(func(w *writer) {
		w.i64(gameTime)
		w.varint(1) // one clock
		w.varint(0) // minecraft:overworld
		w.varlong(timeOfDay)
		w.f32(0) // partial tick
		rate := float32(0)
		if advance {
			rate = 1
		}
		w.f32(rate)
	}))
}

// weatherPacket starts or stops rain. The client sets the rain level to 1 on "stop raining" and
// to 0 on "start raining", so vanilla always follows them with the real level; without it a
// "stop raining" alone makes it rain.
func (v *version) weatherPacket(rain bool) []byte {
	// vanilla's enum order: 0 no respawn block, 1 start raining, 2 stop raining, 3 game mode,
	// ..., 7 rain level change
	reason, level := byte(2), float32(0) // stop raining
	if rain {
		reason, level = 1, 1 // start raining
	}
	event := func(typ byte, value float32) []byte {
		return packet(v.playID("minecraft:game_event"), body(func(w *writer) {
			w.u8(typ)
			w.f32(value)
		}))
	}
	return append(event(reason, 0), event(7, level)...)
}

// ---- block entities and signs ----

// blockEntityDataPacket writes one block entity. data is the network NBT compound; nil removes it.
func (v *version) blockEntityDataPacket(x, y, z int, typ string, data []byte) []byte {
	id := v.id("block_entity_type", typ)
	if id < 0 {
		return nil
	}
	return packet(v.playID("minecraft:block_entity_data"), body(func(w *writer) {
		w.position(x, y, z)
		w.varint(id)
		if data == nil {
			w.u8(tagEnd)
		} else {
			w.b = append(w.b, data...)
		}
	}))
}

// signBlockEntityType is the block entity type of the block at a sign's position.
func (w *World) signBlockEntityType(x, y, z int) string {
	if strings.HasSuffix(w.Block(x, y, z).Name(), "hanging_sign") {
		return "hanging_sign"
	}
	return "sign"
}

// nbtCompound encodes an unnamed NBT compound, as network NBT carries block entities.
func nbtCompound(m map[string]any) []byte {
	w := newWriter()
	w.u8(tagCompound)
	nbtCompoundBody(w, m)
	return w.b
}

// signNBT is the client-side NBT of a sign: its two sides and whether it is waxed.
func signNBT(s *Sign) []byte {
	side := func(lines [4]Component) map[string]any {
		msgs := make([]any, len(lines))
		for i, c := range lines {
			msgs[i] = signLine(c)
		}
		color := s.Color
		if color == "" {
			color = "black"
		}
		return map[string]any{"messages": msgs, "color": color, "has_glowing_text": s.Glowing}
	}
	return nbtCompound(map[string]any{
		"front_text": side(s.Front),
		"back_text":  side(s.Back),
		"is_waxed":   s.Waxed,
	})
}

// signLine is one sign line as an NBT text component (a JSON string would show as raw text).
func signLine(c Component) Component {
	if len(c) == 0 {
		return Text("")
	}
	return c
}

// writeChunkBlockEntities writes a chunk's block entities: its signs. A world without signs pays
// only for the length check.
func (w *World) writeChunkBlockEntities(b *writer, cx, cz int32, v *version) {
	if len(w.signs) == 0 {
		b.varint(0)
		return
	}
	type signEntry struct {
		pos  blockPos
		typ  int32
		data []byte
	}
	var entries []signEntry
	for pos, sg := range w.signs {
		if floorDiv16(pos.x) != cx || floorDiv16(pos.z) != cz {
			continue
		}
		typ := v.id("block_entity_type", w.signBlockEntityType(pos.x, pos.y, pos.z))
		if typ < 0 {
			continue
		}
		entries = append(entries, signEntry{pos: pos, typ: typ, data: signNBT(sg)})
	}
	b.varint(int32(len(entries)))
	for _, e := range entries {
		b.u8(byte((e.pos.x&15)<<4 | (e.pos.z & 15)))
		b.i16(int16(e.pos.y))
		b.varint(e.typ)
		b.b = append(b.b, e.data...)
	}
}

// ---- player list display names ----

// playerInfoDisplayNamePacket carries only the display name of one player.
func (v *version) playerInfoDisplayNamePacket(p *Player) []byte {
	return packet(v.playID("minecraft:player_info_update"), body(func(w *writer) {
		w.u8(infoUpdateDisplayName)
		w.varint(1)
		w.uuid(p.uuid)
		writeListName(w, p)
	}))
}

// writeListName writes the optional display name of a player.
func writeListName(w *writer, p *Player) {
	if len(p.listName) == 0 {
		w.bool(false)
		return
	}
	w.bool(true)
	w.b = append(w.b, p.listName.nbt()...)
}

// sidebarKey is the score holder used for the sidebar line at index i. The score makes the
// client order the lines from top to bottom, and stays the same when a line's text changes.
func sidebarKey(i int) string { return "#" + strconv.Itoa(i) }

func sidebarScore(i int) int { return 15 - i }
