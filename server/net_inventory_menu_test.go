package server

import (
	"strconv"
	"testing"
)

// testPlayer is a player of one version whose packets are kept.
func testPlayer(s *Server, v *version, name string) *Player {
	p := &Player{s: s, eid: s.eid.Add(1), uuid: OfflineUUID(name), name: name, conn: newTestConn(), ver: v, online: true, messages: []Component{}}
	p.initState()
	return p
}

// lastContent returns the last container_set_content the player got, with the slots read.
func lastContent(t *testing.T, v *version, c *Conn) (windowID, state int32, slots []ItemStack, carried ItemStack, ok bool) {
	t.Helper()
	for _, f := range take(t, c) {
		if f.id != v.playID("minecraft:container_set_content") {
			continue
		}
		r := newReader(f.body)
		windowID, state = r.varint(), r.varint()
		n := int(r.varint())
		slots = make([]ItemStack, n)
		for i := range slots {
			count, name, _ := decodeItem(t, v, r)
			if count > 0 {
				slots[i] = ItemStack{Type: ItemType{name: name}, Count: count}
			}
		}
		count, name, _ := decodeItem(t, v, r)
		if count > 0 {
			carried = ItemStack{Type: ItemType{name: name}, Count: count}
		}
		if r.off != len(f.body) {
			t.Fatalf("content: %d of %d bytes", r.off, len(f.body))
		}
		ok = true
	}
	return windowID, state, slots, carried, ok
}

// TestInventoryPackets checks the packets that show a player's own inventory.
func TestInventoryPackets(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			p := testPlayer(s, v, "Packets")

			p.inv.SetItem(0, NewItem("stone", 5))                // hotbar slot 0 is window slot 36
			p.inv.SetItem(SlotHelmet, NewItem("iron_helmet", 1)) // armor is 5
			p.inv.SetItem(SlotOffhand, NewItem("shield", 1))     // off hand is 45
			p.inv.SetItem(SlotMain0, NewItem("dirt", 3))         // main stays 9
			p.inv.SetItem(0, ItemStack{})
			p.sendHeldSlot()
			p.sendInventory()

			slots := map[int]string{}
			held := -1
			var content []ItemStack
			for _, f := range take(t, p.conn) {
				switch f.id {
				case v.playID("minecraft:container_set_slot"):
					r := newReader(f.body)
					if window := r.varint(); window != 0 {
						t.Fatalf("window %d", window)
					}
					r.varint() // state
					slot := int(r.i16())
					count, name, _ := decodeItem(t, v, r)
					slots[slot] = ""
					if count > 0 {
						slots[slot] = name
					}
					if r.off != len(f.body) {
						t.Fatalf("set slot: %d of %d bytes", r.off, len(f.body))
					}
				case v.playID("minecraft:set_held_slot"):
					held = int(newReader(f.body).u8())
				case v.playID("minecraft:container_set_content"):
					r := newReader(f.body)
					if window := r.varint(); window != 0 {
						t.Fatalf("window %d", window)
					}
					r.varint()
					n := int(r.varint())
					content = make([]ItemStack, n)
					for i := range content {
						c, name, _ := decodeItem(t, v, r)
						if c > 0 {
							content[i] = ItemStack{Type: ItemType{name: name}, Count: c}
						}
					}
					if n != playerWindowSlots {
						t.Fatalf("%d slots for the player's window, want %d", n, playerWindowSlots)
					}
				}
			}
			if held != 0 {
				t.Fatalf("held slot %d", held)
			}
			if slots[36] != "" {
				t.Fatalf("hotbar slot 0 was not sent as emptied: %q", slots[36])
			}
			if slots[5] != "iron_helmet" || slots[45] != "shield" || slots[9] != "dirt" {
				t.Fatalf("window slots %v", slots)
			}
			if content[5].Type.Name() != "iron_helmet" || content[45].Type.Name() != "shield" || content[9].Type.Name() != "dirt" {
				t.Fatalf("content slots %v %v %v", content[5], content[45], content[9])
			}
		})
	}
}

