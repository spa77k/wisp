package server

import (
	"sort"
)

// SavedBlock is one non-air block in a WorldSnapshot.
type SavedBlock struct {
	X, Y, Z int
	State   BlockState
}

// SavedSign is the text of a sign block in a WorldSnapshot.
type SavedSign struct {
	X, Y, Z int
	Sign    Sign
}

// SavedBlockEntity stores the data at one position in a WorldSnapshot.
type SavedBlockEntity struct {
	X, Y, Z int
	Entity  BlockEntity
}

// WorldSnapshot is everything World.Snapshot copies out of the world: the spawn point, the
// time of day, blocks, block entities and sign text. Entities and players are not included.
type WorldSnapshot struct {
	Spawn         Location
	TimeOfDay     int64
	TimeAdvance   bool
	Blocks        []SavedBlock
	Signs         []SavedSign
	BlockEntities []SavedBlockEntity `json:",omitempty"`
}

// Snapshot returns a copy of the world's blocks, signs, spawn point and time.
func (w *World) Snapshot() WorldSnapshot {
	snap := WorldSnapshot{
		Spawn:       w.spawn,
		TimeOfDay:   w.timeOfDay,
		TimeAdvance: w.timeAdvance,
	}
	coords := make([]chunkPos, 0, len(w.chunks))
	for p, c := range w.chunks {
		if c != nil {
			coords = append(coords, p)
		}
	}
	sort.Slice(coords, func(i, j int) bool {
		if coords[i].x != coords[j].x {
			return coords[i].x < coords[j].x
		}
		return coords[i].z < coords[j].z
	})
	for _, cp := range coords {
		c := w.chunks[cp]
		for si, sec := range c.sections {
			if sec == nil || c.solid[si] == 0 {
				continue
			}
			for i, v := range sec.blocks {
				b := BlockState(v)
				if b == Air {
					continue
				}
				x := int(cp.x)*16 + (i & 15)
				y := worldMinY + si*16 + (i >> 8)
				z := int(cp.z)*16 + ((i >> 4) & 15)
				snap.Blocks = append(snap.Blocks, SavedBlock{X: x, Y: y, Z: z, State: b})
				if len(w.blockEntities) > 0 {
					if e, ok := w.blockEntities[blockPos{x, y, z}]; ok {
						snap.BlockEntities = append(snap.BlockEntities, SavedBlockEntity{X: x, Y: y, Z: z, Entity: e.clone()})
					}
				}
			}
		}
	}
	if len(w.signs) > 0 {
		pos := make([]blockPos, 0, len(w.signs))
		for p := range w.signs {
			pos = append(pos, p)
		}
		sortBlockPos(pos)
		for _, p := range pos {
			snap.Signs = append(snap.Signs, SavedSign{X: p.x, Y: p.y, Z: p.z, Sign: cloneSign(*w.signs[p])})
		}
	}
	return snap
}

// Restore replaces the world with a snapshot: blocks, signs, spawn point, time of day and
// pending block ticks are all replaced. Players online are sent the restored world again.
func (w *World) Restore(snap WorldSnapshot) {
	w.chunks = map[chunkPos]*chunk{}
	w.cache = map[chunkPos]*chunkCache{}
	w.derivedBlocks = 0
	w.signs = map[blockPos]*Sign{}
	w.blockEntities = map[blockPos]BlockEntity{}
	w.ticks = map[blockPos]int64{}
	w.spawn = snap.Spawn
	w.timeOfDay = snap.TimeOfDay
	w.timeAdvance = snap.TimeAdvance
	for _, b := range snap.Blocks {
		w.set(b.X, b.Y, b.Z, b.State)
	}
	for _, e := range snap.BlockEntities {
		if w.validBlockEntity(e.X, e.Y, e.Z, e.Entity) {
			w.blockEntities[blockPos{e.X, e.Y, e.Z}] = e.Entity.clone()
		}
	}
	for _, s := range snap.Signs {
		sg := cloneSign(s.Sign)
		w.signs[blockPos{s.X, s.Y, s.Z}] = &sg
	}
	if len(w.s.players) > 0 {
		for _, p := range w.s.players {
			p.sendTime(w.timeOfDay, w.timeAdvance)
			w.sendInitialChunks(p)
		}
	}
	w.s.fireWorldRestore()
}

// cloneSign returns a copy of a sign whose text shares nothing with the original.
func cloneSign(s Sign) Sign {
	for i := range s.Front {
		s.Front[i] = cloneComponent(s.Front[i])
		s.Back[i] = cloneComponent(s.Back[i])
	}
	return s
}
