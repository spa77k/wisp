package server

// Windows: the 46 slots of a player's own inventory, and a menu's slots with the player's
// inventory after them. The server numbers a player's inventory as in the Slot constants
// (hotbar 0-8, main 9-35, armor 36-39, off hand 40); a client numbers the player's own window
// with the hotbar at 36-44, the armor at 5-8 and the off hand at 45, and a menu's window with
// the menu's slots first and the player's main inventory and hotbar after them.
//
// Every window has a state number, which the client echoes in its clicks; it counts up with
// each change sent.

// playerWindowSlots is the number of slots in a player's own window: a crafting output, a
// 2x2 crafting grid, the four armor slots, 27 main slots, 9 hotbar slots and the off hand.
const playerWindowSlots = 46

// window0Slot maps a player inventory slot to its number in the player's own window.
// Slots outside the ones the server keeps (the crafting grid) map to -1.
func window0Slot(slot int) int {
	switch {
	case slot >= 0 && slot <= 8:
		return 36 + slot
	case slot >= 9 && slot <= 35:
		return slot
	case slot >= SlotHelmet && slot <= SlotBoots:
		return 5 + slot - SlotHelmet
	case slot == SlotOffhand:
		return 45
	}
	return -1
}

// inventorySlot0 maps a slot number of the player's own window back to an inventory slot.
func inventorySlot0(windowSlot int) int {
	switch {
	case windowSlot >= 36 && windowSlot <= 44:
		return windowSlot - 36
	case windowSlot >= 9 && windowSlot <= 35:
		return windowSlot
	case windowSlot >= 5 && windowSlot <= 8:
		return SlotHelmet + windowSlot - 5
	case windowSlot == 45:
		return SlotOffhand
	}
	return -1
}

// slotCount is the number of slots the menu itself has.
func (m *Menu) slotCount() int {
	if m == nil {
		return 0
	}
	if n := nativeMenuSlots(m.Screen); n > 0 {
		return n
	}
	return m.Rows * 9
}

// item returns the stack in one of the menu's slots.
func (m *Menu) item(slot int) ItemStack {
	if m == nil || slot < 0 || slot >= len(m.Items) {
		return ItemStack{}
	}
	return m.Items[slot]
}

// setItem puts a stack in one of the menu's slots.
func (m *Menu) setItem(slot int, s ItemStack) {
	if m == nil || slot < 0 || slot >= m.slotCount() {
		return
	}
	for len(m.Items) <= slot {
		m.Items = append(m.Items, ItemStack{})
	}
	if s.IsEmpty() {
		s = ItemStack{}
	}
	m.Items[slot] = s
}

// windowSlot maps a player inventory slot to its place in the menu's window.
func (m *Menu) windowSlot(slot int) int {
	size := m.slotCount()
	switch {
	case slot >= 9 && slot <= 35:
		return size + slot - 9
	case slot >= 0 && slot <= 8:
		return size + 27 + slot
	}
	return -1
}

// inventorySlot maps a place in the menu's window after the menu's own slots back to a
// player inventory slot.
func (m *Menu) inventorySlot(windowSlot int) int {
	size := m.slotCount()
	switch {
	case windowSlot >= size && windowSlot < size+27:
		return 9 + windowSlot - size
	case windowSlot >= size+27 && windowSlot < size+36:
		return windowSlot - size - 27
	}
	return -1
}

func (m *Menu) addViewer(p *Player) {
	if m.viewers == nil {
		m.viewers = map[*Player]struct{}{}
	}
	m.viewers[p] = struct{}{}
}

func (m *Menu) removeViewer(p *Player) {
	delete(m.viewers, p)
}

// openWindow is the window id the player's client knows: 0 for its own inventory.
func (p *Player) openWindow() int32 {
	if p.menu != nil {
		return int32(p.windowID)
	}
	return 0
}

// windowSlotOf maps an inventory slot to the window the player has open.
func (p *Player) windowSlotOf(slot int) int {
	if p.menu != nil {
		return p.menu.windowSlot(slot)
	}
	return window0Slot(slot)
}

