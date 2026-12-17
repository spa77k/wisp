package server

// Extension points for modules that need to react to block changes, run scheduled block
// ticks (fluids, falling blocks, redstone) and world loading.

// BlockChangeHandler is called after a block changes, whether a player, the world API or an
// earlier handler changed it. Handlers must not change the same block synchronously; schedule
// a block tick instead.
type BlockChangeHandler interface {
	OnBlockChange(x, y, z int, old, new BlockState)
}

// BlockTickHandler is called when a tick scheduled with World.ScheduleBlockTick is due.
type BlockTickHandler interface {
	OnBlockTick(x, y, z int)
}

// WorldRestoreHandler is called after World.Restore replaces the world.
type WorldRestoreHandler interface {
	OnWorldRestore()
}

// SaveHandler is called by /save-all. Return an error to report that the save failed.
type SaveHandler interface {
	OnSave(flush bool) error
}

// ScheduleBlockTick calls BlockTickHandler.OnBlockTick at a position after delay ticks.
// Only one tick is pending per position: a shorter delay replaces a longer one and a longer
// delay leaves the pending one alone. delay is at least 1 tick.
func (w *World) ScheduleBlockTick(x, y, z, delay int) {
	if delay < 1 {
		delay = 1
	}
	due := w.s.tick + int64(delay)
	p := blockPos{x, y, z}
	if old, ok := w.ticks[p]; ok && old <= due {
		return
	}
	if w.ticks == nil {
		w.ticks = map[blockPos]int64{}
	}
	w.ticks[p] = due
}

// BlockTickPending reports whether a block tick is scheduled at a position.
func (w *World) BlockTickPending(x, y, z int) bool {
	_, ok := w.ticks[blockPos{x, y, z}]
	return ok
}

// UnscheduleBlockTick removes a pending block tick.
func (w *World) UnscheduleBlockTick(x, y, z int) {
	delete(w.ticks, blockPos{x, y, z})
}

func (w *World) tickBlockTicks() {
	if len(w.ticks) == 0 {
		return
	}
	var due []blockPos
	for p, t := range w.ticks {
		if t <= w.s.tick {
			due = append(due, p)
		}
	}
	if len(due) == 0 {
		return
	}
	sortBlockPos(due)
	for _, p := range due {
		if t, ok := w.ticks[p]; !ok || t > w.s.tick {
			continue // rescheduled while an earlier tick ran
		}
		delete(w.ticks, p)
		for _, m := range w.s.modules {
			if h, ok := m.(BlockTickHandler); ok {
				h.OnBlockTick(p.x, p.y, p.z)
			}
		}
	}
}

func sortBlockPos(list []blockPos) {
	// insertion sort keeps the package free of extra helpers; the due list is small
	for i := 1; i < len(list); i++ {
		v := list[i]
		j := i - 1
		for j >= 0 && lessBlockPos(v, list[j]) {
			list[j+1] = list[j]
			j--
		}
		list[j+1] = v
	}
}

func lessBlockPos(a, b blockPos) bool {
	if a.x != b.x {
		return a.x < b.x
	}
	if a.y != b.y {
		return a.y < b.y
	}
	return a.z < b.z
}

func (s *Server) fireBlockChange(x, y, z int, old, new BlockState) {
	for _, m := range s.modules {
		if h, ok := m.(BlockChangeHandler); ok {
			h.OnBlockChange(x, y, z, old, new)
		}
	}
}

// hasBlockChangeHandler reports whether a module wants to hear about block changes.
func (s *Server) hasBlockChangeHandler() bool {
	for _, m := range s.modules {
		if _, ok := m.(BlockChangeHandler); ok {
			return true
		}
	}
	return false
}

func (s *Server) fireWorldRestore() {
	for _, m := range s.modules {
		if h, ok := m.(WorldRestoreHandler); ok {
			h.OnWorldRestore()
		}
	}
}

// TickCount returns the current tick number (20 ticks per second).
func (s *Server) TickCount() int64 { return s.tick }

// AutoSave reports whether automatic saving is on (/save-on, /save-off).
func (s *Server) AutoSave() bool { return s.autoSave }
