package server

import "fmt"

// Items, player inventories and container menus.
//
// The server keeps the authoritative copy of every inventory. Clients cannot change an inventory
// on their own: a click, drag, drop or hand swap is passed to the modules' handlers, and unless a
// handler allows it the client is sent the server's copy again.

// ItemType is an item, such as "diamond_sword". The zero value is an empty slot (air).
type ItemType struct{ name string }

// MarshalText stores item names in JSON snapshots.
func (t ItemType) MarshalText() ([]byte, error) { return []byte(t.name), nil }

// UnmarshalText resolves an item name against the supported registries.
func (t *ItemType) UnmarshalText(data []byte) error {
	item, ok := Item(string(data))
	if !ok {
		return fmt.Errorf("unknown item %q", data)
	}
	*t = item
	return nil
}

// Name returns the item's name without the "minecraft:" prefix, or "" for air.
func (t ItemType) Name() string { return t.name }

// IsAir reports whether this is the empty item.
func (t ItemType) IsAir() bool { return t.name == "" }

// Item returns the item type with the given name ("stone" or "minecraft:stone").
// ok is false when no supported protocol version knows the item.
func Item(name string) (ItemType, bool) {
	name = trimNamespace(name)
	if name == "" || name == "air" {
		return ItemType{}, true
	}
	if !itemKnown(name) {
		return ItemType{}, false
	}
	return ItemType{name: name}, true
}

// MustItem is like Item but panics when the item is unknown.
func MustItem(name string) ItemType {
	t, ok := Item(name)
	if !ok {
		panic("unknown item " + name)
	}
	return t
}

func trimNamespace(name string) string {
	if len(name) > 10 && name[:10] == "minecraft:" {
		return name[10:]
	}
	return name
}

// ItemStack is an amount of one item with optional data. The zero value is an empty slot.
// ItemStack is a value: copy it freely; changing a copy does not change an inventory.
type ItemStack struct {
	Type  ItemType
	Count int // 1-99; values below 1 are treated as 1 for non-air items

	Name           Component      // custom name (shown without italics), or nil
	Lore           []Component    // lines below the name
	Glint          *bool          // enchantment glint override, or nil for the item's default
	Enchants       map[string]int // enchantment name (e.g. "sharpness") to level
	Unbreakable    bool
	HideTooltip    bool   // hide additional tooltip lines (attributes, enchantments, ...)
	Model          string // item_model component, e.g. "spa77:rifle"; "" for the default
	Color          int32  // dyed color (leather armor) as 0xRRGGBB; 0 for none
	Potion         string // potion contents for potions and tipped arrows, e.g. "swiftness"
	Profile        *Profile
	MaxStack       int                 // max_stack_size component override, or 0
	Food           bool                // make the item edible (consumable) even if it is not by default
	ConsumeSeconds float64             // how long eating it takes, in seconds; 0 for the vanilla 1.6
	NoSwing        bool                // no arm swing animation when used (swing_animation none)
	Attributes     []AttributeModifier // attribute_modifiers, replacing the item's defaults when set
	Tags           map[string]string   // custom_data: free data for modules, not shown to players
}

// AttributeModifier changes an attribute while the item is in a slot.
type AttributeModifier struct {
	Attribute string // e.g. "attack_damage", "attack_speed", "movement_speed"
	ID        string // modifier id, e.g. "minigame:gun"
	Amount    float64
	Operation string // "add_value", "add_multiplied_base" or "add_multiplied_total"
	Slot      string // "mainhand", "offhand", "head", "chest", "legs", "feet", "hand", "armor", "any"
}

// Profile is a player profile, used for player heads.
type Profile struct {
	Name     string
	UUID     UUID
	Textures string // the "textures" property value (base64), or "" to let the client look it up
}

// NewItem returns count items of the named type. It panics when the item is unknown.
func NewItem(name string, count int) ItemStack {
	return ItemStack{Type: MustItem(name), Count: count}
}