// windowItems is what the window the player has open holds, in window slot order.
func (p *Player) windowItems() []ItemStack {
	inv := p.inv
	if m := p.menu; m != nil {
		size := m.slotCount()
		out := make([]ItemStack, size+36)
		for i := 0; i < size; i++ {
			out[i] = m.item(i)
		}
		for i := 0; i < 27; i++ {
			out[size+i] = inv.slots[SlotMain0+i]
		}
		for i := 0; i < 9; i++ {
			out[size+27+i] = inv.slots[i]
		}
		return out
	}
	out := make([]ItemStack, playerWindowSlots)
	for i := 0; i <= 8; i++ {
		out[36+i] = inv.slots[i]
	}
	for i := 9; i <= 35; i++ {
		out[i] = inv.slots[i]
	}
	for i := 0; i < 4; i++ {
		out[5+i] = inv.slots[SlotHelmet+i]
	}
	out[45] = inv.slots[SlotOffhand]
	return out
}

// sendContainerContent sends the whole window the player has open, with the state number and
// the item on the cursor.
func (p *Player) sendContainerContent() {
	if p.conn == nil {
		return
	}
	p.inv.state++
	p.conn.send(p.ver.containerContentPacket(p.openWindow(), p.inv.state, p.windowItems(), p.inv.cursor))
}

// sendCursor sends only the item the player carries on the cursor.
func (p *Player) sendCursor() {
	if p.conn == nil {
		return
	}
	p.conn.send(p.ver.setCursorItemPacket(p.inv.cursor))
}

// ---- packets ----

func (v *version) openScreenPacket(windowID int, kind int32, title Component) []byte {
	return packet(v.playID("minecraft:open_screen"), body(func(w *writer) {
		w.varint(int32(windowID))
		w.varint(kind)
		w.b = append(w.b, title.nbt()...)
	}))
}

func (v *version) containerContentPacket(windowID, state int32, slots []ItemStack, carried ItemStack) []byte {
	return packet(v.playID("minecraft:container_set_content"), body(func(w *writer) {
		w.varint(windowID)
		w.varint(state)
		w.varint(int32(len(slots)))
		for _, s := range slots {
			v.writeItem(w, s)
		}
		v.writeItem(w, carried)
	}))
}

func (v *version) containerSetSlotPacket(windowID, state int32, slot int, s ItemStack) []byte {
	return packet(v.playID("minecraft:container_set_slot"), body(func(w *writer) {
		w.varint(windowID)
		w.varint(state)
		w.i16(int16(slot))
		v.writeItem(w, s)
	}))
}

func (v *version) containerClosePacket(windowID int) []byte {
	return packet(v.playID("minecraft:container_close"), body(func(w *writer) {
		w.varint(int32(windowID))
	}))
}

func (v *version) setCursorItemPacket(s ItemStack) []byte {
	return packet(v.playID("minecraft:set_cursor_item"), body(func(w *writer) {
		v.writeItem(w, s)
	}))
}

func (v *version) setHeldSlotPacket(slot int) []byte {
	return packet(v.playID("minecraft:set_held_slot"), body(func(w *writer) { w.u8(byte(slot)) }))
}

func (v *version) cooldownPacket(group string, ticks int) []byte {
	return packet(v.playID("minecraft:cooldown"), body(func(w *writer) {
		w.str(group)
		w.varint(int32(ticks))
	}))
}

// equipmentPacketAll is the Set Equipment packet for all six equipment slots.
func (v *version) equipmentPacketAll(eid int32, slots [6]ItemStack) []byte {
	return packet(v.playID("minecraft:set_equipment"), body(func(w *writer) {
		w.varint(eid)
		for i, s := range slots {
			b := byte(i)
			if i < len(slots)-1 {
				b |= 0x80 // another slot follows
			}
			w.u8(b)
			v.writeItem(w, s)
		}
	}))
}

func nativeMenuSlots(screen string) int {
	switch screen {
	case "furnace", "smoker", "blast_furnace":
		return 3
	case "hopper", "brewing_stand":
		return 5
	case "generic_3x3", "crafter_3x3":
		return 9
	case "shulker_box":
		return 27
	}
	return 0
}
