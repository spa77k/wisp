package server

import "math"

// Player state and effects beyond movement and chat: health, hunger, potion effects,
// attributes, titles, boss bars, sounds, particles, scoreboards, visibility and resource packs.
//
// The server applies no rules of its own here: it does not deal fall damage, regenerate health,
// drain hunger or kill a player at 0 health. Modules decide (see the handlers in module.go).

// playerState is the part of Player added for gameplay. It is embedded in Player.
type playerState struct {
	inv      *Inventory
	menu     *Menu
	windowID int

	health, maxHealth float32
	food              int
	saturation        float32
	xpLevel           int
	xpBar             float32
	dead              bool

	sneaking, sprinting bool
	onGround            bool
	fallDistance        float64
	flying, allowFlight bool
	flySpeed            float32

	effects          map[string]PotionEffect
	attributes       map[string]float64
	hidden           map[int32]bool // players this player cannot see
	bossBars         map[*BossBar]bool
	sidebar          *sidebarState
	teams            map[string]*Team  // the teams this player's client knows
	teamOf           map[string]string // member -> the team it is in on this player's client
	belowName        *belowNameState
	cameraEID        int32   // 0 when the camera is the player
	usingSince       int64   // tick the player started using an item (bow, food), 0 when not using
	usingHand        Hand    // the hand holding the item in use
	usingItem        string  // the type of the item in use
	velX, velY, velZ float64 // the last movement per tick, from the client's moves
	moveTick         int64
	fireTicks        int
	Data             any // free for modules

	// what was shown, kept only on test servers
	titles, actionBars, sounds []string

	// the name shown in the player list, nil for the player's own name (see SetListName)
	listName Component
}

func plainOrEmpty(c Component) string {
	if c == nil {
		return ""
	}
	return c.PlainText()
}

func (p *Player) initState() {
	p.inv = &Inventory{p: p}
	p.health, p.maxHealth = 20, 20
	p.food, p.saturation = 20, 5
	p.flySpeed = 0.05
}

// Inventory returns the player's inventory.
func (p *Player) Inventory() *Inventory { return p.inv }

// Health returns the player's health (0-MaxHealth).
func (p *Player) Health() float32 { return p.health }

// MaxHealth returns the player's maximum health (20 by default).
func (p *Player) MaxHealth() float32 { return p.maxHealth }

// SetHealth sets the health, clamped to 0-MaxHealth. Setting 0 does not kill the player;
// modules handle death (see Player.ShowDeathScreen and Player.Respawn).
func (p *Player) SetHealth(h float32) {
	if isNaN32(h) {
		return
	}
	p.health = min(max(h, 0), p.maxHealth)
	p.sendHealth()
}

// SetMaxHealth changes the maximum health (the max_health attribute).
func (p *Player) SetMaxHealth(h float32) {
	if !finite32(h) {
		return
	}
	if h < 1 {
		h = 1
	}
	p.maxHealth = h
	p.SetAttribute("max_health", float64(h))
	if p.health > h {
		p.SetHealth(h)
	}
}

// Food returns the hunger level (0-20).
func (p *Player) Food() int { return p.food }

// SetFood sets the hunger level and saturation.
func (p *Player) SetFood(food int, saturation float32) {
	if !finite32(saturation) {
		saturation = p.saturation
	}
	p.food, p.saturation = min(max(food, 0), 20), saturation
	p.sendHealth()
}

// SetExperience sets the level number and the bar (0-1) shown above the hotbar.
func (p *Player) SetExperience(level int, bar float32) {
	if isNaN32(bar) {
		bar = p.xpBar
	}
	p.xpLevel, p.xpBar = level, min(max(bar, 0), 1)
	p.sendExperience()
}

// Damage shows the player being hurt (red flash, sound, tilt) and lowers health by amount.
// source, when not nil, is the attacker shown in the hurt animation. It returns the new health.
// It does not apply armor, knockback or death: modules do.
func (p *Player) Damage(amount float32, source *Player) float32 {
	if isNaN32(amount) {
		return p.health
	}
	p.SetHealth(p.health - amount)
	p.sendHurt(source)
	return p.health
}

