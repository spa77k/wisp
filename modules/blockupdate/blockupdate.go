// Package blockupdate is a module that adds simple block behaviour to wisp: flowing water and
// lava, falling sand and gravel, growing crops, and basic redstone (wire, torches, levers,
// buttons and lamps).
package blockupdate

import (
	"github.com/spa77k/wisp/server"
)

func init() {
	server.RegisterModuleInfo(server.ModuleInfo{
		Name:        "blockupdate",
		Version:     "1.0.0",
		Description: "Adds fluid flow, falling blocks, crop growth and basic redstone",
		Settings: []server.SettingInfo{
			{Name: "water", Default: true, Description: "Water flows and dries up"},
			{Name: "lava", Default: true, Description: "Lava flows and dries up"},
			{Name: "gravity", Default: true, Description: "Sand and gravel fall"},
			{Name: "crops", Default: true, Description: "Crops grow over time"},
			{Name: "redstone", Default: true, Description: "Redstone wire, torches, levers, buttons and lamps work"},
		},
	}, func(st server.Settings) (server.Module, error) {
		return New(Options{
			Water:    st.Bool("water", true),
			Lava:     st.Bool("lava", true),
			Gravity:  st.Bool("gravity", true),
			Crops:    st.Bool("crops", true),
			Redstone: st.Bool("redstone", true),
		}), nil
	})
}

// Options selects which block behaviours are on.
type Options struct {
	Water    bool
	Lava     bool
	Gravity  bool
	Crops    bool
	Redstone bool
}

// DefaultOptions turns every behaviour on.
func DefaultOptions() Options {
	return Options{Water: true, Lava: true, Gravity: true, Crops: true, Redstone: true}
}

// Module is the blockupdate module.
type Module struct {
	s              *server.Server
	opt            Options
	buttonUntil    map[[3]int]int64
	pendingRestore bool
}

// New returns a blockupdate module with the given options.
func New(opt Options) *Module {
	return &Module{opt: opt, buttonUntil: map[[3]int]int64{}}
}

// Name returns the module name.
func (m *Module) Name() string { return "blockupdate" }

// Init stores the server. A world restored before Init is scheduled now.
func (m *Module) Init(s *server.Server) error {
	m.s = s
	if m.buttonUntil == nil {
		m.buttonUntil = map[[3]int]int64{}
	}
	if m.pendingRestore {
		m.pendingRestore = false
		m.rescheduleAll()
	}
	return nil
}

// OnBlockChange schedules the block ticks needed after a block changed.
func (m *Module) OnBlockChange(x, y, z int, old, new server.BlockState) {
	if m.s == nil {
		return
	}
	if m.opt.Water || m.opt.Lava {
		m.scheduleFluidAround(x, y, z)
	}
	if m.opt.Gravity {
		m.scheduleGravityAfterChange(x, y, z, new)
	}
	if m.opt.Crops && isCrop(new) {
		m.s.World().ScheduleBlockTick(x, y, z, cropInterval)
	}
	if m.opt.Redstone {
		m.scheduleRedstoneAfterChange(x, y, z)
	}
}

// OnBlockTick runs a due block tick.
func (m *Module) OnBlockTick(x, y, z int) {
	if m.s == nil {
		return
	}
	if m.opt.Water || m.opt.Lava {
		m.tickFluid(x, y, z)
	}
	if m.opt.Gravity {
		m.tickGravity(x, y, z)
	}
	if m.opt.Crops {
		m.tickCrop(x, y, z)
	}
	if m.opt.Redstone {
		m.tickRedstone(x, y, z)
	}
}

// OnWorldRestore schedules blocks that came from a saved world.
func (m *Module) OnWorldRestore() {
	if m.s == nil {
		m.pendingRestore = true
		return
	}
	m.rescheduleAll()
}

func (m *Module) rescheduleAll() {
	w := m.s.World()
	snap := w.Snapshot()
	for _, b := range snap.Blocks {
		kind := b.State.Name()
		switch {
		case m.opt.Water && kind == "water", m.opt.Lava && kind == "lava":
			w.ScheduleBlockTick(b.X, b.Y, b.Z, fluidDelay(kind))
		case m.opt.Gravity && isGravityBlock(b.State):
			w.ScheduleBlockTick(b.X, b.Y, b.Z, 2)
		case m.opt.Crops && isCrop(b.State):
			w.ScheduleBlockTick(b.X, b.Y, b.Z, cropInterval)
		case m.opt.Redstone && isRedstoneish(b.State):
			m.scheduleRedstoneAround(b.X, b.Y, b.Z)
		}
	}
}

// OnPlace allows players to place blocks while this module is loaded.
func (m *Module) OnPlace(p *server.Player, x, y, z int, block server.BlockState, hand server.Hand) bool {
	return true
}

// OnDig breaks a block when the player finishes breaking it.
func (m *Module) OnDig(p *server.Player, d server.Dig) {
	if m.s == nil || d.Status != server.DigFinished {
		return
	}
	w := m.s.World()
	b := w.Block(d.X, d.Y, d.Z)
	if b != server.Air && !isFluidBlock(b) {
		w.SetBlock(d.X, d.Y, d.Z, server.Air)
	}
}

// OnInteractBlock toggles levers and presses buttons.
func (m *Module) OnInteractBlock(p *server.Player, x, y, z int, face int8, hand server.Hand) {
	if m.s == nil || !m.opt.Redstone {
		return
	}
	w := m.s.World()
	b := w.Block(x, y, z)
	switch {
	case isLever(b):
		nb, ok := b.With("powered", boolString(!poweredProp(b)))
		if ok {
			w.SetBlock(x, y, z, nb)
		}
	case isButton(b):
		if poweredProp(b) {
			return
		}
		nb, ok := b.With("powered", "true")
		if !ok {
			return
		}
		w.SetBlock(x, y, z, nb)
		m.buttonUntil[[3]int{x, y, z}] = m.s.TickCount() + buttonPressTicks
		w.ScheduleBlockTick(x, y, z, buttonPressTicks)
	}
}

func isFluidBlock(b server.BlockState) bool {
	n := b.Name()
	return n == "water" || n == "lava"
}