// TestMenuPackets checks the packets that open and fill a menu.
func TestMenuPackets(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			s := newTestServer(t, Config{})
			p := testPlayer(s, v, "Menu")

			m := &Menu{Title: Text("Chest"), Rows: 2, Storage: true}
			m.Items = make([]ItemStack, 18)
			m.Items[0] = NewItem("stone", 10)
			m.Items[17] = NewItem("diamond", 2)
			p.OpenMenu(m)

			var open bool
			var content []ItemStack
			for _, f := range take(t, p.conn) {
				switch f.id {
				case v.playID("minecraft:open_screen"):
					r := newReader(f.body)
					if window := r.varint(); window != int32(p.windowID) {
						t.Fatalf("open window %d, want %d", window, p.windowID)
					}
					if kind := r.varint(); kind != v.id("menu", "generic_9x2") {
						t.Fatalf("menu type %d", kind)
					}
					title := component(t, r)
					if title["text"] != "Chest" {
						t.Fatalf("title %v", title)
					}
					open = true
				case v.playID("minecraft:container_set_content"):
					r := newReader(f.body)
					if window := r.varint(); window != int32(p.windowID) {
						t.Fatalf("content window %d", window)
					}
					r.varint() // state
					n := int(r.varint())
					content = make([]ItemStack, n)
					for i := range content {
						c, name, _ := decodeItem(t, v, r)
						if c > 0 {
							content[i] = ItemStack{Type: ItemType{name: name}, Count: c}
						}
					}
				}
			}
			if !open {
				t.Fatal("no open_screen")
			}
			if len(content) != 18+36 {
				t.Fatalf("%d slots, want %d", len(content), 18+36)
			}
			if content[0].Type.Name() != "stone" || content[0].Count != 10 || content[17].Type.Name() != "diamond" {
				t.Fatalf("menu items %v %v", content[0], content[17])
			}

			// the cooldown group is the item's name
			p.sendCooldown(NewItem("ender_pearl", 1).Type, 20)
			f := take(t, p.conn)
			if len(f) != 1 || f[0].id != v.playID("minecraft:cooldown") {
				t.Fatalf("cooldown packets %v", ids(f))
			}
			r := newReader(f[0].body)
			if group := r.str(); group != "minecraft:ender_pearl" {
				t.Fatalf("cooldown group %q", group)
			}
			if ticks := r.varint(); ticks != 20 {
				t.Fatalf("cooldown ticks %d", ticks)
			}

			// equipment of all six slots
			slots := [6]ItemStack{NewItem("stick", 1), {}, NewItem("leather_boots", 1), {}, {}, NewItem("golden_helmet", 1)}
			f = splitFrames(t, v.equipmentPacketAll(42, slots))
			r = newReader(f[0].body)
			if eid := r.varint(); eid != 42 {
				t.Fatalf("equipment entity %d", eid)
			}
			for i := range slots {
				slot := r.u8()
				if int(slot&0x7f) != i {
					t.Fatalf("equipment slot %d = %d", i, slot&0x7f)
				}
				if (slot&0x80 != 0) != (i < len(slots)-1) {
					t.Fatalf("equipment slot %d continuation %#x", i, slot)
				}
				decodeItem(t, v, r)
			}
			if r.off != len(f[0].body) {
				t.Fatalf("equipment: %d of %d bytes", r.off, len(f[0].body))
			}

			p.CloseMenu()
			f = take(t, p.conn)
			if len(f) != 1 || f[0].id != v.playID("minecraft:container_close") {
				t.Fatalf("close packets %v", ids(f))
			}
			if window := newReader(f[0].body).varint(); window != int32(p.windowID) {
				t.Fatalf("close window %d", window)
			}
		})
	}
}