func isNaN32(f float32) bool { return math.IsNaN(float64(f)) }

// finite32 reports whether f is neither NaN nor infinite.
func finite32(f float32) bool {
	return !math.IsNaN(float64(f)) && !math.IsInf(float64(f), 0)
}

// ShowDeathScreen shows the "You died!" screen with a message. The player stays until Respawn.
func (p *Player) ShowDeathScreen(msg Component) {
	p.dead = true
	p.sendDeathScreen(msg)
}

// Dead reports whether the death screen is shown.
func (p *Player) Dead() bool { return p.dead }

// Respawn brings the player back at loc with full health and food, as the vanilla respawn does.
func (p *Player) Respawn(loc Location) {
	p.dead = false
	p.health, p.food, p.saturation = p.maxHealth, 20, 5
	p.fallDistance = 0
	p.sendRespawn()
	p.Teleport(loc)
	p.sendHealth()
}

// Saturation returns the food saturation.
func (p *Player) Saturation() float32 { return p.saturation }

// Velocity returns the player's movement in blocks per tick, from the client's last move
// (zero when the player has not moved in the last tick).
func (p *Player) Velocity() (vx, vy, vz float64) {
	if p.s.tick-p.moveTick > 1 {
		return 0, 0, 0
	}
	return p.velX, p.velY, p.velZ
}

// EyeLocation returns the position of the player's eyes (1.62 above the feet, 1.27 when
// sneaking) with the player's facing.
func (p *Player) EyeLocation() Location {
	h := 1.62
	if p.sneaking {
		h = 1.27
	}
	return Location{X: p.x, Y: p.y + h, Z: p.z, Yaw: p.yaw, Pitch: p.pitch}
}

// SetFireTicks shows the player burning for ticks (0 puts the fire out). The server deals no
// fire damage; modules do.
func (p *Player) SetFireTicks(ticks int) {
	was := p.fireTicks > 0
	p.fireTicks = max(ticks, 0)
	if was != (p.fireTicks > 0) {
		p.metaChanged()
	}
}

// FireTicks returns the remaining burning ticks.
func (p *Player) FireTicks() int { return p.fireTicks }

// Sneaking reports whether the player is sneaking.
func (p *Player) Sneaking() bool { return p.sneaking }

// Sprinting reports whether the player is sprinting.
func (p *Player) Sprinting() bool { return p.sprinting }

// OnGround reports whether the client says the player stands on the ground.
func (p *Player) OnGround() bool { return p.onGround }

// FallDistance returns how far the player has fallen since last on the ground (or since
// ResetFallDistance), from the client's movement.
func (p *Player) FallDistance() float64 { return p.fallDistance }

// ResetFallDistance sets the fall distance to 0.
func (p *Player) ResetFallDistance() { p.fallDistance = 0 }

// SetVelocity pushes the player (blocks per tick), e.g. for knockback or a launch pad.
func (p *Player) SetVelocity(vx, vy, vz float64) { p.sendVelocity(vx, vy, vz) }

// SetAllowFlight lets the player fly (double jump in survival); flying makes them fly now.
func (p *Player) SetAllowFlight(allow, flying bool) {
	p.allowFlight = allow
	p.flying = p.mode == Spectator || flying && p.canFly()
	p.sendAbilities()
}

// canFly reports whether the player may fly: allowed to, or in creative or spectator.
func (p *Player) canFly() bool {
	return p.allowFlight || p.mode == Creative || p.mode == Spectator
}

// Flying reports whether the player is flying.
func (p *Player) Flying() bool { return p.flying }

// SetFlySpeed sets the flying speed (0.05 by default).
func (p *Player) SetFlySpeed(v float32) { p.flySpeed = v; p.sendAbilities() }

// PotionEffect is an active effect.
type PotionEffect struct {
	Type      string // e.g. "speed", "invisibility", "slowness", "blindness"
	Amplifier int    // 0 is level I
	Duration  int    // ticks, or -1 for infinite
	Particles bool
	Icon      bool
}