// IsEmpty reports whether the stack is an empty slot.
func (s ItemStack) IsEmpty() bool { return s.Type.IsAir() || s.Count <= 0 }

// WithName returns a copy with a custom name.
func (s ItemStack) WithName(c Component) ItemStack { s.Name = c; return s }

// WithLore returns a copy with lore lines.
func (s ItemStack) WithLore(lines ...Component) ItemStack { s.Lore = lines; return s }

// WithTag returns a copy with a custom_data value set.
func (s ItemStack) WithTag(key, value string) ItemStack {
	t := make(map[string]string, len(s.Tags)+1)
	for k, v := range s.Tags {
		t[k] = v
	}
	t[key] = value
	s.Tags = t
	return s
}

// Tag returns a custom_data value.
func (s ItemStack) Tag(key string) string { return s.Tags[key] }

// WithGlint returns a copy with the glint forced on or off.
func (s ItemStack) WithGlint(on bool) ItemStack { s.Glint = &on; return s }

// Similar reports whether two stacks are the same item with the same data (count ignored).
func (s ItemStack) Similar(o ItemStack) bool {
	if s.Type != o.Type || s.Unbreakable != o.Unbreakable || s.HideTooltip != o.HideTooltip ||
		s.Model != o.Model || s.Color != o.Color || s.Potion != o.Potion || s.MaxStack != o.MaxStack || s.Food != o.Food ||
		s.ConsumeSeconds != o.ConsumeSeconds || s.NoSwing != o.NoSwing || len(s.Attributes) != len(o.Attributes) {
		return false
	}
	for i := range s.Attributes {
		if s.Attributes[i] != o.Attributes[i] {
			return false
		}
	}
	if (s.Glint == nil) != (o.Glint == nil) || (s.Glint != nil && *s.Glint != *o.Glint) {
		return false
	}
	if (s.Name == nil) != (o.Name == nil) || (s.Name != nil && s.Name.PlainText() != o.Name.PlainText()) {
		return false
	}
	if len(s.Lore) != len(o.Lore) || len(s.Enchants) != len(o.Enchants) {
		return false
	}
	for i := range s.Lore {
		if s.Lore[i].PlainText() != o.Lore[i].PlainText() {
			return false
		}
	}
	for k, v := range s.Enchants {
		if o.Enchants[k] != v {
			return false
		}
	}
	if len(s.Tags) != len(o.Tags) {
		return false
	}
	for k, v := range s.Tags {
		if ov, ok := o.Tags[k]; !ok || ov != v {
			return false
		}
	}
	if (s.Profile == nil) != (o.Profile == nil) || (s.Profile != nil && *s.Profile != *o.Profile) {
		return false
	}
	return true
}

// Slot numbers of a player's inventory, as used by Inventory.
const (
	SlotHotbar0   = 0  // hotbar slots are 0-8
	SlotMain0     = 9  // main inventory slots are 9-35
	SlotHelmet    = 36 // armor: 36 helmet, 37 chestplate, 38 leggings, 39 boots
	SlotChest     = 37
	SlotLegs      = 38
	SlotBoots     = 39
	SlotOffhand   = 40
	InventorySize = 41
)

// Inventory is a player's inventory. Get it with Player.Inventory.
type Inventory struct {
	p     *Player
	slots [InventorySize]ItemStack
	held  int // selected hotbar slot, 0-8
	dirty [InventorySize]bool

	state  int32     // the window state number last sent to the client
	cursor ItemStack // the item the player carries on the cursor in an open window

	dragMode  int8  // the drag in progress: 0 none, 1 left, 2 right, 3 middle
	dragSlots []int // the window slots the drag has passed over

	clicking bool         // a click is being applied
	changes  []menuChange // the menu slots it changed, told to OnChange when it is done
}