// TestMenuClicksCancelled checks that a menu that only shows items reports clicks and keeps
// its contents.
func TestMenuClicksCancelled(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Clicker")
	take(t, p.conn)

	var got []MenuClick
	m := &Menu{Title: Text("Buttons"), Rows: 1, OnClick: func(p *Player, c MenuClick) {
		got = append(got, c)
	}}
	m.Items = []ItemStack{NewItem("stone", 1)}
	p.OpenMenu(m)
	take(t, p.conn)

	p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: 0, button: 0, mode: clickPickup})
	if len(got) != 1 || got[0].Slot != 0 || got[0].Type != ClickLeft {
		t.Fatalf("clicks %v", got)
	}
	if m.Items[0].Count != 1 {
		t.Fatal("a cancelled click changed the menu")
	}
	if _, _, slots, _, ok := lastContent(t, defaultVersion, p.conn); !ok || slots[0].Count != 1 {
		t.Fatal("the menu was not sent back")
	}

	// shift click, a number key, and the outside of the window
	p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: 0, button: 1, mode: clickQuickMove})
	p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: 0, button: 3, mode: clickSwap})
	p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: -1, button: 1, mode: clickThrow})
	if len(got) != 4 {
		t.Fatalf("clicks %v", got)
	}
	if got[1].Type != ClickShiftRight || got[2].Type != ClickNumberKey || got[2].Button != 3 || got[3].Type != ClickOutside {
		t.Fatalf("clicks %v", got)
	}
}

// TestInventoryClicks checks that the player's own inventory only changes when a module allows
// the click.
func TestInventoryClicks(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Holder")
	take(t, p.conn)
	p.inv.SetItem(9, NewItem("stone", 5))
	take(t, p.conn)

	// without a handler the click is refused and the slot is sent back
	p.containerClicked(clickPacket{slot: inventorySlot0(9), button: 0, mode: clickPickup})
	_, _, slots, carried, ok := lastContent(t, defaultVersion, p.conn)
	if !ok || !carried.IsEmpty() {
		t.Fatal("a refused click put an item on the cursor")
	}
	if slots[9].Count != 5 {
		t.Fatalf("inventory slot 9 = %v", slots[9])
	}
	if !p.inv.cursor.IsEmpty() {
		t.Fatal("the cursor is not empty")
	}

	// a module that allows the click lets the item move
	allow := &clickAllower{}
	s.Use(allow)
	p.containerClicked(clickPacket{slot: inventorySlot0(9), button: 0, mode: clickPickup})
	if p.inv.cursor.Count != 5 || !p.inv.Item(9).IsEmpty() {
		t.Fatalf("cursor %v, slot %v", p.inv.cursor, p.inv.Item(9))
	}
	// and putting it back in the hotbar (window slot 36 is hotbar slot 0)
	p.containerClicked(clickPacket{slot: 36, button: 0, mode: clickPickup})
	if !p.inv.cursor.IsEmpty() || p.inv.Item(0).Count != 5 {
		t.Fatalf("cursor %v, hotbar %v", p.inv.cursor, p.inv.Item(0))
	}
}

// clickAllower is a module that allows every inventory click.
type clickAllower struct{ clicks int }

func (c *clickAllower) Name() string { return "click-allower" }

func (c *clickAllower) OnInventoryClick(p *Player, click InventoryClick) bool {
	c.clicks++
	return true
}

