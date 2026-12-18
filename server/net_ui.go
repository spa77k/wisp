package server

import (
	"slices"
	"strings"
)

// Network side of titles, the player list, sounds, particles, boss bars, scoreboards, effects,
// attributes, experience, resource packs, time, weather and signs. The packets are built in
// net_ui_packets.go; this file applies them to one player's client and keeps only the parts a
// client would otherwise not know about (names, teams).

// ---- titles ----

func (p *Player) sendTitle(title, subtitle Component, fadeIn, stay, fadeOut int) {
	if title == nil && subtitle == nil {
		return
	}
	v := p.ver
	p.conn.send(v.titlesAnimationPacket(fadeIn, stay, fadeOut))
	if title != nil {
		p.conn.send(v.titleTextPacket(title))
	}
	if subtitle != nil {
		p.conn.send(v.subtitleTextPacket(subtitle))
	}
}

func (p *Player) sendClearTitle() {
	p.conn.send(p.ver.clearTitlesPacket(true))
}

func (p *Player) sendTabList(header, footer Component) {
	if header == nil {
		header = Text("")
	}
	if footer == nil {
		footer = Text("")
	}
	p.conn.send(p.ver.tabListPacket(header, footer))
}

// ---- sounds and particles ----

func (p *Player) sendParticle(pt Particle) {
	if pkt := p.ver.particlePacket(pt); pkt != nil {
		p.conn.send(pkt)
	}
}

// ---- boss bars ----

func (p *Player) sendBossBarAdd(b *BossBar)      { p.conn.send(p.ver.bossBarPacket(0, b)) }
func (p *Player) sendBossBarRemove(b *BossBar)   { p.conn.send(p.ver.bossBarPacket(1, b)) }
func (p *Player) sendBossBarProgress(b *BossBar) { p.conn.send(p.ver.bossBarPacket(2, b)) }
func (p *Player) sendBossBarTitle(b *BossBar)    { p.conn.send(p.ver.bossBarPacket(3, b)) }
func (p *Player) sendBossBarStyle(b *BossBar)    { p.conn.send(p.ver.bossBarPacket(4, b)) }

// ---- sidebar ----

// sendSidebar creates the sidebar or sends only the lines that changed from old.
func (p *Player) sendSidebar(old *sidebarState) {
	cur := p.sidebar
	v := p.ver
	if old == nil {
		p.conn.send(v.objectivePacket(sidebarObjective, 0, cur.title))
		p.conn.send(v.displayObjectivePacket(1, sidebarObjective))
		for i, line := range cur.lines {
			p.conn.send(v.scorePacket(sidebarKey(i), sidebarObjective, sidebarScore(i), line))
		}
		return
	}
	if !sameComponent(old.title, cur.title) {
		p.conn.send(v.objectivePacket(sidebarObjective, 2, cur.title))
	}
	for i := 0; i < max(len(old.lines), len(cur.lines)); i++ {
		switch {
		case i >= len(cur.lines):
			p.conn.send(v.resetScorePacket(sidebarKey(i), sidebarObjective))
		case i >= len(old.lines) || !sameComponent(old.lines[i], cur.lines[i]):
			p.conn.send(v.scorePacket(sidebarKey(i), sidebarObjective, sidebarScore(i), cur.lines[i]))
		}
	}
}

func (p *Player) sendSidebarRemove() {
	v := p.ver
	p.conn.send(v.displayObjectivePacket(1, ""))
	p.conn.send(v.objectivePacket(sidebarObjective, 1, nil))
}

// ---- teams ----

// sameTeamSettings reports whether only the members may differ.
func sameTeamSettings(a, b *Team) bool {
	return sameComponent(a.Prefix, b.Prefix) && sameComponent(a.Suffix, b.Suffix) &&
		strings.EqualFold(a.Color, b.Color) &&
		teamSetting(a.NameTags, nameTagVisibilities) == teamSetting(b.NameTags, nameTagVisibilities) &&
		teamSetting(a.Collision, collisionRules) == teamSetting(b.Collision, collisionRules) &&
		a.FriendlyFire == b.FriendlyFire && a.SeeInvisible == b.SeeInvisible
}

// sendTeam creates a team or sends only what changed from old.
func (p *Player) sendTeam(old, t *Team) {
	v := p.ver
	if old == nil {
		p.conn.send(v.teamPacket(t, 0, t.Members))
		p.joinedTeam(t, t.Members)
		return
	}
	if !sameTeamSettings(old, t) {
		p.conn.send(v.teamPacket(t, 2, nil))
	}
	var added, removed []string
	for _, m := range t.Members {
		if !slicesContains(old.Members, m) {
			added = append(added, m)
		}
	}
	for _, m := range old.Members {
		// the client only removes a member from the team it is in
		if !slicesContains(t.Members, m) && p.teamOf[m] == t.Name {
			removed = append(removed, m)
			delete(p.teamOf, m)
		}
	}
	if len(added) > 0 {
		p.conn.send(v.teamPacket(t, 3, added))
		p.joinedTeam(t, added)
	}
	if len(removed) > 0 {
		p.conn.send(v.teamPacket(t, 4, removed))
	}
}