// AddEffect gives the player an effect (replacing one of the same type). The server does not
// apply the effect itself; the client does (speed, jump boost, blindness, invisibility...).
func (p *Player) AddEffect(e PotionEffect) {
	if p.effects == nil {
		p.effects = map[string]PotionEffect{}
	}
	e.Type = trimNamespace(e.Type)
	p.effects[e.Type] = e
	p.sendEffect(e)
	if e.Type == "invisibility" || e.Type == "glowing" {
		p.metaChanged()
	}
}

// RemoveEffect removes an effect.
func (p *Player) RemoveEffect(typ string) {
	typ = trimNamespace(typ)
	if _, ok := p.effects[typ]; !ok {
		return
	}
	delete(p.effects, typ)
	p.sendRemoveEffect(typ)
	if typ == "invisibility" || typ == "glowing" {
		p.metaChanged()
	}
}

// ClearEffects removes every effect.
func (p *Player) ClearEffects() {
	for t := range p.effects {
		p.RemoveEffect(t)
	}
}

// Effect returns an active effect.
func (p *Player) Effect(typ string) (PotionEffect, bool) {
	e, ok := p.effects[trimNamespace(typ)]
	return e, ok
}

// tickEffects counts effect and fire durations down; called once per tick by the loop.
func (p *Player) tickEffects() {
	if p.fireTicks > 0 {
		p.SetFireTicks(p.fireTicks - 1)
	}
	for t, e := range p.effects {
		if e.Duration < 0 {
			continue
		}
		e.Duration--
		if e.Duration <= 0 {
			p.RemoveEffect(t)
		} else {
			p.effects[t] = e
		}
	}
}

// SetAttribute sets an attribute's base value, e.g. "movement_speed" (0.1 by default),
// "attack_speed", "jump_strength", "scale", "gravity", "max_health".
func (p *Player) SetAttribute(name string, base float64) {
	if p.attributes == nil {
		p.attributes = map[string]float64{}
	}
	name = trimNamespace(name)
	p.attributes[name] = base
	p.sendAttribute(name, base)
}

// ResetAttribute returns an attribute to its default.
func (p *Player) ResetAttribute(name string) {
	name = trimNamespace(name)
	delete(p.attributes, name)
	p.sendAttribute(name, defaultAttribute(name))
}

// Attribute returns an attribute's base value.
func (p *Player) Attribute(name string) float64 {
	name = trimNamespace(name)
	if v, ok := p.attributes[name]; ok {
		return v
	}
	return defaultAttribute(name)
}

func defaultAttribute(name string) float64 {
	switch name {
	case "movement_speed":
		return 0.1
	case "attack_speed":
		return 4
	case "jump_strength":
		return 0.42
	case "scale":
		return 1
	case "gravity":
		return 0.08
	case "max_health":
		return 20
	case "attack_damage":
		return 1
	case "safe_fall_distance":
		return 3
	case "fall_damage_multiplier":
		return 1
	}
	return 0
}

// SendTitle shows a title and subtitle. Times are in ticks.
func (p *Player) SendTitle(title, subtitle Component, fadeIn, stay, fadeOut int) {
	if p.messages != nil {
		p.titles = append(p.titles, plainOrEmpty(title)+"|"+plainOrEmpty(subtitle))
	}
	p.sendTitle(title, subtitle, fadeIn, stay, fadeOut)
}

// ClearTitle removes the title.
func (p *Player) ClearTitle() { p.sendClearTitle() }

// SetTabList sets the header and footer of the player list.
func (p *Player) SetTabList(header, footer Component) { p.sendTabList(header, footer) }

// PlaySound plays a sound to this player at a position. name is a sound event such as
// "entity.experience_orb.pickup"; category is "master", "music", "record", "weather", "block",
// "hostile", "neutral", "player", "ambient" or "voice".
func (p *Player) PlaySound(name, category string, x, y, z float64, volume, pitch float32) {
	short := trimNamespace(name)
	p.recordSound(short)
	p.conn.send(p.ver.soundPacket(short, category, x, y, z, volume, pitch))
}

// recordSound notes a sound played to a test player (see TestServer).
func (p *Player) recordSound(name string) {
	if p.messages != nil {
		p.sounds = append(p.sounds, name)
	}
}