// Item returns the stack in a slot (see the Slot constants).
func (inv *Inventory) Item(slot int) ItemStack {
	if slot < 0 || slot >= InventorySize {
		return ItemStack{}
	}
	return inv.slots[slot]
}

// SetItem puts a stack in a slot and sends it to the client.
func (inv *Inventory) SetItem(slot int, s ItemStack) {
	if slot < 0 || slot >= InventorySize {
		return
	}
	if s.IsEmpty() {
		s = ItemStack{}
	}
	inv.slots[slot] = s
	inv.p.sendInventorySlot(slot)
	if slot == inv.held || slot >= SlotHelmet {
		inv.p.equipmentChanged()
	}
}

// Clear empties every slot.
func (inv *Inventory) Clear() {
	for i := range inv.slots {
		inv.slots[i] = ItemStack{}
	}
	inv.p.sendInventory()
	inv.p.equipmentChanged()
}

// HeldSlot returns the selected hotbar slot (0-8).
func (inv *Inventory) HeldSlot() int { return inv.held }

// SetHeldSlot selects a hotbar slot.
func (inv *Inventory) SetHeldSlot(slot int) {
	if slot < 0 || slot > 8 || slot == inv.held {
		return
	}
	inv.held = slot
	inv.p.sendHeldSlot()
	inv.p.equipmentChanged()
}

// Held returns the stack in the selected hotbar slot.
func (inv *Inventory) Held() ItemStack { return inv.slots[inv.held] }

// Add puts items into the inventory like a pickup (stacking first, hotbar before the main
// inventory) and returns how many did not fit.
func (inv *Inventory) Add(s ItemStack) int {
	if s.IsEmpty() {
		return 0
	}
	left := s.Count
	max := s.maxStack()
	order := make([]int, 0, 36)
	for i := 0; i < 36; i++ {
		order = append(order, i)
	}
	for _, i := range order {
		cur := inv.slots[i]
		if left > 0 && !cur.IsEmpty() && cur.Similar(s) && cur.Count < max {
			n := min(max-cur.Count, left)
			cur.Count += n
			left -= n
			inv.SetItem(i, cur)
		}
	}
	for _, i := range order {
		if left > 0 && inv.slots[i].IsEmpty() {
			n := min(max, left)
			c := s
			c.Count = n
			left -= n
			inv.SetItem(i, c)
		}
	}
	return left
}

// Count returns how many items of a type the inventory holds (all slots).
func (inv *Inventory) Count(t ItemType) int {
	n := 0
	for _, s := range inv.slots {
		if s.Type == t && !s.IsEmpty() {
			n += s.Count
		}
	}
	return n
}

// Remove takes up to n items of a type (main and hotbar first, then the rest) and returns how
// many it took.
func (inv *Inventory) Remove(t ItemType, n int) int {
	took := 0
	for i := 0; i < InventorySize && took < n; i++ {
		s := inv.slots[i]
		if s.Type != t || s.IsEmpty() {
			continue
		}
		k := min(s.Count, n-took)
		s.Count -= k
		took += k
		inv.SetItem(i, s)
	}
	return took
}

// MaxStackSize returns the item stack limit including a custom override.
func (s ItemStack) MaxStackSize() int { return s.maxStack() }

func (s ItemStack) maxStack() int {
	if s.MaxStack > 0 {
		return s.MaxStack
	}
	return itemMaxStack(s.Type.name)
}

// ClickType is the kind of click in an inventory or menu.
type ClickType int

const (
	ClickLeft ClickType = iota
	ClickRight
	ClickShiftLeft
	ClickShiftRight
	ClickNumberKey // Button holds the hotbar key, 0-8
	ClickMiddle
	ClickDrop    // Q on a slot
	ClickDropAll // Ctrl+Q on a slot
	ClickDouble  // double click
	ClickDrag    // a drag over several slots
	ClickOffhand // F on a slot
	ClickOutside // a click outside the window
)

