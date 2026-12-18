package server

// Task is a function scheduled with Server.Later or Server.Every.
type Task struct {
	at       int64
	every    int64
	fn       func()
	canceled bool
}

// Cancel stops the task. It is safe to call more than once.
func (t *Task) Cancel() { t.canceled = true }

// Later runs fn on the game loop after the given number of ticks (at least 1).
func (s *Server) Later(ticks int, fn func()) *Task {
	t := &Task{at: s.tick + int64(max(ticks, 1)), fn: fn}
	s.tasks = append(s.tasks, t)
	return t
}

// Every runs fn on the game loop every period ticks, starting after period ticks.
func (s *Server) Every(period int, fn func()) *Task {
	period = max(period, 1)
	t := &Task{at: s.tick + int64(period), every: int64(period), fn: fn}
	s.tasks = append(s.tasks, t)
	return t
}

// Post runs fn on the game loop as soon as possible. Unlike other methods, it may be called
// from any goroutine, so background work (such as an HTTP request) can hand its result back.
func (s *Server) Post(fn func()) { s.post(event{kind: evFunc, fn: fn}) }

func (s *Server) runTasks() {
	if len(s.tasks) == 0 {
		return
	}
	due := s.tasks[:0:0]
	keep := s.tasks[:0]
	for _, t := range s.tasks {
		switch {
		case t.canceled:
		case t.at <= s.tick:
			due = append(due, t)
			if t.every > 0 {
				t.at = s.tick + t.every
				keep = append(keep, t)
			}
		default:
			keep = append(keep, t)
		}
	}
	for i := len(keep); i < len(s.tasks); i++ {
		s.tasks[i] = nil
	}
	s.tasks = keep
	for _, t := range due {
		if !t.canceled {
			s.safeCall("scheduled task", t.fn)
		}
	}
}