// PlaySoundHere plays a sound at the player's position in the "master" category.
func (p *Player) PlaySoundHere(name string, volume, pitch float32) {
	p.PlaySound(name, "master", p.x, p.y, p.z, volume, pitch)
}

// Particle describes particles to show.
type Particle struct {
	Name       string // e.g. "flame", "happy_villager", "block", "dust", "explosion"
	X, Y, Z    float64
	DX, DY, DZ float32 // spread
	Speed      float32
	Count      int
	Block      BlockState // for "block", "block_marker", "falling_dust"
	Color      int32      // for "dust" (0xRRGGBB)
	Size       float32    // for "dust"
	Item       ItemStack  // for "item"
	Force      bool       // show from far away
}

// SpawnParticle shows particles to this player.
func (p *Player) SpawnParticle(pt Particle) { p.sendParticle(pt) }

// SetItemCooldown shows the cooldown overlay on an item type for ticks.
func (p *Player) SetItemCooldown(t ItemType, ticks int) { p.sendCooldown(t, ticks) }

// HidePlayer stops this player from seeing other (its body; it stays in the player list).
func (p *Player) HidePlayer(other *Player) {
	if other == p || p.hidden[other.eid] {
		return
	}
	saw := p.seesBody(other)
	if p.hidden == nil {
		p.hidden = map[int32]bool{}
	}
	p.hidden[other.eid] = true
	if saw {
		p.sendHidePlayer(other)
	}
}

// ShowPlayer undoes HidePlayer.
func (p *Player) ShowPlayer(other *Player) {
	if !p.hidden[other.eid] {
		return
	}
	delete(p.hidden, other.eid)
	if p.seesBody(other) {
		p.sendShowPlayer(other)
	}
}

// seesBody reports whether this player's client is sent other's body. As in vanilla, a
// spectator's body is shown only to other spectators.
func (p *Player) seesBody(other *Player) bool {
	return other != p && !p.hidden[other.eid] && (other.mode != Spectator || p.mode == Spectator)
}

// forgetPlayer drops what the others keep about a player who left: whether they hide it,
// the score below its name, and the entities shown to it, shown only to it or hidden from it.
func (s *Server) forgetPlayer(p *Player) {
	for _, o := range s.players {
		delete(o.hidden, p.eid)
		if o.belowName != nil {
			if _, ok := o.belowName.scores[p.name]; ok {
				delete(o.belowName.scores, p.name)
				o.sendBelowNameReset(p.name)
			}
		}
	}
	for _, e := range s.world.entities {
		delete(e.viewers, p.eid)
		delete(e.hiddenFrom, p.eid)
		if e.seen[p] {
			delete(e.seen, p)
			if len(e.seen) == 0 {
				e.seen = nil
			}
		}
	}
}

// CanSee reports whether this player sees other.
func (p *Player) CanSee(other *Player) bool { return !p.hidden[other.eid] }

// SetCamera makes a spectator see through another player's eyes; nil returns the camera.
func (p *Player) SetCamera(target *Player) {
	if target == nil || target == p {
		p.cameraEID = 0
		p.sendCamera(p.eid)
		return
	}
	p.cameraEID = target.eid
	p.sendCamera(target.eid)
}

// SpectatorTarget returns the player whose eyes this player looks through (see SetCamera;
// spectators also get there by clicking a player), or nil.
func (p *Player) SpectatorTarget() *Player {
	if p.cameraEID == 0 || p.cameraEID == p.eid {
		return nil
	}
	return p.s.players[p.cameraEID]
}

// SendResourcePack asks the client to load a resource pack. hash is the SHA-1 in hex.
func (p *Player) SendResourcePack(id UUID, url, hash string, required bool, prompt Component) {
	p.sendResourcePack(id, url, hash, required, prompt)
}

// SetTime sets the time of day this player sees (0-24000) and whether it advances.
func (p *Player) SetTime(timeOfDay int64, advance bool) { p.sendTime(timeOfDay, advance) }

// SetWeather shows rain (or clear sky) to this player.
func (p *Player) SetWeather(rain bool) { p.sendWeather(rain) }

