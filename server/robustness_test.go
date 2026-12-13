package server

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMoveFarAwayIsClamped(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("a")
	// a chunk coordinate that would make the view loops run past the end of int32
	x := (float64(1<<31-1) - float64(ts.cfg.ViewDistance)) * 16
	done := make(chan struct{})
	go func() {
		ts.Move(p, x, 65, 0.5)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the move did not return")
	}
	if p.x != maxHorizontal {
		t.Fatalf("x = %v, want %v", p.x, maxHorizontal)
	}
}

func TestChunkCoordStaysInRange(t *testing.T) {
	for _, v := range []float64{1e300, -1e300, 34359738224} {
		if c := chunkCoord(v); c > maxChunkCoord || c < -maxChunkCoord {
			t.Fatalf("chunkCoord(%v) = %d", v, c)
		}
	}
	if c := chunkCoord(-1); c != -1 {
		t.Fatalf("chunkCoord(-1) = %d", c)
	}
}

func TestClosingMenuReturnsCursor(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("a")
	m := &Menu{Rows: 1, Storage: true, Items: []ItemStack{NewItem("stone", 10)}}
	p.OpenMenu(m)
	p.containerClicked(clickPacket{windowID: p.openWindow(), slot: 0, mode: clickPickup})
	if p.inv.cursor.Count != 10 {
		t.Fatalf("cursor %v", p.inv.cursor)
	}
	p.menuClosedByClient()
	if !p.inv.cursor.IsEmpty() || p.inv.Item(0).Count != 10 {
		t.Fatalf("cursor %v, hotbar %v", p.inv.cursor, p.inv.Item(0))
	}

	// opening another menu also puts the cursor back
	p.OpenMenu(m)
	p.containerClicked(clickPacket{windowID: p.openWindow(), slot: m.slotCount() + 27, mode: clickPickup})
	if p.inv.cursor.Count != 10 {
		t.Fatalf("cursor %v", p.inv.cursor)
	}
	p.OpenMenu(&Menu{Rows: 1})
	if !p.inv.cursor.IsEmpty() || p.inv.Item(0).Count != 10 {
		t.Fatalf("cursor %v, hotbar %v", p.inv.cursor, p.inv.Item(0))
	}
}

func TestCannotAttackSelf(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("a")
	if e, other := ts.entityTarget(p, p.eid); e != nil || other != nil {
		t.Fatal("a player can target themselves")
	}
}

func TestPacketLimiter(t *testing.T) {
	var l packetLimiter
	now := time.Now()
	for i := 0; i < packetLimit; i++ {
		if !l.allow(now) {
			t.Fatalf("packet %d refused", i)
		}
	}
	if l.allow(now) {
		t.Fatal("a packet over the limit was allowed")
	}
	if !l.allow(now.Add(packetWindow)) {
		t.Fatal("the limit did not reset")
	}
}

func TestStepHandlesOnlyQueuedEvents(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	var again func()
	again = func() {
		ran++
		ts.post(event{kind: evFunc, fn: again}) // queues another event while being handled
	}
	ts.post(event{kind: evFunc, fn: again})
	ts.step(time.Now())
	if ran != 1 {
		t.Fatalf("handled %d events in one tick, want 1", ran)
	}
}

func TestLogKeepsLinesWhenArchiveFails(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC)
	now := day
	l, err := newLogger(io.Discard, dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Infof("first day")
	// the archive name is taken by a directory, so archiving fails
	if err := os.Mkdir(filepath.Join(dir, "2026-01-01-1.log.gz"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	now = day.Add(2 * time.Minute)
	l.Infof("second day")
	b, err := os.ReadFile(filepath.Join(dir, "latest.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "first day") || !strings.Contains(string(b), "second day") {
		t.Fatalf("latest.log = %q", b)
	}
}
