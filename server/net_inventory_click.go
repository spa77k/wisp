package server

import "strings"

// Clicks in windows. A menu that does not store items only reports clicks and keeps its own
// contents; a storage menu is a real container, and its clicks are applied here with the same
// rules the vanilla server uses (taking, stacking, shift-clicking, dragging, number keys,
// middle click, dropping), then sent back to everyone who has it open.
//
// The player's own inventory is handled the same way, but nothing changes unless a module
// allows the click (see InventoryClickHandler).

// The kinds of click in a container_click packet.
const (
	clickPickup = iota
	clickQuickMove
	clickSwap
	clickClone
	clickThrow
	clickQuickCraft
	clickPickupAll
)

// The buttons of a drag (quick craft): three start, add and end buttons for each button.
const (
	dragLeftStart   = 0
	dragLeftAdd     = 1
	dragLeftEnd     = 2
	dragRightStart  = 4
	dragRightAdd    = 5
	dragRightEnd    = 6
	dragMiddleStart = 8
	dragMiddleAdd   = 9
	dragMiddleEnd   = 10
)

// clickPacket is a container_click as the client sent it.
type clickPacket struct {
	windowID int32
	state    int32
	slot     int
	button   int
	mode     int32
}

// clickTypeOf maps a click to the kind modules see.
func clickTypeOf(c clickPacket) (ClickType, int) {
	switch c.mode {
	case clickPickup:
		if c.slot < 0 {
			return ClickOutside, c.button
		}
		if c.button == 1 {
			return ClickRight, 1
		}
		return ClickLeft, 0
	case clickQuickMove:
		if c.button == 1 {
			return ClickShiftRight, 1
		}
		return ClickShiftLeft, 0
	case clickSwap:
		if c.button == 40 {
			return ClickOffhand, 40
		}
		return ClickNumberKey, c.button
	case clickClone:
		return ClickMiddle, c.button
	case clickThrow:
		if c.slot < 0 {
			return ClickOutside, c.button
		}
		if c.button == 1 {
			return ClickDropAll, 1
		}
		return ClickDrop, 0
	case clickQuickCraft:
		return ClickDrag, c.button
	case clickPickupAll:
		return ClickDouble, c.button
	}
	return ClickLeft, 0
}

// normStack turns a stack with no count into an empty slot.
func normStack(s ItemStack) ItemStack {
	if s.IsEmpty() || s.Count <= 0 {
		return ItemStack{}
	}
	if s.Count > 99 {
		s.Count = 99
	}
	return s
}

// sameStack reports whether two stacks hold the same item with the same data and count.
func sameStack(a, b ItemStack) bool {
	if a.IsEmpty() || b.IsEmpty() {
		return a.IsEmpty() == b.IsEmpty()
	}
	return a.Count == b.Count && a.Similar(b)
}

// validWindowSlot reports whether the window slot belongs to a part of the window the server
// keeps (the player's own window has a crafting grid the server does not model).
func (p *Player) validWindowSlot(slot int) bool {
	if slot < 0 {
		return false
	}
	if m := p.menu; m != nil {
		return slot < m.slotCount()+36
	}
	return slot < playerWindowSlots && inventorySlot0(slot) >= 0
}

// windowStack returns the stack in a window slot.
func (p *Player) windowStack(slot int) ItemStack {
	if m := p.menu; m != nil {
		if slot < m.slotCount() {
			return m.item(slot)
		}
		if inv := m.inventorySlot(slot); inv >= 0 {
			return p.inv.slots[inv]
		}
		return ItemStack{}
	}
	if inv := inventorySlot0(slot); inv >= 0 {
		return p.inv.slots[inv]
	}
	return ItemStack{}
}

// setWindowStack puts a stack in a window slot.
func (p *Player) setWindowStack(slot int, s ItemStack) {
	s = normStack(s)
	if m := p.menu; m != nil {
		if slot >= 0 && slot < m.slotCount() {
			before := m.item(slot)
			if sameStack(before, s) {
				return
			}
			m.setItem(slot, s)
			if m.OnChange != nil {
				if p.inv.clicking {
					// told once the click is done, so that the handler sees it finished
					p.inv.changes = append(p.inv.changes, menuChange{m, slot, before, s})
				} else {
					m.OnChange(p, slot, before, s)
				}
			}
			return
		}
		if inv := m.inventorySlot(slot); inv >= 0 {
			p.inv.SetItem(inv, s)
		}
		return
	}
	if inv := inventorySlot0(slot); inv >= 0 {
		p.inv.SetItem(inv, s)
	}
}

