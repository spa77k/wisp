package server

// Handlers for gameplay events, in addition to those in module.go. As there, a module
// implements the interfaces it needs, and the server calls them on the game loop.
//
// Handlers that return bool decide whether the action happens: true allows it. When several
// modules handle the same event, the action happens only if every one of them allows it.
// Without any handler, the action is refused (the client is sent the server's state again).

// Hand is the hand an action was made with.
type Hand int

const (
	MainHand Hand = 0
	OffHand  Hand = 1
)

// UseItemHandler is called when a player right-clicks with an item, in the air or on a block
// (before InteractBlockHandler). The item is the stack in the hand.
type UseItemHandler interface {
	OnUseItem(p *Player, hand Hand, item ItemStack)
}

// ReleaseItemHandler is called when a player stops using an item, such as releasing a drawn
// bow. ticks is how long the item was used.
type ReleaseItemHandler interface {
	OnReleaseItem(p *Player, item ItemStack, ticks int)
}

// ConsumeHandler is called when a player has kept an item used for its whole consume time
// (eating, drinking). The use ends right after, with ReleaseItemHandler.
type ConsumeHandler interface {
	OnConsume(p *Player, hand Hand, item ItemStack)
}

// InteractBlockHandler is called when a player right-clicks a block.
type InteractBlockHandler interface {
	OnInteractBlock(p *Player, x, y, z int, face int8, hand Hand)
}

// PlaceHandler is called when a player places a block. x, y, z is where the block would go,
// against is the block clicked. Returning true lets the server set block there and take one
// item from the hand (not in creative mode).
type PlaceHandler interface {
	OnPlace(p *Player, x, y, z int, block BlockState, hand Hand) bool
}

// AttackHandler is called when a player hits another player. The server applies no damage.
type AttackHandler interface {
	OnAttack(attacker, target *Player)
}

// AttackEntityHandler is called when a player hits an entity.
type AttackEntityHandler interface {
	OnAttackEntity(p *Player, e *Entity)
}

// InteractEntityHandler is called when a player right-clicks an entity (an armor stand, a
// villager) or another player (target is then nil and other is set).
type InteractEntityHandler interface {
	OnInteractEntity(p *Player, e *Entity, other *Player, hand Hand)
}

// InventoryClickHandler is called when a player clicks in their own inventory (no menu open).
// Returning true keeps the change the client made; otherwise the inventory is sent again.
type InventoryClickHandler interface {
	OnInventoryClick(p *Player, c InventoryClick) bool
}

// DropHandler is called when a player drops the held item (Q). Returning true drops it as an
// item entity in front of the player.
type DropHandler interface {
	OnDrop(p *Player, item ItemStack, all bool) bool
}

// SwapHandsHandler is called when a player presses F. Returning true swaps the main and off hand.
type SwapHandsHandler interface {
	OnSwapHands(p *Player) bool
}

// HeldSlotHandler is called after a player selects another hotbar slot.
type HeldSlotHandler interface {
	OnHeldSlot(p *Player, previous, slot int)
}

// SneakHandler is called when a player starts or stops sneaking.
type SneakHandler interface {
	OnSneak(p *Player, sneaking bool)
}

// SprintHandler is called when a player starts or stops sprinting.
type SprintHandler interface {
	OnSprint(p *Player, sprinting bool)
}

// FlyHandler is called when a player with allowed flight starts or stops flying (for example
// a double jump). Returning false stops the flight.
type FlyHandler interface {
	OnFly(p *Player, flying bool) bool
}

// LandHandler is called when a player lands on the ground after falling. distance is the fall
// distance (see Player.FallDistance), which is then reset.
type LandHandler interface {
	OnLand(p *Player, distance float64)
}

// SwingHandler is called when a player swings their arm (left click), whether or not it hits.
type SwingHandler interface {
	OnSwing(p *Player, hand Hand)
}

// PickupHandler is called when a player touches a dropped item that can be picked up.
// Returning true adds it to the inventory and removes the entity (or leaves the rest when the
// inventory is full).
type PickupHandler interface {
	OnPickup(p *Player, e *Entity) bool
}

// ProjectileHandler is called when a projectile hits a player, an entity or a block.
// Exactly one of target, entity and the block (hitBlock) is set. The projectile is removed
// afterwards unless the handler returns true.
type ProjectileHandler interface {
	OnProjectileHit(e *Entity, target *Player, entity *Entity, hitBlock bool, x, y, z int) bool
}

// RespawnHandler is called when a player on the death screen clicks "Respawn". The module must
// call Player.Respawn; until then the player stays on the death screen.
type RespawnHandler interface {
	OnRespawnRequest(p *Player)
}

