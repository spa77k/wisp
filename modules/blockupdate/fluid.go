package blockupdate

import (
	"strconv"

	"github.com/spa77k/wisp/server"
)

const (
	waterMaxLevel = 7
	lavaMaxLevel  = 3
	waterDelay    = 5
	lavaDelay     = 20
)

var horizontal = [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

var neighborDirs = [6][3]int{
	{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1},
}

func levelBlocks(name string, max int) [16]server.BlockState {
	var out [16]server.BlockState
	for i := range out {
		out[i] = server.MustBlock(name + "[level=" + strconv.Itoa(i) + "]")
	}
	return out
}

var (
	waterStates = levelBlocks("water", waterMaxLevel)
	lavaStates  = levelBlocks("lava", lavaMaxLevel)
)

func fluidOf(b server.BlockState) (kind string, level int, ok bool) {
	name := b.Name()
	if name != "water" && name != "lava" {
		return "", 0, false
	}
	v, has := b.Property("level")
	if !has {
		return "", 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return "", 0, false
	}
	return name, n, true
}

func fluidState(kind string, level int) server.BlockState {
	if kind == "lava" {
		if level > lavaMaxLevel {
			level = lavaMaxLevel
		}
		return lavaStates[level]
	}
	if level > waterMaxLevel {
		level = waterMaxLevel
	}
	return waterStates[level]
}

func fluidMax(kind string) int {
	if kind == "lava" {
		return lavaMaxLevel
	}
	return waterMaxLevel
}

func fluidDelay(kind string) int {
	if kind == "lava" {
		return lavaDelay
	}
	return waterDelay
}

func (m *Module) enabledFluid(kind string) bool {
	if kind == "lava" {
		return m.opt.Lava
	}
	return m.opt.Water
}

// scheduleFluidAround schedules every fluid at or next to (x,y,z), so it notices the change.
func (m *Module) scheduleFluidAround(x, y, z int) {
	w := m.s.World()
	if kind, _, ok := fluidOf(w.Block(x, y, z)); ok && m.enabledFluid(kind) {
		w.ScheduleBlockTick(x, y, z, fluidDelay(kind))
	}
	for _, d := range neighborDirs {
		nx, ny, nz := x+d[0], y+d[1], z+d[2]
		if kind, _, ok := fluidOf(w.Block(nx, ny, nz)); ok && m.enabledFluid(kind) {
			w.ScheduleBlockTick(nx, ny, nz, fluidDelay(kind))
		}
	}
}

func (m *Module) tickFluid(x, y, z int) {
	w := m.s.World()
	b := w.Block(x, y, z)
	kind, level, ok := fluidOf(b)
	if !ok || !m.enabledFluid(kind) {
		return
	}
	maxLevel := fluidMax(kind)

	// Flowing fluid takes the level its neighbours give it, and dries up without a source.
	if level > 0 {
		desired := maxLevel + 1
		if ak, _, ok := fluidOf(w.Block(x, y+1, z)); ok && ak == kind {
			desired = 1
		} else {
			for _, d := range horizontal {
				if nk, nl, ok := fluidOf(w.Block(x+d[0], y, z+d[1])); ok && nk == kind {
					if nl < maxLevel && nl+1 < desired {
						desired = nl + 1
					}
				}
			}
		}
		if desired > maxLevel {
			w.SetBlock(x, y, z, server.Air)
			return
		}
		if desired != level {
			w.SetBlock(x, y, z, fluidState(kind, desired))
			return
		}
	}

	// Flow down first; only spread sideways when it cannot go down.
	below := w.Block(x, y-1, z)
	if isFlowTarget(below, kind) {
		if bk, bl, ok := fluidOf(below); ok && bk == kind {
			if bl <= 1 {
				return
			}
		}
		w.SetBlock(x, y-1, z, fluidState(kind, 1))
		return
	}
	if level >= maxLevel {
		return
	}
	next := level + 1
	for _, d := range horizontal {
		nx, nz := x+d[0], z+d[1]
		nb := w.Block(nx, y, nz)
		if nb == server.Air {
			w.SetBlock(nx, y, nz, fluidState(kind, next))
			continue
		}
		if nk, nl, ok := fluidOf(nb); ok && nk == kind && nl > next {
			w.SetBlock(nx, y, nz, fluidState(kind, next))
		}
	}
}

func isFlowTarget(b server.BlockState, kind string) bool {
	if b == server.Air {
		return true
	}
	nk, _, ok := fluidOf(b)
	return ok && nk == kind
}