// windowLength is the number of slots in the window the player has open.
func (p *Player) windowLength() int {
	if m := p.menu; m != nil {
		return m.slotCount() + 36
	}
	return playerWindowSlots
}

// containerClicked applies a click the client sent.
func (p *Player) containerClicked(c clickPacket) {
	if p.conn == nil {
		return
	}
	if c.windowID != p.openWindow() {
		p.sendContainerContent()
		return
	}
	switch {
	case p.menu == nil:
		p.inventoryClicked(c)
	case p.menu.Storage:
		p.applyClick(c)
		p.menuSynced()
	default:
		p.menuClicked(c)
	}
}

// menuClicked reports a click in a menu that only shows items, and puts the menu back the way
// the server has it.
func (p *Player) menuClicked(c clickPacket) {
	if c.mode == clickQuickCraft && c.button != dragLeftEnd && c.button != dragRightEnd && c.button != dragMiddleEnd {
		return // a drag is reported once, when it ends
	}
	slot := -1
	if c.slot >= 0 && c.slot < p.menu.slotCount() {
		slot = c.slot
	}
	typ, button := clickTypeOf(c)
	p.s.fireMenuClick(p, MenuClick{Slot: slot, Type: typ, Button: button})
	p.sendContainerContent()
}

// inventoryClicked asks the modules about a click in the player's own inventory and applies it
// when they all allow it.
func (p *Player) inventoryClicked(c clickPacket) {
	if c.mode == clickQuickCraft && c.button != dragLeftEnd && c.button != dragRightEnd && c.button != dragMiddleEnd {
		p.dragClick(c) // a drag is one action: the slots are remembered until it ends
		return
	}
	inv := -1
	if c.slot >= 0 {
		inv = inventorySlot0(c.slot)
	}
	typ, button := clickTypeOf(c)
	allowed := p.s.fireInventoryClick(p, InventoryClick{Slot: inv, Type: typ, Button: button})
	if !p.online || p.menu != nil {
		return // a handler kicked the player or opened a menu: the click is for a window gone
	}
	outside := c.slot == -999 && (c.mode == clickPickup || c.mode == clickThrow) // drops the cursor
	if !allowed || inv < 0 && c.mode != clickQuickCraft && !outside {
		p.inv.dragMode, p.inv.dragSlots = 0, nil
		p.sendContainerContent()
		return
	}
	p.applyClick(c)
	p.sendContainerContent()
}

// menuSynced sends a storage menu, as it is now, to everyone who has it open.
func (p *Player) menuSynced() {
	m := p.menu
	if m == nil {
		p.sendContainerContent()
		return
	}
	sent := false
	for _, viewer := range m.Viewers() {
		viewer.sendContainerContent()
		sent = sent || viewer == p
	}
	if !sent {
		p.sendContainerContent()
	}
}

// menuChange is a change of a menu slot whose OnChange waits for the click to finish.
type menuChange struct {
	m             *Menu
	slot          int
	before, after ItemStack
}

// applyClick changes the window and the cursor as the click asks. The menu's OnChange is told
// about the changed slots once the whole click is applied.
func (p *Player) applyClick(c clickPacket) {
	if !p.inv.clicking {
		p.inv.clicking = true
		defer p.flushMenuChanges()
	}
	if c.mode != clickQuickCraft {
		p.inv.dragMode, p.inv.dragSlots = 0, nil
	}
	switch c.mode {
	case clickPickup:
		if c.slot < 0 {
			p.dropCursor(c.button == 0)
		} else if p.validWindowSlot(c.slot) {
			p.pickupClick(c.slot, c.button)
		}
	case clickQuickMove:
		if p.validWindowSlot(c.slot) {
			p.quickMoveClick(c.slot)
		}
	case clickSwap:
		if p.validWindowSlot(c.slot) {
			p.swapClick(c.slot, c.button)
		}
	case clickClone:
		if p.mode == Creative && p.validWindowSlot(c.slot) {
			p.cloneClick(c.slot)
		}
	case clickThrow:
		if c.slot < 0 {
			p.dropCursor(c.button == 1)
		} else if p.validWindowSlot(c.slot) {
			p.throwClick(c.slot, c.button == 1)
		}
	case clickQuickCraft:
		p.dragClick(c)
	case clickPickupAll:
		if p.validWindowSlot(c.slot) {
			p.pickupAllClick()
		}
	}
	p.inv.cursor = normStack(p.inv.cursor)
}

// flushMenuChanges calls OnChange for the menu slots a click changed.
func (p *Player) flushMenuChanges() {
	changes := p.inv.changes
	p.inv.clicking, p.inv.changes = false, nil
	for _, ch := range changes {
		ch.m.OnChange(p, ch.slot, ch.before, ch.after)
	}
}