// ResourcePackHandler is called with the client's answer to a resource pack: "accepted",
// "declined", "loaded", "failed_download", "invalid_url", "failed_reload", "discarded" or
// "downloaded".
type ResourcePackHandler interface {
	OnResourcePack(p *Player, id UUID, status string)
}

// The fire functions call the handlers. Network code and the test server use them.

func (s *Server) fireUseItem(p *Player, hand Hand) {
	item := p.inv.Held()
	if hand == OffHand {
		item = p.inv.Item(SlotOffhand)
	}
	for _, m := range s.modules {
		if h, ok := m.(UseItemHandler); ok {
			h.OnUseItem(p, hand, item)
		}
	}
}

func (s *Server) fireReleaseItem(p *Player) {
	ticks := p.UsingItemTicks()
	item := p.itemIn(p.usingHand)
	p.stopUsing()
	for _, m := range s.modules {
		if h, ok := m.(ReleaseItemHandler); ok {
			h.OnReleaseItem(p, item, ticks)
		}
	}
}

func (s *Server) fireConsume(p *Player, hand Hand, item ItemStack) {
	for _, m := range s.modules {
		if h, ok := m.(ConsumeHandler); ok {
			h.OnConsume(p, hand, item)
		}
	}
}

func (s *Server) fireInteractBlock(p *Player, x, y, z int, face int8, hand Hand) {
	for _, m := range s.modules {
		if h, ok := m.(InteractBlockHandler); ok {
			h.OnInteractBlock(p, x, y, z, face, hand)
		}
	}
}

// firePlace asks the handlers and places the block when all allow it.
func (s *Server) firePlace(p *Player, x, y, z int, block BlockState, hand Hand) bool {
	allowed, any := true, false
	for _, m := range s.modules {
		if h, ok := m.(PlaceHandler); ok {
			any = true
			if !h.OnPlace(p, x, y, z, block, hand) {
				allowed = false
			}
		}
	}
	if !any || !allowed || y < worldMinY || y >= worldMinY+worldHeight {
		return false
	}
	before := s.world.Block(x, y, z)
	s.world.SetBlock(x, y, z, block)
	if s.world.Block(x, y, z) == before {
		return false // nothing was placed (an unloaded chunk), so nothing is used up
	}
	if p.mode != Creative {
		slot := p.inv.held
		if hand == OffHand {
			slot = SlotOffhand
		}
		it := p.inv.Item(slot)
		it.Count--
		p.inv.SetItem(slot, it)
	}
	return true
}

func (s *Server) fireAttack(attacker, target *Player) {
	if attacker.mode == Spectator {
		// as in vanilla, a spectator clicking a player looks through their eyes
		attacker.SetCamera(target)
		return
	}
	for _, m := range s.modules {
		if h, ok := m.(AttackHandler); ok {
			h.OnAttack(attacker, target)
		}
	}
}

func (s *Server) fireAttackEntity(p *Player, e *Entity) {
	for _, m := range s.modules {
		if h, ok := m.(AttackEntityHandler); ok {
			h.OnAttackEntity(p, e)
		}
	}
}

func (s *Server) fireInteractEntity(p *Player, e *Entity, other *Player, hand Hand) {
	for _, m := range s.modules {
		if h, ok := m.(InteractEntityHandler); ok {
			h.OnInteractEntity(p, e, other, hand)
		}
	}
}

func (s *Server) fireMenuClick(p *Player, c MenuClick) {
	if p.menu != nil && p.menu.OnClick != nil {
		p.menu.OnClick(p, c)
	}
}

func (s *Server) fireInventoryClick(p *Player, c InventoryClick) bool {
	allowed, any := true, false
	for _, m := range s.modules {
		if h, ok := m.(InventoryClickHandler); ok {
			any = true
			if !h.OnInventoryClick(p, c) {
				allowed = false
			}
		}
	}
	return any && allowed
}

func (s *Server) fireDrop(p *Player, all bool) bool {
	item := p.inv.Held()
	if item.IsEmpty() {
		return false
	}
	allowed, any := true, false
	for _, m := range s.modules {
		if h, ok := m.(DropHandler); ok {
			any = true
			if !h.OnDrop(p, item, all) {
				allowed = false
			}
		}
	}
	if !any || !allowed {
		p.sendInventorySlot(p.inv.held) // the client already took the item out of the hand
		return false
	}
	drop := item
	if !all {
		drop.Count = 1
	}
	rest := item
	rest.Count -= drop.Count
	p.inv.SetItem(p.inv.held, rest)
	dx, dy, dz := Direction(p.yaw, p.pitch)
	s.world.DropItem(Location{X: p.x, Y: p.y + 1.3, Z: p.z}, drop, dx*0.3, dy*0.3+0.1, dz*0.3).SetPickupDelay(40)
	return true
}