// MenuClick describes a click in an open menu.
type MenuClick struct {
	Slot   int // the menu slot (0 to size-1), or -1 when the click was not on a menu slot
	Type   ClickType
	Button int // the hotbar key for ClickNumberKey
}

// Menu is a chest-like window of items.
//
// By default every click is cancelled and only reported: OnClick is called on the game loop
// with the slot and the kind of click, and the server's own contents are sent back, so the
// client cannot change anything. This suits menus that are a list of buttons.
//
// With Storage set, the menu is a container the players move items in and out of, as a chest
// or an ender chest works: the server applies the clicks with the vanilla rules (taking,
// stacking, shift-clicking, dragging, number keys, dropping) between the menu and the
// player's own inventory, and sends the result back. A menu shown to several players is one
// container: every change is sent to everyone who has it open. OnChange, if set, is called
// after each change of one of the menu's own slots.
type Menu struct {
	Screen   string // Native container screen name. Empty selects a chest with Rows rows.
	Title    Component
	Rows     int         // 1-6
	Items    []ItemStack // Missing slots are empty
	Storage  bool
	OnClick  func(p *Player, c MenuClick)
	OnChange func(p *Player, slot int, before, after ItemStack)
	OnClose  func(p *Player)

	viewers map[*Player]struct{} // the players showing this menu
}

// OpenMenu shows a menu to the player, closing any open one (without calling its OnClose).
// Changing m.Items afterwards has no effect until Player.UpdateMenu is called.
func (p *Player) OpenMenu(m *Menu) {
	if !p.online {
		return
	}
	if m.Rows < 1 {
		m.Rows = 1
	}
	if m.Rows > 6 {
		m.Rows = 6
	}
	if p.menu != nil && p.menu != m {
		p.menu.removeViewer(p)
	}
	p.returnCursor()
	p.menu = m
	m.addViewer(p)
	p.windowID = p.windowID%100 + 1
	p.sendOpenMenu()
}

// UpdateMenu sends the open menu's items again; call it after changing them.
func (p *Player) UpdateMenu() {
	if p.menu != nil {
		p.sendMenuItems()
	}
}

// OpenedMenu returns the open menu, or nil.
func (p *Player) OpenedMenu() *Menu { return p.menu }

// Viewers returns the players who have the menu open, forgetting those who have left.
func (m *Menu) Viewers() []*Player {
	out := make([]*Player, 0, len(m.viewers))
	for p := range m.viewers {
		if p.online && p.menu == m {
			out = append(out, p)
			continue
		}
		delete(m.viewers, p)
	}
	return out
}

// CloseMenu closes the open menu (OnClose is called).
func (p *Player) CloseMenu() {
	if p.menu == nil {
		return
	}
	m := p.menu
	p.menu = nil
	m.removeViewer(p)
	p.returnCursor()
	p.sendCloseMenu()
	if m.OnClose != nil {
		m.OnClose(p)
	}
}

// menuClosedByClient is called when the client closes the window itself.
func (p *Player) menuClosedByClient() {
	if p.menu == nil {
		return
	}
	m := p.menu
	p.menu = nil
	m.removeViewer(p)
	p.returnCursor()
	if m.OnClose != nil {
		m.OnClose(p)
	}
}

// returnCursor puts the item on the cursor back into the inventory, as vanilla does when a
// window closes, and drops what does not fit in front of the player.
func (p *Player) returnCursor() {
	c := normStack(p.inv.cursor)
	p.inv.cursor = ItemStack{}
	p.inv.dragMode, p.inv.dragSlots = 0, nil
	if c.IsEmpty() {
		return
	}
	if left := p.inv.Add(c); left > 0 {
		c.Count = left
		p.throwIntoWorld(c)
	}
}

// InventoryClick describes a click in the player's own inventory (no menu open).
type InventoryClick struct {
	Slot   int // Inventory slot (see the Slot constants), or -1 outside the window
	Type   ClickType
	Button int
}