// TestStorageMenu checks moving items between a storage menu and the inventory.
func TestStorageMenu(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "StorerA")
	b := addPlayer(s, "StorerB")
	take(t, a.conn)
	take(t, b.conn)

	var changes []string
	m := &Menu{Title: Text("Chest"), Rows: 1, Storage: true, OnChange: func(p *Player, slot int, before, after ItemStack) {
		changes = append(changes, p.Name()+":"+strconv.Itoa(slot)+":"+strconv.Itoa(before.Count)+"->"+strconv.Itoa(after.Count))
	}}
	m.Items = []ItemStack{NewItem("stone", 10)}
	a.OpenMenu(m)
	b.OpenMenu(m)
	take(t, a.conn)
	take(t, b.conn)

	click := func(p *Player, slot, button int) {
		p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: slot, button: button, mode: clickPickup})
	}
	menuSlot := func(i int) int { return i }
	playerSlot := func(inv int) int { return m.windowSlot(inv) }

	// take the stack from the menu
	click(a, menuSlot(0), 0)
	if !m.Items[0].IsEmpty() || a.inv.cursor.Count != 10 {
		t.Fatalf("menu %v, cursor %v", m.Items[0], a.inv.cursor)
	}
	if len(changes) != 1 || changes[0] != "StorerA:0:10->0" {
		t.Fatalf("changes %v", changes)
	}
	// B was told
	if _, _, slots, _, ok := lastContent(t, defaultVersion, b.conn); !ok || !slots[0].IsEmpty() {
		t.Fatal("the other viewer was not told")
	}
	// put it into the player's own inventory (the menu's window slot for inventory slot 9)
	click(a, playerSlot(9), 0)
	if a.inv.Item(9).Count != 10 || !a.inv.cursor.IsEmpty() {
		t.Fatalf("inventory %v, cursor %v", a.inv.Item(9), a.inv.cursor)
	}

	// shift click moves a stack from the menu into the hotbar first, as vanilla does
	m.Items[0] = NewItem("dirt", 6)
	a.inv.Clear()
	take(t, a.conn)
	a.containerClicked(clickPacket{windowID: int32(a.windowID), slot: 0, button: 0, mode: clickQuickMove})
	if !m.Items[0].IsEmpty() || a.inv.Item(8).Type.Name() != "dirt" || a.inv.Item(8).Count != 6 {
		t.Fatalf("shift click: menu %v, hotbar 8 %v", m.Items[0], a.inv.Item(8))
	}

	// what does not fit stays in the menu, up to the maximum stack size: everything is full
	// of coal except slot 9, which holds 60 stone, so 4 of 64 move
	for i := 0; i < InventorySize; i++ {
		if i != 9 && i < 36 {
			a.inv.SetItem(i, NewItem("coal", 64))
		}
	}
	a.inv.SetItem(9, NewItem("stone", 60))
	m.Items[0] = NewItem("stone", 64)
	a.containerClicked(clickPacket{windowID: int32(a.windowID), slot: 0, button: 0, mode: clickQuickMove})
	if a.inv.Item(9).Count != 64 || m.Items[0].Count != 60 {
		t.Fatalf("full inventory: inventory %v, menu %v", a.inv.Item(9), m.Items[0])
	}

	// a number key swaps a menu slot with a hotbar slot
	m.Items[0] = NewItem("emerald", 2)
	a.inv.SetItem(4, NewItem("coal", 7))
	a.containerClicked(clickPacket{windowID: int32(a.windowID), slot: 0, button: 4, mode: clickSwap})
	if m.Items[0].Type.Name() != "coal" || a.inv.Item(4).Type.Name() != "emerald" {
		t.Fatalf("swap: menu %v, hotbar %v", m.Items[0], a.inv.Item(4))
	}

	// dropping from a menu slot puts the item in the world
	before := len(s.world.entities)
	m.Items[0] = NewItem("diamond", 3)
	a.containerClicked(clickPacket{windowID: int32(a.windowID), slot: 0, button: 0, mode: clickThrow})
	if m.Items[0].Count != 2 || len(s.world.entities) != before+1 {
		t.Fatalf("drop: menu %v, entities %d", m.Items[0], len(s.world.entities))
	}

	// the off hand can be swapped too
	a.inv.SetItem(SlotOffhand, NewItem("torch", 1))
	m.Items[0] = NewItem("apple", 1)
	a.containerClicked(clickPacket{windowID: int32(a.windowID), slot: 0, button: 40, mode: clickSwap})
	if m.Items[0].Type.Name() != "torch" || a.inv.Item(SlotOffhand).Type.Name() != "apple" {
		t.Fatalf("off hand swap: menu %v, off hand %v", m.Items[0], a.inv.Item(SlotOffhand))
	}
}