// pickupClick takes, puts or swaps the stack under the cursor.
func (p *Player) pickupClick(slot, button int) {
	slotStack := p.windowStack(slot)
	cursor := normStack(p.inv.cursor)
	if button == 1 {
		// right click: one item, or half a stack when the cursor is empty
		switch {
		case cursor.IsEmpty():
			n := (slotStack.Count + 1) / 2
			taken := slotStack
			taken.Count = n
			slotStack.Count -= n
			p.setWindowStack(slot, slotStack)
			p.inv.cursor = normStack(taken)
		case slotStack.IsEmpty():
			one := cursor
			one.Count = 1
			p.setWindowStack(slot, one)
			cursor.Count--
			p.inv.cursor = normStack(cursor)
		case slotStack.Similar(cursor) && slotStack.Count < slotStack.maxStack():
			slotStack.Count++
			cursor.Count--
			p.setWindowStack(slot, slotStack)
			p.inv.cursor = normStack(cursor)
		default:
			p.setWindowStack(slot, cursor)
			p.inv.cursor = normStack(slotStack)
		}
		return
	}
	// left click: all of it
	switch {
	case cursor.IsEmpty():
		p.setWindowStack(slot, ItemStack{})
		p.inv.cursor = normStack(slotStack)
	case slotStack.IsEmpty():
		p.setWindowStack(slot, cursor)
		p.inv.cursor = ItemStack{}
	case slotStack.Similar(cursor):
		n := min(slotStack.maxStack()-slotStack.Count, cursor.Count)
		if n > 0 {
			slotStack.Count += n
			cursor.Count -= n
			p.setWindowStack(slot, slotStack)
			p.inv.cursor = normStack(cursor)
		}
	default:
		p.setWindowStack(slot, cursor)
		p.inv.cursor = normStack(slotStack)
	}
}

// quickMoveClick (shift click) moves the stack to the other part of the window.
func (p *Player) quickMoveClick(slot int) {
	stack := p.windowStack(slot)
	if stack.IsEmpty() {
		return
	}
	m := p.menu
	if m == nil {
		// window slots: 5-8 armor, 9-35 main inventory, 36-44 hotbar, 45 off hand
		if slot >= 9 && slot <= 44 {
			// armor and a shield go on when their slot is empty, as vanilla does
			if eq := equipSlotOf(stack); eq >= 0 && p.inv.slots[eq].IsEmpty() {
				put := stack
				put.Count = 1
				p.inv.SetItem(eq, put)
				stack.Count--
				p.setWindowStack(slot, stack)
				return
			}
		}
		var start, end int
		switch {
		case slot >= 36 && slot <= 44:
			start, end = 9, 36 // hotbar to the main inventory
		case slot >= 9 && slot <= 35:
			start, end = 36, 45 // main inventory to the hotbar
		default:
			start, end = 9, 45 // armor and off hand into the inventory
		}
		p.setWindowStack(slot, p.moveInto(stack, start, end, 1, slot))
		return
	}
	if slot < m.slotCount() {
		// from the menu into the player's inventory, hotbar first
		start, end := m.slotCount()+35, m.slotCount()-1
		p.setWindowStack(slot, p.moveInto(stack, start, end, -1, slot))
		return
	}
	p.setWindowStack(slot, p.moveInto(stack, 0, m.slotCount(), 1, slot))
}

// equipSlotOf is the armor slot or the off hand a stack goes to when shift-clicked, or -1.
func equipSlotOf(s ItemStack) int {
	name := s.Type.Name()
	switch {
	case strings.HasSuffix(name, "_helmet") || name == "carved_pumpkin" || strings.HasSuffix(name, "_head") || strings.HasSuffix(name, "_skull"):
		return SlotHelmet
	case strings.HasSuffix(name, "_chestplate") || name == "elytra":
		return SlotChest
	case strings.HasSuffix(name, "_leggings"):
		return SlotLegs
	case strings.HasSuffix(name, "_boots"):
		return SlotBoots
	case name == "shield":
		return SlotOffhand
	}
	return -1
}

