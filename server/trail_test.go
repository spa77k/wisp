package server

import (
	"bytes"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// The trail names the last packets in the receiver's version, merges runs of one packet,
// reads several packets queued as one slice, and keeps only the newest runs.
func TestPacketTrail(t *testing.T) {
	for _, v := range versions {
		var tr packetTrail
		tr.record(v.keepAlivePacket(1)) // before start: ignored
		tr.start()
		tr.record(v.keepAlivePacket(1))
		tr.record(append(v.keepAlivePacket(2), v.keepAlivePacket(3)...))
		tr.record(v.setHealthPacket(20, 20, 5))
		got := tr.describe(v)
		want := "keep_alive x3, set_health"
		if got != want {
			t.Errorf("%s: trail %q, want %q", v.name, got, want)
		}

		for i := 0; i < trailSize; i++ {
			tr.record(v.keepAlivePacket(int64(i)))
			tr.record(v.setHealthPacket(20, 20, 5))
		}
		parts := strings.Split(tr.describe(v), ", ")
		if len(parts) != trailSize || parts[len(parts)-1] != "set_health" {
			t.Errorf("%s: full trail has %d runs ending %q", v.name, len(parts), parts[len(parts)-1])
		}
	}
}

// A connection records what its write loop sends once play starts.
func TestConnRecordsTrail(t *testing.T) {
	t.Parallel()
	a, b := net.Pipe()
	defer b.Close()
	firstRead := make(chan struct{}, 1)
	go func() {
		buf := make([]byte, 64)
		if _, err := b.Read(buf); err != nil {
			return
		}
		firstRead <- struct{}{}
		io.Copy(io.Discard, b)
	}()
	c := newConn(a)
	defer c.close()
	v := versions[0]
	c.send(v.keepAlivePacket(1)) // configuration: not recorded
	select {
	case <-firstRead:
	case <-time.After(time.Second):
		t.Fatal("first packet was not written")
	}
	c.trail.start()
	c.send(v.setHealthPacket(20, 20, 5))
	deadline := time.Now().Add(time.Second)
	for c.trail.describe(v) == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := c.trail.describe(v); got != "set_health" {
		t.Errorf("trail %q, want set_health", got)
	}
}

// A player that leaves without a reason gets the trail logged with their version.
func TestQuitLogsTrail(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ts.log = &Logger{out: &out, now: time.Now}
	p := ts.Join("Alice")
	p.conn.trail.start()
	p.conn.trail.record(p.ver.setHealthPacket(20, 20, 5))
	ts.Quit(p)
	if !strings.Contains(out.String(), "Alice: last packets sent (26.4, oldest first): set_health") {
		t.Errorf("log does not show the trail:\n%s", out.String())
	}
}