// TestStorageMenuDrag checks dragging items over several slots.
func TestStorageMenuDrag(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Dragger")
	take(t, p.conn)
	m := &Menu{Title: Text("Chest"), Rows: 1, Storage: true}
	m.Items = make([]ItemStack, 9)
	p.OpenMenu(m)
	take(t, p.conn)

	p.inv.cursor = NewItem("stone", 6)
	drag := func(button, slot int) {
		p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: slot, button: button, mode: clickQuickCraft})
	}
	drag(dragLeftStart, -1)
	drag(dragLeftAdd, 0)
	drag(dragLeftAdd, 1)
	drag(dragLeftEnd, 0)
	if m.Items[0].Count != 3 || m.Items[1].Count != 3 || !p.inv.cursor.IsEmpty() {
		t.Fatalf("left drag: %v %v cursor %v", m.Items[0], m.Items[1], p.inv.cursor)
	}

	p.inv.cursor = NewItem("torch", 2)
	drag(dragRightStart, -1)
	drag(dragRightAdd, 2)
	drag(dragRightAdd, 3)
	drag(dragRightEnd, 0)
	if m.Items[2].Count != 1 || m.Items[3].Count != 1 || !p.inv.cursor.IsEmpty() {
		t.Fatalf("right drag: %v %v cursor %v", m.Items[2], m.Items[3], p.inv.cursor)
	}

	// the same drag works in the player's own inventory, when a module allows it
	p.CloseMenu()
	take(t, p.conn)
	s.Use(&clickAllower{})
	p.inv.cursor = NewItem("stone", 2)
	p.containerClicked(clickPacket{slot: -1, button: dragLeftStart, mode: clickQuickCraft})
	p.containerClicked(clickPacket{slot: 36, button: dragLeftAdd, mode: clickQuickCraft})
	p.containerClicked(clickPacket{slot: 37, button: dragLeftAdd, mode: clickQuickCraft})
	p.containerClicked(clickPacket{slot: -1, button: dragLeftEnd, mode: clickQuickCraft})
	if p.inv.Item(0).Count != 1 || p.inv.Item(1).Count != 1 || !p.inv.cursor.IsEmpty() {
		t.Fatalf("inventory drag: hotbar 0 %v, 1 %v, cursor %v", p.inv.Item(0), p.inv.Item(1), p.inv.cursor)
	}
}

// TestClickPacketsReceive feeds hand-made packets to the readers registered on startup.
func TestClickPacketsReceive(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Receiver")
	take(t, p.conn)

	v := defaultVersion
	readers := v.playReaders()
	read := func(name string, b []byte) {
		t.Helper()
		r := readers[v.playServerID(name)]
		if r == nil {
			t.Fatalf("no reader for %s", name)
		}
		r(s, p, newReader(b))
		(&TestServer{s}).RunPosted()
	}

	var clicked []MenuClick
	var closed int
	m := &Menu{Title: Text("Chest"), Rows: 1, OnClick: func(p *Player, c MenuClick) { clicked = append(clicked, c) },
		OnClose: func(p *Player) { closed++ }}
	m.Items = []ItemStack{NewItem("stone", 1)}
	p.OpenMenu(m)
	take(t, p.conn)

	read("minecraft:container_click", body(func(w *writer) {
		w.varint(int32(p.windowID))
		w.varint(3) // state
		w.i16(0)
		w.i8(1)
		w.varint(clickPickup)
		w.varint(0) // no changed slots
	}))
	if len(clicked) != 1 || clicked[0].Type != ClickRight {
		t.Fatalf("clicks %v", clicked)
	}

	read("minecraft:container_close", body(func(w *writer) { w.varint(int32(p.windowID)) }))
	if closed != 1 || p.menu != nil {
		t.Fatalf("close: %d, menu %v", closed, p.menu)
	}

	// the hotbar selection
	p.SetGameMode(Creative)
	var held []int
	s.Use(&heldWatcher{held: &held})
	read("minecraft:set_carried_item", body(func(w *writer) { w.i16(3) }))
	if len(held) != 1 || held[0] != 3 || p.inv.HeldSlot() != 3 {
		t.Fatalf("held slots %v, held %d", held, p.inv.HeldSlot())
	}

	// a creative slot is taken as it is
	read("minecraft:set_creative_mode_slot", body(func(w *writer) {
		w.i16(36) // hotbar slot 0
		w.varint(4)
		w.varint(v.id("item", "stone"))
		w.varint(0) // added components
		w.varint(0) // removed
	}))
	if p.inv.Item(0).Type.Name() != "stone" || p.inv.Item(0).Count != 4 {
		t.Fatalf("creative slot %v", p.inv.Item(0))
	}

	// and only in creative mode
	p.SetGameMode(Survival)
	read("minecraft:set_creative_mode_slot", body(func(w *writer) {
		w.i16(36)
		w.varint(2)
		w.varint(v.id("item", "dirt"))
		w.varint(0)
		w.varint(0)
	}))
	if p.inv.Item(0).Type.Name() != "stone" {
		t.Fatalf("a survival player changed a slot: %v", p.inv.Item(0))
	}
}