// moveInto puts as much of stack as fits into the window slots from start to end (step -1
// walks down), stacking onto the same item first, and skips the slot it came from.
func (p *Player) moveInto(stack ItemStack, start, end, step, except int) ItemStack {
	inside := func(i int) bool {
		if step > 0 {
			return i < end
		}
		return i > end
	}
	for i := start; inside(i); i += step {
		if i == except {
			continue
		}
		other := p.windowStack(i)
		if other.IsEmpty() || !other.Similar(stack) {
			continue
		}
		n := min(other.maxStack()-other.Count, stack.Count)
		if n <= 0 {
			continue
		}
		other.Count += n
		stack.Count -= n
		p.setWindowStack(i, other)
		if stack.Count <= 0 {
			return ItemStack{}
		}
	}
	for i := start; inside(i); i += step {
		if i == except || !p.windowStack(i).IsEmpty() {
			continue
		}
		put := stack
		if put.Count > put.maxStack() {
			put.Count = put.maxStack()
		}
		p.setWindowStack(i, put)
		stack.Count -= put.Count
		if stack.Count <= 0 {
			return ItemStack{}
		}
	}
	return normStack(stack)
}

// swapClick swaps a slot with a hotbar slot (number keys) or the off hand (F).
func (p *Player) swapClick(slot, button int) {
	var inv int
	switch {
	case button >= 0 && button <= 8:
		inv = button
	case button == 40:
		inv = SlotOffhand
	default:
		return
	}
	if p.windowSlotOf(inv) == slot {
		return
	}
	from, to := p.windowStack(slot), p.inv.slots[inv]
	if from.IsEmpty() && to.IsEmpty() {
		return
	}
	p.setWindowStack(slot, to)
	p.inv.SetItem(inv, from)
}

// cloneClick copies a stack onto the cursor, as the middle click does in creative mode.
func (p *Player) cloneClick(slot int) {
	stack := p.windowStack(slot)
	cursor := normStack(p.inv.cursor)
	switch {
	case cursor.IsEmpty():
		p.inv.cursor = normStack(stack)
		p.inv.cursor.Count = stack.maxStack()
	case stack.IsEmpty():
		cursor.Count = cursor.maxStack()
		p.inv.cursor = cursor
	}
}

// throwClick drops one item or the whole stack of a slot into the world.
func (p *Player) throwClick(slot int, all bool) {
	stack := p.windowStack(slot)
	if stack.IsEmpty() {
		return
	}
	drop := stack
	if !all {
		drop.Count = 1
	}
	p.throwIntoWorld(drop)
	stack.Count -= drop.Count
	p.setWindowStack(slot, stack)
}

// dropCursor drops one item or the whole stack from the cursor.
func (p *Player) dropCursor(all bool) {
	cursor := normStack(p.inv.cursor)
	if cursor.IsEmpty() {
		return
	}
	drop := cursor
	if !all && drop.Count > 1 {
		drop.Count = 1
	}
	p.throwIntoWorld(drop)
	cursor.Count -= drop.Count
	p.inv.cursor = normStack(cursor)
}

// throwIntoWorld drops a stack in front of the player.
func (p *Player) throwIntoWorld(s ItemStack) {
	if s.IsEmpty() {
		return
	}
	dx, dy, dz := Direction(p.yaw, p.pitch)
	p.s.world.DropItem(Location{X: p.x, Y: p.y + 1.3, Z: p.z}, s, dx*0.3, dy*0.3+0.1, dz*0.3).SetPickupDelay(40)
}

// dragClick keeps track of a drag over several slots and places the items when it ends.
func (p *Player) dragClick(c clickPacket) {
	switch c.button {
	case dragLeftStart, dragRightStart, dragMiddleStart:
		switch c.button {
		case dragLeftStart:
			p.inv.dragMode = 1
		case dragRightStart:
			p.inv.dragMode = 2
		default:
			p.inv.dragMode = 3
		}
		p.inv.dragSlots = p.inv.dragSlots[:0]
	case dragLeftAdd, dragRightAdd, dragMiddleAdd:
		want := int8(1)
		if c.button == dragRightAdd {
			want = 2
		} else if c.button == dragMiddleAdd {
			want = 3
		}
		if p.inv.dragMode != want || !p.validWindowSlot(c.slot) {
			return
		}
		for _, s := range p.inv.dragSlots {
			if s == c.slot {
				return
			}
		}
		p.inv.dragSlots = append(p.inv.dragSlots, c.slot)
	case dragLeftEnd, dragRightEnd, dragMiddleEnd:
		want := int8(1)
		if c.button == dragRightEnd {
			want = 2
		} else if c.button == dragMiddleEnd {
			want = 3
		}
		slots, mode := p.inv.dragSlots, p.inv.dragMode
		p.inv.dragMode, p.inv.dragSlots = 0, nil
		if mode == want {
			p.finishDrag(mode, slots)
		}
	}
}

