package server

import "testing"

type tickTestModule struct {
	changes  []string
	ticks    [][3]int
	restored int
	saves    []bool
	saveErr  error
}

func (*tickTestModule) Name() string { return "ticktest" }

func (m *tickTestModule) OnBlockChange(x, y, z int, old, new BlockState) {
	m.changes = append(m.changes, old.String()+"->"+new.String())
}

func (m *tickTestModule) OnBlockTick(x, y, z int) {
	m.ticks = append(m.ticks, [3]int{x, y, z})
}

func (m *tickTestModule) OnWorldRestore() { m.restored++ }

func (m *tickTestModule) OnSave(flush bool) error {
	m.saves = append(m.saves, flush)
	return m.saveErr
}

func TestBlockChangeHandler(t *testing.T) {
	m := &tickTestModule{}
	ts, err := NewTestServer(Config{ViewDistance: 4}, m)
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	stone, snow := MustBlock("stone"), MustBlock("snow_block")
	w.SetBlock(1, 64, 2, stone)
	w.SetBlock(1, 64, 2, stone) // no change, no notification
	w.SetBlock(1, 64, 2, snow)
	if len(m.changes) != 2 {
		t.Fatalf("got %d changes, want 2: %v", len(m.changes), m.changes)
	}
	if m.changes[0] != "air->stone" || m.changes[1] != "stone->snow_block" {
		t.Fatalf("unexpected changes: %v", m.changes)
	}
}

func TestScheduledBlockTick(t *testing.T) {
	m := &tickTestModule{}
	ts, err := NewTestServer(Config{ViewDistance: 4}, m)
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	w.ScheduleBlockTick(1, 64, 2, 5)
	if !w.BlockTickPending(1, 64, 2) {
		t.Fatal("tick not pending")
	}
	ts.Tick(4)
	if len(m.ticks) != 0 {
		t.Fatalf("tick ran early: %v", m.ticks)
	}
	w.ScheduleBlockTick(1, 64, 2, 10) // later: the pending tick stays
	ts.Tick(1)
	if len(m.ticks) != 1 || m.ticks[0] != [3]int{1, 64, 2} {
		t.Fatalf("tick did not run: %v", m.ticks)
	}
	if w.BlockTickPending(1, 64, 2) {
		t.Fatal("tick still pending after running")
	}
	w.ScheduleBlockTick(2, 64, 2, 10)
	w.ScheduleBlockTick(2, 64, 2, 2) // earlier replaces the later one
	ts.Tick(2)
	if len(m.ticks) != 2 || m.ticks[1] != [3]int{2, 64, 2} {
		t.Fatalf("rescheduled tick did not run: %v", m.ticks)
	}
	w.ScheduleBlockTick(3, 64, 2, 1)
	w.UnscheduleBlockTick(3, 64, 2)
	ts.Tick(2)
	if len(m.ticks) != 2 {
		t.Fatalf("unscheduled tick ran: %v", m.ticks)
	}
}

func TestSnapshotRestore(t *testing.T) {
	ts, err := NewTestServer(Config{ViewDistance: 4})
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	w.SetBlock(0, 64, 0, MustBlock("stone"))
	w.SetBlock(100, 70, -50, MustBlock("redstone_wire[power=3]"))
	w.SetSign(0, 65, 0, Sign{
		Front: [4]Component{Text("hello"), Text("world"), Text(""), Text("")},
		Color: "red",
	})
	w.SetSpawn(Location{X: 3, Y: 80, Z: -4, Yaw: 90, Pitch: 12})
	w.SetTime(1234, true)
	snap := w.Snapshot()

	// Change the original world, then restore the snapshot into a fresh server.
	w.SetBlock(0, 64, 0, Air)
	w.SetBlock(1, 64, 0, MustBlock("snow_block"))

	m := &tickTestModule{}
	ts2, err := NewTestServer(Config{ViewDistance: 4}, m)
	if err != nil {
		t.Fatal(err)
	}
	w2 := ts2.World()
	w2.SetBlock(5, 64, 5, MustBlock("stone"))
	w2.Restore(snap)
	if got := w2.Block(0, 64, 0); got != MustBlock("stone") {
		t.Fatalf("block 0,64,0 = %v, want stone", got)
	}
	if got := w2.Block(1, 64, 0); got != Air {
		t.Fatalf("old block survived restore: %v", got)
	}
	if got := w2.Block(5, 64, 5); got != Air {
		t.Fatalf("extra block survived restore: %v", got)
	}
	if got := w2.Block(100, 70, -50); got != MustBlock("redstone_wire[power=3]") {
		t.Fatalf("far block = %v", got)
	}
	if sg := w2.SignAt(0, 65, 0); sg == nil || sg.Front[0].PlainText() != "hello" || sg.Color != "red" {
		t.Fatalf("sign = %+v", sg)
	}
	if sp := w2.Spawn(); sp != snap.Spawn {
		t.Fatalf("spawn = %+v, want %+v", sp, snap.Spawn)
	}
	if tod, adv := w2.Time(); tod != 1234 || !adv {
		t.Fatalf("time = %d %v", tod, adv)
	}
	if m.restored != 1 {
		t.Fatalf("restore handler called %d times", m.restored)
	}
}

func TestSaveAll(t *testing.T) {
	m := &tickTestModule{}
	ts, err := NewTestServer(Config{ViewDistance: 4}, m)
	if err != nil {
		t.Fatal(err)
	}
	if lines := ts.Console("save-all"); len(lines) != 2 {
		t.Fatalf("save-all replies = %v", lines)
	}
	ts.Console("save-all flush")
	if len(m.saves) != 2 || m.saves[0] || !m.saves[1] {
		t.Fatalf("save calls = %v", m.saves)
	}
	m.saveErr = errTest
	if lines := ts.Console("save-all"); len(lines) != 2 || lines[1] != "Could not save: disk full" {
		t.Fatalf("failed save reply = %v", lines)
	}
}

var errTest = testError("disk full")

type testError string

func (e testError) Error() string { return string(e) }