// heldWatcher records hotbar changes.
type heldWatcher struct{ held *[]int }

func (h *heldWatcher) Name() string { return "held-watcher" }

func (h *heldWatcher) OnHeldSlot(p *Player, previous, slot int) { *h.held = append(*h.held, slot) }

// TestInventorySlotMapping checks the window slot numbers used in the player's own window.
func TestInventorySlotMapping(t *testing.T) {
	for slot, want := range map[int]int{0: 36, 8: 44, 9: 9, 35: 35, SlotHelmet: 5, SlotChest: 6, SlotLegs: 7, SlotBoots: 8, SlotOffhand: 45} {
		if got := window0Slot(slot); got != want {
			t.Errorf("window0Slot(%d) = %d, want %d", slot, got, want)
		}
		if got := inventorySlot0(want); got != slot {
			t.Errorf("inventorySlot0(%d) = %d, want %d", want, got, slot)
		}
	}
	if window0Slot(-1) != -1 || inventorySlot0(4) != -1 || inventorySlot0(0) != -1 {
		t.Error("the crafting slots should not map")
	}
	m := &Menu{Rows: 3}
	if got := m.windowSlot(9); got != 27 {
		t.Errorf("menu window slot of inventory 9 = %d, want 27", got)
	}
	if got := m.windowSlot(0); got != 27+27 {
		t.Errorf("menu window slot of hotbar 0 = %d", got)
	}
	if m.windowSlot(SlotOffhand) != -1 {
		t.Error("the off hand should not be in a menu window")
	}
	if got := m.inventorySlot(27); got != 9 {
		t.Errorf("menu inventory slot of 27 = %d", got)
	}
}

// TestCursorAndContentState checks that the state number counts up and the cursor is sent.
func TestCursorAndContentState(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Cursor")
	take(t, p.conn)

	p.inv.cursor = NewItem("stone", 2)
	p.sendCursor()
	p.sendInventory()
	contentStates := 0
	for _, f := range take(t, p.conn) {
		switch f.id {
		case defaultVersion.playID("minecraft:set_cursor_item"):
			r := newReader(f.body)
			if count, name, _ := decodeItem(t, defaultVersion, r); count != 2 || name != "stone" {
				t.Fatalf("cursor %d x %s", count, name)
			}
			if r.off != len(f.body) {
				t.Fatalf("cursor: %d of %d bytes", r.off, len(f.body))
			}
		case defaultVersion.playID("minecraft:container_set_content"):
			r := newReader(f.body)
			r.varint() // window
			if state := r.varint(); state != p.inv.state {
				t.Fatalf("state %d, want %d", state, p.inv.state)
			}
			contentStates++
		}
	}
	if contentStates != 1 {
		t.Fatalf("%d contents", contentStates)
	}
	if p.inv.state == 0 {
		t.Fatal("the state number did not count up")
	}
}

// TestMenuOpenCloseViewers checks that a menu knows who has it open.
func TestMenuOpenCloseViewers(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "ViewA")
	b := addPlayer(s, "ViewB")
	take(t, a.conn)
	take(t, b.conn)
	m := &Menu{Rows: 1, Storage: true}
	a.OpenMenu(m)
	b.OpenMenu(m)
	if len(m.viewers) != 2 {
		t.Fatalf("viewers %d", len(m.viewers))
	}
	a.CloseMenu()
	if len(m.viewers) != 1 {
		t.Fatalf("after close: viewers %d", len(m.viewers))
	}
	take(t, a.conn)
	b.menuClosedByClient()
	if len(m.viewers) != 0 {
		t.Fatalf("after the client closed: viewers %d", len(m.viewers))
	}
}

func TestNativeContainerScreens(t *testing.T) {
	for _, v := range versions {
		s := newTestServer(t, Config{})
		p := testPlayer(s, v, "Container")
		for screen, n := range map[string]int{"hopper": 5, "brewing_stand": 5, "smoker": 3, "blast_furnace": 3, "furnace": 3, "generic_3x3": 9, "crafter_3x3": 9, "shulker_box": 27} {
			if v.id("menu", screen) < 0 {
				t.Fatalf("%s missing %s", v.name, screen)
			}
			m := &Menu{Screen: screen, Storage: true}
			p.OpenMenu(m)
			_, _, items, _, ok := lastContent(t, v, p.conn)
			if !ok || len(items) != n+36 || m.inventorySlot(n) != 9 {
				t.Fatalf("%s %s got %d slots", v.name, screen, len(items))
			}
		}
	}
}