// finishDrag places the cursor's items over the slots the drag passed.
func (p *Player) finishDrag(mode int8, slots []int) {
	cursor := normStack(p.inv.cursor)
	if len(slots) == 0 {
		return
	}
	switch mode {
	case 1: // left drag: the stack is split evenly
		if cursor.IsEmpty() || len(slots) > cursor.Count {
			return
		}
		per := cursor.Count / len(slots)
		for _, slot := range slots {
			other := p.windowStack(slot)
			if other.IsEmpty() {
				if per == 0 {
					continue
				}
				one := cursor
				one.Count = per
				p.setWindowStack(slot, one)
				cursor.Count -= per
			} else if other.Similar(cursor) {
				n := min(per, other.maxStack()-other.Count)
				if n <= 0 {
					continue
				}
				other.Count += n
				cursor.Count -= n
				p.setWindowStack(slot, other)
			}
		}
	case 2: // right drag: one item each
		if cursor.IsEmpty() || len(slots) > cursor.Count {
			return
		}
		for _, slot := range slots {
			other := p.windowStack(slot)
			if other.IsEmpty() {
				one := cursor
				one.Count = 1
				p.setWindowStack(slot, one)
				cursor.Count--
			} else if other.Similar(cursor) && other.Count < other.maxStack() {
				other.Count++
				cursor.Count--
				p.setWindowStack(slot, other)
			}
		}
	case 3: // middle drag: a full stack of copies each, in creative mode
		if p.mode != Creative || cursor.IsEmpty() {
			return
		}
		for _, slot := range slots {
			if other := p.windowStack(slot); !other.IsEmpty() && !other.Similar(cursor) {
				continue // vanilla leaves a slot holding another item
			}
			one := cursor
			one.Count = cursor.maxStack()
			p.setWindowStack(slot, one)
		}
	}
	p.inv.cursor = normStack(cursor)
}

// pickupAllClick (double click) gathers the same item from the window onto the cursor.
func (p *Player) pickupAllClick() {
	cursor := normStack(p.inv.cursor)
	if cursor.IsEmpty() {
		return
	}
	need := cursor.maxStack() - cursor.Count
	for slot := 0; need > 0 && slot < p.windowLength(); slot++ {
		if !p.validWindowSlot(slot) {
			continue
		}
		other := p.windowStack(slot)
		if other.IsEmpty() || !other.Similar(cursor) {
			continue
		}
		n := min(other.Count, need)
		other.Count -= n
		cursor.Count += n
		need -= n
		p.setWindowStack(slot, other)
	}
	p.inv.cursor = normStack(cursor)
}

// ---- the packets clients send ----

func init() {
	onPlay("minecraft:container_click", func(s *Server, p *Player, r *reader) {
		c := clickPacket{
			windowID: r.varint(),
			state:    r.varint(),
			slot:     int(r.i16()),
			button:   int(r.i8()),
			mode:     r.varint(),
		}
		if r.err != nil {
			return
		}
		s.postFrom(event{kind: evFunc, fn: func() {
			if p.online {
				p.containerClicked(c)
			}
		}})
	})
	onPlay("minecraft:container_close", func(s *Server, p *Player, r *reader) {
		windowID := r.varint()
		if r.err != nil {
			return
		}
		s.postFrom(event{kind: evFunc, fn: func() {
			switch {
			case !p.online:
			case p.menu != nil && int32(p.windowID) == windowID:
				p.menuClosedByClient()
			case p.menu == nil && windowID == 0:
				p.returnCursor() // the player's own inventory
			}
		}})
	})
	onPlay("minecraft:set_carried_item", func(s *Server, p *Player, r *reader) {
		slot := int(r.i16())
		if r.err != nil {
			return
		}
		s.postFrom(event{kind: evFunc, fn: func() {
			if p.online {
				s.fireHeldSlot(p, slot)
			}
		}})
	})
	onPlay("minecraft:set_creative_mode_slot", func(s *Server, p *Player, r *reader) {
		slot := int(r.i16())
		count := int(r.varint())
		item := ItemStack{}
		if count > 0 {
			if name := p.ver.idName("item", r.varint()); name != "" {
				item = ItemStack{Type: ItemType{name: name}, Count: min(count, 99)}
			}
		}
		if r.err != nil {
			return
		}
		s.postFrom(event{kind: evFunc, fn: func() {
			if !p.online || p.mode != Creative {
				return
			}
			// Only the item and its count are kept: the rest of the packet is the stack's
			// data components, which are sent back as the server has them.
			if inv := inventorySlot0(slot); inv >= 0 {
				p.inv.SetItem(inv, item)
			}
		}})
	})
}
