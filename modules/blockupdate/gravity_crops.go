package blockupdate

import (
	"strconv"

	"github.com/spa77k/wisp/server"
)

const cropInterval = 20

// ---- falling blocks ----

func isGravityBlock(b server.BlockState) bool {
	n := b.Name()
	return n == "sand" || n == "gravel"
}

// isSupport reports whether a block holds up sand or gravel.
func isSupport(b server.BlockState) bool {
	return b != server.Air && !isFluidBlock(b)
}

func (m *Module) scheduleGravityAfterChange(x, y, z int, b server.BlockState) {
	w := m.s.World()
	if isGravityBlock(b) {
		w.ScheduleBlockTick(x, y, z, 2)
	}
	if above := w.Block(x, y+1, z); isGravityBlock(above) {
		w.ScheduleBlockTick(x, y+1, z, 2)
	}
}

func (m *Module) tickGravity(x, y, z int) {
	w := m.s.World()
	b := w.Block(x, y, z)
	if !isGravityBlock(b) {
		return
	}
	if y-1 < -64 {
		return
	}
	below := w.Block(x, y-1, z)
	if isSupport(below) {
		return
	}
	w.SetBlock(x, y, z, server.Air)
	w.SetBlock(x, y-1, z, b)
}

// ---- crops ----

var cropMaxAge = map[string]int{
	"wheat":                 7,
	"carrots":               7,
	"potatoes":              7,
	"beetroots":             3,
	"nether_wart":           3,
	"cocoa":                 2,
	"sweet_berry_bush":      3,
	"sugar_cane":            15,
	"pumpkin_stem":          7,
	"melon_stem":            7,
	"attached_pumpkin_stem": 0,
	"attached_melon_stem":   0,
}

func isCrop(b server.BlockState) bool {
	max, ok := cropMaxAge[b.Name()]
	return ok && max > 0
}

// shouldGrow is a deterministic stand-in for the random tick: about one try in four advances
// the crop, without needing shared random state.
func shouldGrow(tick int64, x, y, z int) bool {
	h := uint64(tick)*0x9e3779b97f4a7c15 ^ uint64(uint32(x))*0xbf58476d1ce4e5b9 ^
		uint64(uint32(y))*0x94d049bb133111eb ^ uint64(uint32(z))*0x2545f4914f6cdd1d
	h ^= h >> 31
	return h%4 == 0
}

func (m *Module) tickCrop(x, y, z int) {
	w := m.s.World()
	b := w.Block(x, y, z)
	max, ok := cropMaxAge[b.Name()]
	if !ok || max <= 0 {
		return
	}
	ageStr, has := b.Property("age")
	if !has {
		return
	}
	age, err := strconv.Atoi(ageStr)
	if err == nil && age < max && shouldGrow(m.s.TickCount(), x, y, z) {
		if nb, ok := b.With("age", strconv.Itoa(age+1)); ok {
			w.SetBlock(x, y, z, nb)
		}
	}
	w.ScheduleBlockTick(x, y, z, cropInterval)
}
