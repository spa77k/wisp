package server

import "strconv"

// Network side of items, inventories and menus: writing item stacks, sending a player's
// inventory and the menu they have open, sending equipment to the players who see them, and
// handling the clicks, closes and hotbar changes clients send back.

// itemKnown reports whether every supported version knows the item (26.4's item registry is
// the one the server's own item ids come from).
func itemKnown(name string) bool { return defaultVersion.id("item", name) >= 0 }

// sendInventorySlot sends one slot of the player's inventory to the player, in the window they
// have open (their own, with slot numbers 36-44 for the hotbar, 5-8 for armor and 45 for the
// off hand, or the menu, where the inventory sits after the menu's own slots).
func (p *Player) sendInventorySlot(slot int) {
	if p.conn == nil {
		return
	}
	windowSlot := p.windowSlotOf(slot)
	if windowSlot < 0 {
		return
	}
	p.inv.state++
	p.conn.send(p.ver.containerSetSlotPacket(p.openWindow(), p.inv.state, windowSlot, p.inv.Item(slot)))
}

// sendInventory sends every slot of the window the player has open, with the item on the
// cursor.
func (p *Player) sendInventory() {
	if p.conn == nil {
		return
	}
	p.sendContainerContent()
}

// sendHeldSlot tells the player which hotbar slot is selected.
func (p *Player) sendHeldSlot() {
	if p.conn == nil {
		return
	}
	p.conn.send(p.ver.setHeldSlotPacket(p.inv.held))
}

// equipmentChanged shows this player's hands and armor to the other players who can see them.
func (p *Player) equipmentChanged() {
	if p.conn == nil || !p.online {
		return
	}
	slots := p.equipment()
	p.s.broadcastPacket(func(v *version) []byte {
		return v.equipmentPacketAll(p.eid, slots)
	}, p, nil)
}

// equipment is what others see the player holding and wearing.
func (p *Player) equipment() [6]ItemStack {
	inv := p.inv
	return [6]ItemStack{
		inv.slots[inv.held], // main hand
		inv.slots[SlotOffhand],
		inv.slots[SlotBoots],  // feet
		inv.slots[SlotLegs],   // legs
		inv.slots[SlotChest],  // chest
		inv.slots[SlotHelmet], // head
	}
}

// sendOpenMenu shows the player's open menu: the window, then its items.
func (p *Player) sendOpenMenu() {
	m := p.menu
	if m == nil || p.conn == nil {
		return
	}
	title := m.Title
	if title == nil {
		title = Text("")
	}
	p.inv.state = 0
	screen := m.Screen
	if nativeMenuSlots(screen) == 0 {
		screen = "generic_9x" + strconv.Itoa(m.Rows)
	}
	p.conn.send(p.ver.openScreenPacket(p.windowID, p.ver.id("menu", screen), title))
	p.sendContainerContent()
}

// sendMenuItems sends the items of the open menu again; call it after changing them.
func (p *Player) sendMenuItems() {
	if p.menu == nil || p.conn == nil {
		return
	}
	p.sendContainerContent()
}

// sendCloseMenu tells the player the window is gone.
func (p *Player) sendCloseMenu() {
	if p.conn == nil || p.windowID == 0 {
		return
	}
	p.conn.send(p.ver.containerClosePacket(p.windowID))
}

// sendCooldown shows the cooldown overlay on an item type for ticks.
func (p *Player) sendCooldown(t ItemType, ticks int) {
	if p.conn == nil || t.IsAir() {
		return
	}
	p.conn.send(p.ver.cooldownPacket("minecraft:"+t.Name(), ticks))
}

// writeItem writes s in this version's item stack (slot) format, components included.
// Other network files use it for item entities, equipment and particles.
func (v *version) writeItem(w *writer, s ItemStack) {
	if s.IsEmpty() {
		w.varint(0)
		return
	}
	id := v.id("item", s.Type.name)
	if id < 0 {
		w.varint(0)
		return
	}
	count := min(max(s.Count, 1), 99)
	w.varint(int32(count))
	w.varint(id)
	components := v.itemComponents(s)
	w.varint(int32(len(components))) // added
	w.varint(0)                      // removed
	for _, c := range components {
		w.varint(c.id)
		c.write(w)
	}
}

// equipmentPacket is the Set Equipment packet showing s in an equipment slot of entity eid
// (slot: 0 main hand, 1 off hand, 2 feet, 3 legs, 4 chest, 5 head, as in vanilla).
func (v *version) equipmentPacket(eid int32, slot int, s ItemStack) []byte {
	return packet(v.playID("minecraft:set_equipment"), body(func(w *writer) {
		w.varint(eid)
		w.i8(int8(slot))
		v.writeItem(w, s)
	}))
}