func (s *Server) fireSwapHands(p *Player) bool {
	allowed, any := true, false
	for _, m := range s.modules {
		if h, ok := m.(SwapHandsHandler); ok {
			any = true
			if !h.OnSwapHands(p) {
				allowed = false
			}
		}
	}
	if !any || !allowed {
		return false
	}
	main, off := p.inv.Held(), p.inv.Item(SlotOffhand)
	p.inv.SetItem(p.inv.held, off)
	p.inv.SetItem(SlotOffhand, main)
	return true
}

func (s *Server) fireHeldSlot(p *Player, slot int) {
	if slot < 0 || slot > 8 || slot == p.inv.held {
		return
	}
	prev := p.inv.held
	p.inv.held = slot
	p.stopUsing()
	p.equipmentChanged()
	for _, m := range s.modules {
		if h, ok := m.(HeldSlotHandler); ok {
			h.OnHeldSlot(p, prev, slot)
		}
	}
}

func (s *Server) fireSneak(p *Player, v bool) {
	if p.sneaking == v {
		return
	}
	p.sneaking = v
	p.metaChanged()
	if v && p.mode == Spectator && p.cameraEID != 0 {
		p.SetCamera(nil) // as in vanilla, sneaking leaves the camera
	}
	for _, m := range s.modules {
		if h, ok := m.(SneakHandler); ok {
			h.OnSneak(p, v)
		}
	}
}

func (s *Server) fireSprint(p *Player, v bool) {
	if p.sprinting == v {
		return
	}
	p.sprinting = v
	p.metaChanged()
	for _, m := range s.modules {
		if h, ok := m.(SprintHandler); ok {
			h.OnSprint(p, v)
		}
	}
}

func (s *Server) fireFly(p *Player, flying bool) {
	if !p.canFly() {
		p.flying = false
		p.sendAbilities()
		return
	}
	allowed := true
	for _, m := range s.modules {
		if h, ok := m.(FlyHandler); ok && !h.OnFly(p, flying) {
			allowed = false
		}
	}
	if allowed {
		p.flying = flying
	} else {
		p.flying = false
		p.sendAbilities()
	}
}

// trackFall updates the fall distance from a client move and fires LandHandler on landing.
func (s *Server) trackFall(p *Player, dy float64, onGround bool) {
	if dy < 0 && !p.flying {
		p.fallDistance -= dy
	}
	if onGround && !p.onGround || onGround && p.fallDistance > 0 {
		d := p.fallDistance
		p.fallDistance = 0
		if d > 0 {
			for _, m := range s.modules {
				if h, ok := m.(LandHandler); ok {
					h.OnLand(p, d)
				}
			}
		}
	}
	if dy > 0 || p.flying {
		p.fallDistance = 0
	}
	p.onGround = onGround
}

func (s *Server) fireSwing(p *Player, hand Hand) {
	p.sendSwing()
	for _, m := range s.modules {
		if h, ok := m.(SwingHandler); ok {
			h.OnSwing(p, hand)
		}
	}
}

func (s *Server) firePickup(p *Player, e *Entity) {
	if e.removed || e.kind != KindItem || e.pickupDelay > 0 || p.dead || p.mode == Spectator {
		return
	}
	allowed, any := true, false
	for _, m := range s.modules {
		if h, ok := m.(PickupHandler); ok {
			any = true
			if !h.OnPickup(p, e) {
				allowed = false
			}
		}
	}
	if !any || !allowed {
		return
	}
	left := p.inv.Add(e.item)
	if left == 0 {
		e.sendCollect(p)
		e.Remove()
		return
	}
	e.item.Count = left
	e.sendMeta()
}

func (s *Server) fireProjectileHit(e *Entity, target *Player, entity *Entity, hitBlock bool, x, y, z int) {
	keep := false
	for _, m := range s.modules {
		if h, ok := m.(ProjectileHandler); ok && h.OnProjectileHit(e, target, entity, hitBlock, x, y, z) {
			keep = true
		}
	}
	if !keep {
		e.Remove()
	}
}

func (s *Server) fireRespawnRequest(p *Player) {
	for _, m := range s.modules {
		if h, ok := m.(RespawnHandler); ok {
			h.OnRespawnRequest(p)
		}
	}
}

func (s *Server) fireResourcePack(p *Player, id UUID, status string) {
	for _, m := range s.modules {
		if h, ok := m.(ResourcePackHandler); ok {
			h.OnResourcePack(p, id, status)
		}
	}
}