// TestInventoryShiftClick checks that a shift click in the player's own inventory moves the
// stack between the main inventory and the hotbar, and puts armor on, without losing items.
func TestInventoryShiftClick(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Shifter")
	take(t, p.conn)
	s.Use(&clickAllower{})
	shift := func(windowSlot int) {
		p.containerClicked(clickPacket{slot: windowSlot, button: 0, mode: clickQuickMove})
	}

	// main inventory (window slot 9) to the hotbar
	p.inv.SetItem(9, NewItem("stone", 5))
	shift(9)
	if !p.inv.Item(9).IsEmpty() || p.inv.Item(0).Type.Name() != "stone" || p.inv.Item(0).Count != 5 {
		t.Fatalf("main to hotbar: slot 9 %v, hotbar 0 %v", p.inv.Item(9), p.inv.Item(0))
	}
	// hotbar (window slot 36) back to the main inventory
	shift(36)
	if !p.inv.Item(0).IsEmpty() || p.inv.Item(9).Count != 5 {
		t.Fatalf("hotbar to main: hotbar 0 %v, slot 9 %v", p.inv.Item(0), p.inv.Item(9))
	}
	// armor goes on when its slot is empty, and moves like any item when it is not
	p.inv.Clear()
	p.inv.SetItem(10, NewItem("iron_boots", 1))
	shift(10)
	if p.inv.Item(SlotBoots).Type.Name() != "iron_boots" || !p.inv.Item(10).IsEmpty() {
		t.Fatalf("boots: worn %v, slot 10 %v", p.inv.Item(SlotBoots), p.inv.Item(10))
	}
	p.inv.SetItem(10, NewItem("diamond_boots", 1))
	shift(10)
	if p.inv.Item(0).Type.Name() != "diamond_boots" || p.inv.Item(SlotBoots).Type.Name() != "iron_boots" {
		t.Fatalf("second boots: hotbar 0 %v, worn %v", p.inv.Item(0), p.inv.Item(SlotBoots))
	}
	// worn armor (window slot 8) comes off into the inventory
	shift(8)
	if !p.inv.Item(SlotBoots).IsEmpty() || p.inv.Item(9).Type.Name() != "iron_boots" {
		t.Fatalf("taking off: worn %v, slot 9 %v", p.inv.Item(SlotBoots), p.inv.Item(9))
	}
}

// TestStorageMenuChangeAfterClick tells OnChange about a change once the whole click is done,
// with the cursor already holding what was taken.
func TestStorageMenuChangeAfterClick(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Taker")
	var seen []int
	m := &Menu{Title: Text("Chest"), Rows: 1, Storage: true, Items: []ItemStack{NewItem("stone", 10), NewItem("stone", 10)}}
	m.OnChange = func(p *Player, slot int, before, after ItemStack) {
		seen = append(seen, p.inv.cursor.Count)
	}
	p.OpenMenu(m)
	p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: 0, button: 0, mode: clickPickup})
	if len(seen) != 1 || seen[0] != 10 {
		t.Fatalf("cursor seen by OnChange %v", seen)
	}
	// a double click changes several slots, each told after the cursor holds them all
	seen = nil
	p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: 0, button: 0, mode: clickPickupAll})
	if len(seen) != 1 || seen[0] != 20 {
		t.Fatalf("cursor seen by OnChange after a double click %v", seen)
	}
	// outside a click OnChange is told at once
	seen = nil
	p.setWindowStack(1, NewItem("dirt", 1))
	if len(seen) != 1 || p.inv.clicking || len(p.inv.changes) != 0 {
		t.Fatalf("change outside a click: %v", seen)
	}
}

// menuOpener opens a menu while asked about a click.
type menuOpener struct{ m *Menu }

func (*menuOpener) Name() string { return "menu-opener" }

func (o *menuOpener) OnInventoryClick(p *Player, click InventoryClick) bool {
	p.OpenMenu(o.m)
	return true
}

