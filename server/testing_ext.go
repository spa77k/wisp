package server

// Test helpers for gameplay events. Each sends one action as the client would.

// MoveTo moves a player like Move, also passing the client's on-ground flag, so fall
// distance and LandHandler work.
func (t *TestServer) MoveTo(p *Player, x, y, z float64, onGround bool) {
	if p.pendingTeleport {
		t.handle(event{kind: evTeleportConfirm, p: p, teleportID: p.tid})
	}
	t.handle(event{kind: evMove, p: p, x: x, y: y, z: z, hasPos: true, onGround: onGround})
}

// Look turns a player.
func (t *TestServer) Look(p *Player, yaw, pitch float32) {
	t.handle(event{kind: evLook, p: p, yaw: yaw, pitch: pitch, hasRot: true, onGround: p.onGround})
}

// UseItem right-clicks with the item in a hand.
func (t *TestServer) UseItem(p *Player, hand Hand) {
	if hand == MainHand && !p.inv.Held().IsEmpty() {
		p.usingSince = t.tick
	}
	t.fireUseItem(p, hand)
}

// ReleaseItem stops using an item (releases a bow).
func (t *TestServer) ReleaseItem(p *Player) { t.fireReleaseItem(p) }

// InteractBlock right-clicks a block without placing anything.
func (t *TestServer) InteractBlock(p *Player, x, y, z int, face int8) {
	t.fireInteractBlock(p, x, y, z, face, MainHand)
}

// Place tries to place the held block at a position and reports whether it was placed.
func (t *TestServer) Place(p *Player, x, y, z int) bool {
	b, ok := Block(p.inv.Held().Type.Name())
	if !ok || b == Air {
		return false
	}
	return t.firePlace(p, x, y, z, b, MainHand)
}

// Attack makes attacker hit target.
func (t *TestServer) Attack(attacker, target *Player) {
	attacker.sendSwing()
	t.fireAttack(attacker, target)
}

// AttackEntity makes a player hit an entity.
func (t *TestServer) AttackEntity(p *Player, e *Entity) { t.fireAttackEntity(p, e) }

// InteractEntity right-clicks an entity.
func (t *TestServer) InteractEntity(p *Player, e *Entity) { t.fireInteractEntity(p, e, nil, MainHand) }

// InteractPlayer right-clicks another player.
func (t *TestServer) InteractPlayer(p, other *Player) { t.fireInteractEntity(p, nil, other, MainHand) }

// ClickMenu clicks a slot of the open menu.
func (t *TestServer) ClickMenu(p *Player, slot int, typ ClickType) {
	if p.menu == nil {
		return
	}
	t.fireMenuClick(p, MenuClick{Slot: slot, Type: typ})
}

// CloseMenu closes the open menu as the client does (Escape).
func (t *TestServer) CloseMenu(p *Player) { p.menuClosedByClient() }

// ClickInventory clicks a slot of the player's own inventory and reports whether it was allowed.
func (t *TestServer) ClickInventory(p *Player, slot int, typ ClickType) bool {
	return t.fireInventoryClick(p, InventoryClick{Slot: slot, Type: typ})
}

// Drop presses Q (all: Ctrl+Q) and reports whether the item was dropped.
func (t *TestServer) Drop(p *Player, all bool) bool { return t.fireDrop(p, all) }

// SwapHands presses F and reports whether the hands were swapped.
func (t *TestServer) SwapHands(p *Player) bool { return t.fireSwapHands(p) }

// SelectSlot selects a hotbar slot.
func (t *TestServer) SelectSlot(p *Player, slot int) { t.fireHeldSlot(p, slot) }

// Sneak starts or stops sneaking.
func (t *TestServer) Sneak(p *Player, v bool) { t.fireSneak(p, v) }

// Sprint starts or stops sprinting.
func (t *TestServer) Sprint(p *Player, v bool) { t.fireSprint(p, v) }

// Fly starts or stops flying (double jump when flight is allowed).
func (t *TestServer) Fly(p *Player, v bool) { t.fireFly(p, v) }

// Swing swings the arm (left click in the air).
func (t *TestServer) Swing(p *Player) { t.fireSwing(p, MainHand) }

// Pickup makes a player touch a dropped item.
func (t *TestServer) Pickup(p *Player, e *Entity) { t.firePickup(p, e) }

// ProjectileHit reports a projectile hitting a player (or a block when target is nil).
func (t *TestServer) ProjectileHit(e *Entity, target *Player, x, y, z int) {
	t.fireProjectileHit(e, target, nil, target == nil, x, y, z)
}

// RequestRespawn clicks "Respawn" on the death screen.
func (t *TestServer) RequestRespawn(p *Player) { t.fireRespawnRequest(p) }

// Titles returns the titles shown to a player since the last call, each as "title|subtitle".
func (t *TestServer) Titles(p *Player) []string {
	out := p.titles
	p.titles = nil
	return out
}

// ActionBars returns the action bar texts shown to a player since the last call.
func (t *TestServer) ActionBars(p *Player) []string {
	out := p.actionBars
	p.actionBars = nil
	return out
}

// Sounds returns the sounds played to a player since the last call.
func (t *TestServer) Sounds(p *Player) []string {
	out := p.sounds
	p.sounds = nil
	return out
}

// RunPosted runs the functions given to Server.Post (the test server has no loop of its own).
func (t *TestServer) RunPosted() {
	for {
		select {
		case e := <-t.events:
			t.handle(e)
		default:
			return
		}
	}
}
