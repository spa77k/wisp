// Command check-entity runs a small server for check/entity/check.js: it fills a floor, spawns
// one of every entity the network side handles and reports what the clients do with them in
// chat, so the mineflayer check can look for those messages.
//
//	go run ./check/entity
//
// The port comes from SERVER_PORT (default 25583), as in cmd/wisp.
package main

import (
	"os"

	"github.com/spa77k/wisp/server"
)

type demo struct {
	s *server.Server
}

func (d *demo) Name() string { return "entitydemo" }

func (d *demo) Init(s *server.Server) error {
	d.s = s
	w := s.World()
	w.SetSpawn(server.Location{X: 0.5, Y: 65, Z: 0.5})
	w.Fill(-8, 64, -8, 8, 64, 8, server.MustBlock("stone"))
	// a wall for the ender pearl to hit
	w.Fill(6, 64, -2, 6, 70, 2, server.MustBlock("stone"))
	return nil
}

func (d *demo) OnJoin(p *server.Player) {
	// Everybody but the newcomer stops seeing them: the check looks at this.
	for _, other := range d.s.Players() {
		if other != p {
			other.HidePlayer(p)
			other.SendMessage(server.Text("hidden " + p.Name()))
		}
	}
	if len(d.s.Players()) > 1 {
		return // the entities are already there
	}

	w := d.s.World()
	stand := w.SpawnEntity(server.KindArmorStand, server.Location{X: 3.5, Y: 65, Z: 0.5, Yaw: 90})
	stand.SetCustomName(server.Text("Stand"), true)
	stand.SetArmorStandParts(true, false)
	stand.SetEquipment(server.SlotHelmet, server.NewItem("diamond_helmet", 1))

	item := w.DropItem(server.Location{X: 1.5, Y: 65.5, Z: 0.5}, server.NewItem("diamond", 2), 0, 0, 0)
	item.SetPickupDelay(100000)

	block := w.SpawnEntity(server.KindBlockDisplay, server.Location{X: -1.5, Y: 65, Z: 0.5})
	block.SetBlock(server.MustBlock("stone"))
	block.SetScale(0.5)

	text := w.SpawnEntity(server.KindTextDisplay, server.Location{X: -1.5, Y: 67, Z: 0.5})
	text.SetText(server.Text("hi"))

	area := w.SpawnEntity(server.KindInteraction, server.Location{X: -3.5, Y: 65, Z: 0.5})
	area.SetInteractionSize(2, 2)

	tnt := w.SpawnEntity(server.KindTNT, server.Location{X: 0.5, Y: 65, Z: -2.5})
	tnt.SetFuse(60)

	// a projectile that flies into the wall
	w.LaunchProjectile(server.KindEnderPearl, server.Location{X: 0.5, Y: 66, Z: -1.5}, 0.8, 0, 0, p)
}

func (d *demo) OnPickup(p *server.Player, e *server.Entity) bool {
	d.s.Broadcast(server.Text("pickup " + string(e.Kind())))
	return true
}

func (d *demo) OnAttackEntity(p *server.Player, e *server.Entity) {
	d.s.Broadcast(server.Text("attack " + string(e.Kind())))
}

func (d *demo) OnInteractEntity(p *server.Player, e *server.Entity, other *server.Player, hand server.Hand) {
	switch {
	case e != nil:
		d.s.Broadcast(server.Text("interact " + string(e.Kind())))
	case other != nil:
		d.s.Broadcast(server.Text("interact player " + other.Name()))
	}
}

func (d *demo) OnProjectileHit(e *server.Entity, target *server.Player, entity *server.Entity, hitBlock bool, x, y, z int) bool {
	switch {
	case target != nil:
		d.s.Broadcast(server.Text("projectile " + string(e.Kind()) + " player"))
	case entity != nil:
		d.s.Broadcast(server.Text("projectile " + string(e.Kind()) + " " + string(entity.Kind())))
	case hitBlock:
		d.s.Broadcast(server.Text("projectile " + string(e.Kind()) + " block"))
	}
	return false
}

func main() {
	port := os.Getenv("SERVER_PORT")
	if port == "" {
		port = "25583"
	}
	s, err := server.New(server.Config{Addr: "0.0.0.0:" + port, MOTD: "entity check"}, nil)
	if err != nil {
		panic(err)
	}
	s.Use(&demo{})
	if err := s.Run(); err != nil {
		panic(err)
	}
}
