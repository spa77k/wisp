// Package spleef is a small example module: a 48x48 snow floor over the void.
// Blocks break the moment a player starts digging, players who fall below y=40 return to
// the spawn, and the floor is rebuilt every two minutes.
package spleef

import (
	"github.com/spa77k/wisp/server"
)

const (
	floorY       = 64
	floorMin     = -24
	floorMax     = 23
	fallY        = 40
	restoreTicks = 2400 // two minutes
)

// Spleef is the module.
type Spleef struct {
	s    *server.Server
	snow server.BlockState
}

func init() { server.RegisterModule("spleef", func() server.Module { return New() }) }

// New returns the module.
func New() *Spleef { return &Spleef{snow: server.MustBlock("snow_block")} }

func (g *Spleef) Name() string { return "spleef" }

func (g *Spleef) Init(s *server.Server) error {
	g.s = s
	s.World().SetSpawn(server.Location{X: 0.5, Y: floorY + 1, Z: 0.5})
	g.restore()
	return nil
}

func inFloor(x, y, z int) bool {
	return y == floorY && x >= floorMin && x <= floorMax && z >= floorMin && z <= floorMax
}

func (g *Spleef) OnDig(p *server.Player, d server.Dig) {
	if d.Status != server.DigStarted || !inFloor(d.X, d.Y, d.Z) {
		return
	}
	if g.s.World().Block(d.X, d.Y, d.Z) == g.snow {
		g.s.World().SetBlock(d.X, d.Y, d.Z, server.Air)
	}
}

func (g *Spleef) OnMove(p *server.Player) {
	if p.Location().Y < fallY {
		p.Teleport(g.s.World().Spawn())
		g.s.Broadcast(server.Text(p.Name() + " fell"))
	}
}

func (g *Spleef) OnTick(tick int64) {
	if tick%restoreTicks == 0 {
		g.restore()
	}
}

func (g *Spleef) restore() {
	g.s.World().Fill(floorMin, floorY, floorMin, floorMax, floorY, floorMax, g.snow)
}