// SwingArm shows this player's arm swinging to everyone else.
func (p *Player) SwingArm() { p.sendSwing() }

// UsingItemTicks returns how long the player has been using an item (drawing a bow, eating),
// or 0 when not using one.
func (p *Player) UsingItemTicks() int {
	if p.usingSince == 0 {
		return 0
	}
	return int(p.s.tick - p.usingSince)
}

// UsingItem returns the hand the player is using an item with (drawing a bow, raising a shield,
// eating) and the item now in that hand. ok is false when the player is not using an item.
func (p *Player) UsingItem() (hand Hand, item ItemStack, ok bool) {
	if p.usingSince == 0 {
		return MainHand, ItemStack{}, false
	}
	return p.usingHand, p.itemIn(p.usingHand), true
}

// StopUsingItem ends the use of an item without releasing it (no ReleaseItemHandler call), as
// a shield does when an axe disables it, and makes the player's client stop using it too.
func (p *Player) StopUsingItem() {
	if p.usingSince == 0 {
		return
	}
	p.stopUsing()
	if p.conn != nil {
		p.conn.send(p.ver.livingFlagsPacket(p))
	}
}

// itemIn returns the item in a hand.
func (p *Player) itemIn(hand Hand) ItemStack {
	if hand == OffHand {
		return p.inv.Item(SlotOffhand)
	}
	return p.inv.Held()
}

// startUsing starts the use of the item in a hand when it is used over time.
func (p *Player) startUsing(hand Hand) {
	if p.usingSince != 0 || !usesOverTime(p.itemIn(hand)) {
		return
	}
	p.usingSince, p.usingHand, p.usingItem = p.s.tick, hand, p.itemIn(hand).Type.Name()
	p.metaChanged()
}

// stopUsing forgets the item in use and shows the others that it is lowered.
func (p *Player) stopUsing() {
	if p.usingSince == 0 {
		return
	}
	p.usingSince = 0
	p.metaChanged()
}

// BossBar is a bar at the top of the screen, shown to the players added to it.
type BossBar struct {
	id       UUID
	title    Component
	progress float32
	color    string // pink, blue, red, green, yellow, purple, white
	style    string // progress, notched_6, notched_10, notched_12, notched_20
	players  map[*Player]bool
	sent     Component // a copy of the title as last sent
}

// NewBossBar creates a boss bar. It is shown to nobody until AddPlayer.
func NewBossBar(title Component, progress float32, color, style string) *BossBar {
	return &BossBar{id: randomUUID(), title: title, progress: progress, color: color, style: style,
		players: map[*Player]bool{}, sent: cloneComponent(title)}
}

// AddPlayer shows the bar to a player.
func (b *BossBar) AddPlayer(p *Player) {
	if !p.online || b.players[p] {
		return
	}
	b.players[p] = true
	if p.bossBars == nil {
		p.bossBars = map[*BossBar]bool{}
	}
	p.bossBars[b] = true
	p.sendBossBarAdd(b)
}

// RemovePlayer hides the bar from a player.
func (b *BossBar) RemovePlayer(p *Player) {
	if !b.players[p] {
		return
	}
	delete(b.players, p)
	delete(p.bossBars, b)
	p.sendBossBarRemove(b)
}

// RemoveAll hides the bar from everyone.
func (b *BossBar) RemoveAll() {
	for p := range b.players {
		b.RemovePlayer(p)
	}
}

// Players returns who sees the bar.
func (b *BossBar) Players() []*Player {
	out := make([]*Player, 0, len(b.players))
	for p := range b.players {
		out = append(out, p)
	}
	return out
}

// SetTitle changes the text.
func (b *BossBar) SetTitle(c Component) {
	b.title = c
	if sameComponent(c, b.sent) {
		return
	}
	b.sent = cloneComponent(c)
	b.send(3)
}

// SetProgress changes the fill (0-1).
func (b *BossBar) SetProgress(v float32) {
	v = min(max(v, 0), 1)
	if v == b.progress {
		return
	}
	b.progress = v
	b.send(2)
}

// SetStyle changes the color and style.
func (b *BossBar) SetStyle(color, style string) {
	if color == b.color && style == b.style {
		return
	}
	b.color, b.style = color, style
	b.send(4)
}

