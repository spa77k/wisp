// Command combat runs a small server for check/combat/check.js: a stone platform and a module
// that tells the bot, over chat, about every action the server received. Chat commands:
//
//	die      show the death screen with no health
//	hurt     take two damage
//	health   report the health and food the server has
package main

import (
	"fmt"

	"github.com/spa77k/wisp/launcher"
	"github.com/spa77k/wisp/server"
)

const (
	floorY   = 64
	floorMin = -8
	floorMax = 8
)

type combat struct{ s *server.Server }

func init() { server.RegisterModule("combatcheck", func() server.Module { return &combat{} }) }

func (c *combat) Name() string { return "combatcheck" }

func (c *combat) Init(s *server.Server) error {
	c.s = s
	w := s.World()
	w.SetSpawn(server.Location{X: 0.5, Y: floorY + 1, Z: 0.5})
	w.Fill(floorMin, floorY, floorMin, floorMax, floorY, floorMax, server.MustBlock("stone"))
	return nil
}

func (c *combat) OnJoin(p *server.Player) {
	p.SetHealth(15)
	p.SetFood(10, 5)
	p.Inventory().SetItem(0, server.NewItem("stone", 64))
	apple := server.NewItem("apple", 16)
	apple.Food = true // so the client shows it as edible too
	p.Inventory().SetItem(1, apple)
	c.s.Broadcast(server.Text(fmt.Sprintf("joined health %.1f food %d", p.Health(), p.Food())))
}

func (c *combat) OnChat(p *server.Player, msg string) bool {
	switch msg {
	case "die":
		p.SetHealth(0)
		p.ShowDeathScreen(server.Text("You died!"))
	case "hurt":
		p.Damage(2, nil)
		p.SendMessage(server.Text(fmt.Sprintf("hurt health %.1f", p.Health())))
	case "health":
		p.SendMessage(server.Text(fmt.Sprintf("health %.1f food %d", p.Health(), p.Food())))
	default:
		return false
	}
	return true
}

func (c *combat) OnUseItem(p *server.Player, hand server.Hand, item server.ItemStack) {
	p.SendMessage(server.Text(fmt.Sprintf("used %s hand %d", item.Type.Name(), hand)))
}

func (c *combat) OnConsume(p *server.Player, hand server.Hand, item server.ItemStack) {
	// eat one
	if item.Count > 0 {
		item.Count--
		slot := p.Inventory().HeldSlot()
		if hand == server.OffHand {
			slot = server.SlotOffhand
		}
		p.Inventory().SetItem(slot, item)
	}
	p.SetHealth(20)
	p.SetFood(20, 5)
	p.SendMessage(server.Text(fmt.Sprintf("ate %s health %.1f food %d", item.Type.Name(), p.Health(), p.Food())))
}

func (c *combat) OnReleaseItem(p *server.Player, item server.ItemStack, ticks int) {
	p.SendMessage(server.Text(fmt.Sprintf("release %s after %d", item.Type.Name(), ticks)))
}

func (c *combat) OnPlace(p *server.Player, x, y, z int, b server.BlockState, hand server.Hand) bool {
	p.SendMessage(server.Text(fmt.Sprintf("place %d %d %d %s", x, y, z, b.Name())))
	return true
}

func (c *combat) OnSneak(p *server.Player, sneaking bool) {
	p.SendMessage(server.Text(fmt.Sprintf("sneak %v", sneaking)))
}

func (c *combat) OnSprint(p *server.Player, sprinting bool) {
	p.SendMessage(server.Text(fmt.Sprintf("sprint %v", sprinting)))
}

func (c *combat) OnSwing(p *server.Player, hand server.Hand) {
	p.SendMessage(server.Text("swing"))
}

func (c *combat) OnLand(p *server.Player, distance float64) {
	p.SendMessage(server.Text(fmt.Sprintf("land %.1f", distance)))
}

func (c *combat) OnRespawnRequest(p *server.Player) {
	p.SendMessage(server.Text("respawn"))
	p.Respawn(c.s.World().Spawn())
}

func main() { launcher.Main() }
