package server

import (
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---- player lists (whitelist and operators) ----

// playerList matches players by UUID or by name (case-insensitive).
type playerList struct {
	names map[string]string // lower-case name -> name as written
	uuids map[UUID]string
}

func newPlayerList(entries []string) *playerList {
	l := &playerList{names: map[string]string{}, uuids: map[UUID]string{}}
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if u, ok := ParseUUID(e); ok {
			l.uuids[u] = e
		} else {
			l.names[strings.ToLower(e)] = e
		}
	}
	return l
}

func (l *playerList) contains(id UUID, name string) bool {
	if _, ok := l.uuids[id]; ok {
		return true
	}
	_, ok := l.names[strings.ToLower(name)]
	return ok
}

func (l *playerList) size() int { return len(l.names) + len(l.uuids) }

func (l *playerList) entries() []string {
	out := make([]string, 0, l.size())
	for _, n := range l.names {
		out = append(out, n)
	}
	for _, u := range l.uuids {
		out = append(out, u)
	}
	sort.Strings(out)
	return out
}

// access holds the whitelist and operators. Logins read it from their own goroutines.
type access struct {
	mu          sync.RWMutex
	whitelist   *playerList
	whitelistOn bool
	ops         *playerList
}

// allows reports whether a player may join. Operators may always join, as in vanilla.
func (a *access) allows(id UUID, name string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return !a.whitelistOn || a.ops.contains(id, name) || a.whitelist.contains(id, name)
}

func (a *access) isOp(id UUID, name string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ops.contains(id, name)
}

// setWhitelist turns the whitelist on or off and reports whether it changed.
func (a *access) setWhitelist(on bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	changed := a.whitelistOn != on
	a.whitelistOn = on
	return changed
}

func (a *access) whitelistEntries() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.whitelist.entries()
}

// ---- time between logins from one IP ----

type throttle struct {
	mu    sync.Mutex
	every time.Duration
	last  map[string]time.Time
}

func newThrottle(every time.Duration) *throttle {
	return &throttle{every: every, last: map[string]time.Time{}}
}

// allow reports whether a login from this address may go ahead, and records it.
func (t *throttle) allow(addr net.Addr) bool {
	if t.every <= 0 {
		return true
	}
	ip := addr.String()
	if a, ok := addr.(*net.TCPAddr); ok {
		ip = a.IP.String()
	}
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.last) > 4096 {
		for k, v := range t.last {
			if now.Sub(v) >= t.every {
				delete(t.last, k)
			}
		}
	}
	if v, ok := t.last[ip]; ok && now.Sub(v) < t.every {
		t.last[ip] = now // keep refusing a client that retries without waiting
		return false
	}
	t.last[ip] = now
	return true
}

// ---- packets from one client ----

// A client may send packetLimit packets per packetWindow (500 a second on average), so one
// client cannot flood the game loop's queue.
const (
	packetWindow = 7 * time.Second
	packetLimit  = 500 * 7
)

type packetLimiter struct {
	start time.Time
	n     int
}

// allow counts a packet and reports whether the client is still within the limit.
func (l *packetLimiter) allow(now time.Time) bool {
	if now.Sub(l.start) >= packetWindow {
		l.start, l.n = now, 0
	}
	l.n++
	return l.n <= packetLimit
}