// send sends a boss bar action to everyone who sees the bar, built once per version.
func (b *BossBar) send(action int) {
	var pv perVersion
	for p := range b.players {
		pv.send(p, func(v *version) []byte { return v.bossBarPacket(action, b) })
	}
}

// Title returns the text.
func (b *BossBar) Title() Component { return b.title }

// Progress returns the fill.
func (b *BossBar) Progress() float32 { return b.progress }

// Color returns the color.
func (b *BossBar) Color() string { return b.color }

type sidebarState struct {
	title Component
	lines []Component
}

// SetSidebar shows a scoreboard sidebar with lines from top to bottom (at most 15).
// Calling it again updates the shown lines. A nil title removes the sidebar.
func (p *Player) SetSidebar(title Component, lines []Component) {
	if len(lines) > 15 {
		lines = lines[:15]
	}
	if title == nil {
		if p.sidebar != nil {
			p.sidebar = nil
			p.sendSidebarRemove()
		}
		return
	}
	old := p.sidebar
	p.sidebar = &sidebarState{title: title, lines: append([]Component(nil), lines...)}
	p.sendSidebar(old)
}

// Team is a scoreboard team as seen by one player's client: it colors names and controls
// name tags and collisions of its members.
type Team struct {
	Name         string
	Prefix       Component
	Suffix       Component
	Color        string // a named color such as "red"; "" for none
	NameTags     string // "always", "never", "hideForOtherTeams", "hideForOwnTeam"
	Collision    string // "always", "never", "pushOtherTeams", "pushOwnTeam"
	FriendlyFire bool
	SeeInvisible bool     // members see invisible teammates
	Members      []string // player names (or entity UUID strings)
}

// SetTeam creates or updates a team on this player's client.
func (p *Player) SetTeam(t Team) {
	if p.teams == nil {
		p.teams = map[string]*Team{}
	}
	old := p.teams[t.Name]
	nt := t
	nt.Members = append([]string(nil), t.Members...)
	p.teams[t.Name] = &nt
	p.sendTeam(old, &nt)
}

// Teams returns the names of the teams on this player's client.
func (p *Player) Teams() []string {
	out := make([]string, 0, len(p.teams))
	for n := range p.teams {
		out = append(out, n)
	}
	return out
}

// ClearTeams removes every team from this player's client.
func (p *Player) ClearTeams() {
	for n := range p.teams {
		p.RemoveTeam(n)
	}
}

// RemoveTeam removes a team from this player's client.
func (p *Player) RemoveTeam(name string) {
	t, ok := p.teams[name]
	if !ok {
		return
	}
	for _, m := range t.Members {
		if p.teamOf[m] == name {
			delete(p.teamOf, m)
		}
	}
	delete(p.teams, name)
	p.sendTeamRemove(name)
}

type belowNameState struct {
	title   Component
	scores  map[string]int
	created bool // the objective was sent to the client
}

// SetBelowName shows a number below the name tags of other players on this player's client,
// such as health. title is the label (e.g. "❤"); nil removes it.
func (p *Player) SetBelowName(title Component) {
	if title == nil {
		if p.belowName != nil {
			p.belowName = nil
			p.sendBelowNameRemove()
		}
		return
	}
	if p.belowName == nil {
		p.belowName = &belowNameState{scores: map[string]int{}}
	}
	p.belowName.title = title
	p.sendBelowName()
}

// SetBelowNameScore sets the number shown below holder's name on this player's client.
func (p *Player) SetBelowNameScore(holder string, value int) {
	if p.belowName == nil {
		return
	}
	if prev, ok := p.belowName.scores[holder]; ok && prev == value {
		return
	}
	p.belowName.scores[holder] = value
	p.sendBelowNameScore(holder, value)
}

// Profile returns the player's profile with the skin textures the client or Velocity sent.
func (p *Player) Profile() Profile {
	pr := Profile{Name: p.name, UUID: p.uuid}
	for _, q := range p.props {
		if q.Name == "textures" {
			pr.Textures = q.Value
		}
	}
	return pr
}