// TestInventoryClickOutside drops the cursor when a click outside the window is allowed, and
// applies nothing when the handler opened a menu.
func TestInventoryClickOutside(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Dropper")
	s.Use(&clickAllower{})
	p.inv.cursor = NewItem("stone", 3)
	before := len(s.world.entities)
	p.containerClicked(clickPacket{slot: -999, button: 0, mode: clickPickup})
	if !p.inv.cursor.IsEmpty() || len(s.world.entities) != before+1 {
		t.Fatalf("cursor %v, entities %d", p.inv.cursor, len(s.world.entities))
	}

	s2 := newTestServer(t, Config{})
	q := addPlayer(s2, "Opened")
	m := &Menu{Title: Text("Chest"), Rows: 1, Storage: true, Items: []ItemStack{NewItem("dirt", 1)}}
	s2.Use(&menuOpener{m: m})
	q.inv.SetItem(9, NewItem("stone", 5))
	q.containerClicked(clickPacket{slot: inventorySlot0(9), button: 0, mode: clickPickup})
	if q.inv.Item(9).Count != 5 || !q.inv.cursor.IsEmpty() || m.Items[0].Count != 1 {
		t.Fatalf("after the menu opened: slot %v, cursor %v, menu %v", q.inv.Item(9), q.inv.cursor, m.Items[0])
	}
}

// TestCreativeMiddleDrag copies the stack only into slots that are empty or hold the same item.
func TestCreativeMiddleDrag(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Copier")
	p.mode = Creative
	m := &Menu{Title: Text("Chest"), Rows: 1, Storage: true, Items: []ItemStack{NewItem("dirt", 2), {}, NewItem("stone", 3)}}
	p.OpenMenu(m)
	p.inv.cursor = NewItem("stone", 1)
	drag := func(button, slot int) {
		p.containerClicked(clickPacket{windowID: int32(p.windowID), slot: slot, button: button, mode: clickQuickCraft})
	}
	drag(dragMiddleStart, -1)
	drag(dragMiddleAdd, 0)
	drag(dragMiddleAdd, 1)
	drag(dragMiddleAdd, 2)
	drag(dragMiddleEnd, 0)
	if m.Items[0].Type.Name() != "dirt" || m.Items[0].Count != 2 {
		t.Fatalf("slot of another item: %v", m.Items[0])
	}
	if m.Items[1].Count != 64 || m.Items[2].Count != 64 {
		t.Fatalf("copies: %v %v", m.Items[1], m.Items[2])
	}
}

// TestOpenMenuOffline opens nothing for a player who has left.
func TestOpenMenuOffline(t *testing.T) {
	s := newTestServer(t, Config{})
	p := testPlayer(s, defaultVersion, "Gone")
	p.online = false
	m := &Menu{Title: Text("Chest"), Rows: 1}
	p.OpenMenu(m)
	if p.menu != nil || len(m.Viewers()) != 0 || len(take(t, p.conn)) != 0 {
		t.Fatal("a menu was opened for a player who left")
	}
}

type dropRefuser struct{}

func (dropRefuser) Name() string { return "drop-refuser" }

func (dropRefuser) OnDrop(*Player, ItemStack, bool) bool { return false }

// The client takes a dropped item out of the hand by itself, so a refused drop sends it back.
func TestRefusedDropSendsTheItemBack(t *testing.T) {
	s := newTestServer(t, Config{})
	s.modules = append(s.modules, dropRefuser{})
	v := defaultVersion
	p := testPlayer(s, v, "Dropper")
	p.inv.SetItem(0, NewItem("stone", 5))
	take(t, p.conn)

	if s.fireDrop(p, true) {
		t.Fatal("the drop was allowed")
	}
	for _, f := range take(t, p.conn) {
		if f.id != v.playID("minecraft:container_set_slot") {
			continue
		}
		r := newReader(f.body)
		r.varint() // window
		r.varint() // state
		slot := r.i16()
		if count, name, _ := decodeItem(t, v, r); slot != 36 || count != 5 || name != "stone" {
			t.Errorf("slot %d got %d %s", slot, count, name)
		}
		return
	}
	t.Error("the item was not sent back")
}