// joinedTeam records the members the client has just put in a team. As on the client, a member
// is in one team at a time, so it leaves the team it was in.
func (p *Player) joinedTeam(t *Team, members []string) {
	if p.teamOf == nil {
		p.teamOf = map[string]string{}
	}
	for _, m := range members {
		if prev, ok := p.teamOf[m]; ok && prev != t.Name {
			if pt := p.teams[prev]; pt != nil {
				pt.Members = slices.DeleteFunc(pt.Members, func(s string) bool { return s == m })
			}
		}
		p.teamOf[m] = t.Name
	}
}

func slicesContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (p *Player) sendTeamRemove(name string) {
	p.conn.send(p.ver.teamPacket(&Team{Name: name}, 1, nil))
}

// ---- below-name scores ----

func (p *Player) sendBelowName() {
	v := p.ver
	bn := p.belowName
	if bn == nil {
		return
	}
	action := byte(2)
	if !bn.created {
		action = 0
		bn.created = true
	}
	p.conn.send(v.objectivePacket(belowNameObjective, action, bn.title))
	p.conn.send(v.displayObjectivePacket(2, belowNameObjective))
}

func (p *Player) sendBelowNameRemove() {
	v := p.ver
	p.conn.send(v.displayObjectivePacket(2, ""))
	p.conn.send(v.objectivePacket(belowNameObjective, 1, nil))
}

func (p *Player) sendBelowNameScore(holder string, value int) {
	p.conn.send(p.ver.scorePacket(holder, belowNameObjective, value, nil))
}

func (p *Player) sendBelowNameReset(holder string) {
	p.conn.send(p.ver.resetScorePacket(holder, belowNameObjective))
}

// ---- effects, attributes, experience ----

func (p *Player) sendEffect(e PotionEffect) {
	if pkt := p.ver.effectPacket(p.eid, e); pkt != nil {
		p.conn.send(pkt)
	}
}

func (p *Player) sendRemoveEffect(typ string) {
	if pkt := p.ver.removeEffectPacket(p.eid, typ); pkt != nil {
		p.conn.send(pkt)
	}
}

func (p *Player) sendAttribute(name string, base float64) {
	if pkt := p.ver.attributePacket(p.eid, name, base); pkt != nil {
		p.conn.send(pkt)
	}
}

func (p *Player) sendExperience() { p.conn.send(p.ver.experiencePacket(p.xpBar, p.xpLevel)) }

// ---- resource packs ----

func (p *Player) sendResourcePack(id UUID, url, hash string, required bool, prompt Component) {
	p.conn.send(p.ver.resourcePackPushPacket(id, url, hash, required, prompt))
}

// ---- time and weather ----

func (p *Player) sendTime(timeOfDay int64, advance bool) {
	p.conn.send(p.ver.timePacket(p.s.tick, timeOfDay, advance))
}

func (p *Player) sendWeather(rain bool) {
	p.conn.send(p.ver.weatherPacket(rain))
}

// ---- signs ----

// sendBlockEntity sends the block entity at a position (a sign's text) to the players who have
// its chunk; without a sign there it removes the text.
func (w *World) sendBlockEntity(x, y, z int) {
	typ := w.signBlockEntityType(x, y, z)
	var data []byte
	if sg := w.signs[blockPos{x, y, z}]; sg != nil {
		data = signNBT(sg)
	}
	cx, cz := floorDiv16(x), floorDiv16(z)
	w.s.broadcastPacket(func(v *version) []byte {
		return v.blockEntityDataPacket(x, y, z, typ, data)
	}, nil, func(p *Player) bool { return w.inView(p, cx, cz) })
}

// ---- player list display name ----

// SetListName sets the name shown for this player in the player list (the tab list), for
// everyone including players who join later. An empty component shows the player's own name.
func (p *Player) SetListName(c Component) {
	if c.PlainText() == "" {
		c = nil
	}
	if sameComponent(p.listName, c) {
		return
	}
	p.listName = c
	p.s.broadcastPacket(func(v *version) []byte { return v.playerInfoDisplayNamePacket(p) }, nil, nil)
}

// ListName returns the name shown in the player list, or nil for the player's own name.
func (p *Player) ListName() Component { return p.listName }
