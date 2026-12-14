package blockupdate

import (
	"strconv"
	"strings"

	"github.com/spa77k/wisp/server"
)

const (
	redstoneMaxPower = 15
	buttonPressTicks = 20
)

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func isWire(b server.BlockState) bool { return b.Name() == "redstone_wire" }

func isTorch(b server.BlockState) bool {
	n := b.Name()
	return n == "redstone_torch" || n == "redstone_wall_torch"
}

func isLever(b server.BlockState) bool { return b.Name() == "lever" }

func isButton(b server.BlockState) bool {
	if !strings.HasSuffix(b.Name(), "_button") {
		return false
	}
	_, ok := b.Property("powered")
	return ok
}

func isLamp(b server.BlockState) bool { return b.Name() == "redstone_lamp" }

func isRedstoneBlock(b server.BlockState) bool { return b.Name() == "redstone_block" }

func isRedstoneish(b server.BlockState) bool {
	return isWire(b) || isTorch(b) || isLever(b) || isButton(b) || isLamp(b) || isRedstoneBlock(b)
}

func poweredProp(b server.BlockState) bool {
	v, ok := b.Property("powered")
	return ok && v == "true"
}

func litProp(b server.BlockState) bool {
	v, ok := b.Property("lit")
	return ok && v == "true"
}

func wirePower(b server.BlockState) int {
	v, ok := b.Property("power")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}
	return n
}

// directSourceSignal is the signal a block gives its neighbours: 15 for a redstone block, a
// powered lever or button, or a lit redstone torch.
func directSourceSignal(b server.BlockState) int {
	switch {
	case isRedstoneBlock(b):
		return redstoneMaxPower
	case isLever(b), isButton(b):
		if poweredProp(b) {
			return redstoneMaxPower
		}
	case isTorch(b):
		if litProp(b) {
			return redstoneMaxPower
		}
	}
	return 0
}

// neighborSignal is the signal reaching (x,y,z) from its six neighbours.
func (m *Module) neighborSignal(x, y, z int) int {
	w := m.s.World()
	best := 0
	for _, d := range neighborDirs {
		nb := w.Block(x+d[0], y+d[1], z+d[2])
		s := 0
		if isWire(nb) {
			s = wirePower(nb)
		} else {
			s = directSourceSignal(nb)
		}
		if s > best {
			best = s
		}
	}
	return best
}

func (m *Module) scheduleRedstoneAround(x, y, z int) {
	w := m.s.World()
	w.ScheduleBlockTick(x, y, z, 1)
	for _, d := range neighborDirs {
		w.ScheduleBlockTick(x+d[0], y+d[1], z+d[2], 1)
	}
	// A torch two blocks away may be attached to a block powered from here.
	for dx := -2; dx <= 2; dx++ {
		for dy := -2; dy <= 2; dy++ {
			for dz := -2; dz <= 2; dz++ {
				if abs(dx)+abs(dy)+abs(dz) != 2 {
					continue
				}
				if isTorch(w.Block(x+dx, y+dy, z+dz)) {
					w.ScheduleBlockTick(x+dx, y+dy, z+dz, 1)
				}
			}
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// scheduleRedstoneAfterChange schedules redstone ticks around (x,y,z) when a redstone
// component is at or next to the changed block.
func (m *Module) scheduleRedstoneAfterChange(x, y, z int) {
	w := m.s.World()
	if isRedstoneish(w.Block(x, y, z)) {
		m.scheduleRedstoneAround(x, y, z)
		return
	}
	for _, d := range neighborDirs {
		if isRedstoneish(w.Block(x+d[0], y+d[1], z+d[2])) {
			m.scheduleRedstoneAround(x, y, z)
			return
		}
	}
}

func (m *Module) tickRedstone(x, y, z int) {
	w := m.s.World()
	b := w.Block(x, y, z)
	switch {
	case isWire(b):
		m.recomputeWire(x, y, z)
	case isTorch(b):
		m.updateTorch(x, y, z)
	case isButton(b):
		m.updateButton(x, y, z)
	case isLamp(b):
		m.updateLamp(x, y, z)
	}
}

type blockKey [3]int

// recomputeWire updates the power and connections of every wire in the horizontal network
// that (x,y,z) belongs to.
func (m *Module) recomputeWire(x, y, z int) {
	w := m.s.World()
	start := blockKey{x, y, z}
	if !isWire(w.Block(x, y, z)) {
		return
	}
	seen := map[blockKey]bool{start: true}
	queue := []blockKey{start}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, d := range horizontal {
			n := blockKey{p[0] + d[0], p[1], p[2] + d[1]}
			if seen[n] {
				continue
			}
			if isWire(w.Block(n[0], n[1], n[2])) {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}

	power := make(map[blockKey]int, len(seen))
	var powerQueue []blockKey
	for p := range seen {
		signal := 0
		for _, d := range neighborDirs {
			nb := w.Block(p[0]+d[0], p[1]+d[1], p[2]+d[2])
			if isWire(nb) {
				continue
			}
			if s := directSourceSignal(nb); s > signal {
				signal = s
			}
		}
		power[p] = signal
		if signal > 1 {
			powerQueue = append(powerQueue, p)
		}
	}
	for len(powerQueue) > 0 {
		p := powerQueue[0]
		powerQueue = powerQueue[1:]
		next := power[p] - 1
		if next <= 0 {
			continue
		}
		for _, d := range horizontal {
			n := blockKey{p[0] + d[0], p[1], p[2] + d[1]}
			if !seen[n] {
				continue
			}
			if next > power[n] {
				power[n] = next
				powerQueue = append(powerQueue, n)
			}
		}
	}

	for p := range seen {
		b := w.Block(p[0], p[1], p[2])
		nb := m.wireState(p[0], p[1], p[2], b, power[p])
		if nb != b {
			w.SetBlock(p[0], p[1], p[2], nb)
		}
	}
}

var wireConnProps = [4]struct {
	prop string
	dx   int
	dz   int
}{
	{"east", 1, 0},
	{"west", -1, 0},
	{"south", 0, 1},
	{"north", 0, -1},
}

func connectsToWire(b server.BlockState) bool {
	return isWire(b) || isTorch(b) || isLever(b) || isButton(b) || isLamp(b) || isRedstoneBlock(b)
}

func (m *Module) wireState(x, y, z int, b server.BlockState, power int) server.BlockState {
	w := m.s.World()
	if nb, ok := b.With("power", strconv.Itoa(power)); ok {
		b = nb
	}
	for _, c := range wireConnProps {
		nb := w.Block(x+c.dx, y, z+c.dz)
		conn := "none"
		switch {
		case connectsToWire(nb):
			conn = "side"
		case nb != server.Air && !isFluidBlock(nb):
			if isWire(w.Block(x+c.dx, y+1, z+c.dz)) {
				conn = "up"
			}
		}
		if st, ok := b.With(c.prop, conn); ok {
			b = st
		}
	}
	return b
}

// torchSupport returns the position of the block a torch is attached to.
func torchSupport(b server.BlockState, x, y, z int) ([3]int, bool) {
	if b.Name() == "redstone_torch" {
		return [3]int{x, y - 1, z}, true
	}
	facing, ok := b.Property("facing")
	if !ok {
		return [3]int{}, false
	}
	switch facing {
	case "north":
		return [3]int{x, y, z + 1}, true
	case "south":
		return [3]int{x, y, z - 1}, true
	case "east":
		return [3]int{x - 1, y, z}, true
	case "west":
		return [3]int{x + 1, y, z}, true
	}
	return [3]int{}, false
}

// supportPowered reports whether a block next to a torch's support powers it. Torches are
// ignored here so two torches cannot keep switching each other off.
func (m *Module) supportPowered(sx, sy, sz int, torch [3]int) bool {
	w := m.s.World()
	for _, d := range neighborDirs {
		nx, ny, nz := sx+d[0], sy+d[1], sz+d[2]
		if [3]int{nx, ny, nz} == torch {
			continue
		}
		nb := w.Block(nx, ny, nz)
		switch {
		case isWire(nb) && wirePower(nb) > 0:
			return true
		case isRedstoneBlock(nb):
			return true
		case (isLever(nb) || isButton(nb)) && poweredProp(nb):
			return true
		}
	}
	return false
}

func (m *Module) updateTorch(x, y, z int) {
	w := m.s.World()
	b := w.Block(x, y, z)
	if !isTorch(b) {
		return
	}
	support, ok := torchSupport(b, x, y, z)
	if !ok {
		w.SetBlock(x, y, z, server.Air)
		return
	}
	sb := w.Block(support[0], support[1], support[2])
	if sb == server.Air || isFluidBlock(sb) {
		w.SetBlock(x, y, z, server.Air)
		return
	}
	newLit := !m.supportPowered(support[0], support[1], support[2], [3]int{x, y, z})
	if litProp(b) == newLit {
		return
	}
	if nb, ok := b.With("lit", boolString(newLit)); ok {
		w.SetBlock(x, y, z, nb)
	}
}

func (m *Module) updateLamp(x, y, z int) {
	w := m.s.World()
	b := w.Block(x, y, z)
	if !isLamp(b) {
		return
	}
	newLit := m.neighborSignal(x, y, z) > 0
	if litProp(b) == newLit {
		return
	}
	if nb, ok := b.With("lit", boolString(newLit)); ok {
		w.SetBlock(x, y, z, nb)
	}
}

func (m *Module) updateButton(x, y, z int) {
	w := m.s.World()
	b := w.Block(x, y, z)
	if !isButton(b) || !poweredProp(b) {
		delete(m.buttonUntil, [3]int{x, y, z})
		return
	}
	now := m.s.TickCount()
	key := [3]int{x, y, z}
	until, ok := m.buttonUntil[key]
	if !ok {
		// A pressed button loaded from a save: release it shortly.
		until = now + buttonPressTicks
		m.buttonUntil[key] = until
	}
	if until > now {
		w.ScheduleBlockTick(x, y, z, int(until-now))
		return
	}
	delete(m.buttonUntil, key)
	if nb, ok := b.With("powered", "false"); ok {
		w.SetBlock(x, y, z, nb)
	}
}
