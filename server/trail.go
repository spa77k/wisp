package server

import (
	"fmt"
	"strings"
	"sync"
)

// trailSize is how many runs of packets a connection remembers. Runs of the same packet count
// as one entry, so frequent packets such as entity moves do not push the rest out.
const trailSize = 32

// packetTrail remembers the last play packets written to a connection. A client that fails to
// read a packet just closes the connection, so the server only sees the end of the stream;
// the trail is logged then to show what the client received last.
type packetTrail struct {
	mu     sync.Mutex
	on     bool
	ids    [trailSize]int32
	counts [trailSize]int32
	next   int // slot the next run goes to
	n      int // runs stored
}

// start clears the trail and begins recording. Called when the connection enters play.
func (t *packetTrail) start() {
	t.mu.Lock()
	t.on, t.next, t.n = true, 0, 0
	t.mu.Unlock()
}

// record notes every framed packet in b (uncompressed: length, id, body).
func (t *packetTrail) record(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.on {
		return
	}
	for len(b) > 0 {
		n, k := uvarint(b)
		if k == 0 || int(n) > len(b)-k {
			return
		}
		frame := b[k : k+int(n)]
		b = b[k+int(n):]
		id, j := uvarint(frame)
		if j == 0 {
			return
		}
		t.add(int32(id))
	}
}

func (t *packetTrail) add(id int32) {
	if t.n > 0 {
		last := (t.next + trailSize - 1) % trailSize
		if t.ids[last] == id {
			t.counts[last]++
			return
		}
	}
	t.ids[t.next], t.counts[t.next] = id, 1
	t.next = (t.next + 1) % trailSize
	if t.n < trailSize {
		t.n++
	}
}

// describe lists the recorded packets oldest first, with their names in version v,
// as "name, name x3, ...". It returns "" when nothing was recorded.
func (t *packetTrail) describe(v *version) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	parts := make([]string, 0, t.n)
	for i := 0; i < t.n; i++ {
		slot := (t.next - t.n + i + trailSize) % trailSize
		name := v.playClientboundName(t.ids[slot])
		if c := t.counts[slot]; c > 1 {
			name += fmt.Sprintf(" x%d", c)
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ", ")
}

// uvarint reads a VarInt from b and returns it with the number of bytes read (0 if b ends first
// or the VarInt is too long).
func uvarint(b []byte) (uint32, int) {
	var v uint32
	for i := 0; i < 5 && i < len(b); i++ {
		v |= uint32(b[i]&0x7f) << (7 * i)
		if b[i]&0x80 == 0 {
			return v, i + 1
		}
	}
	return 0, 0
}

// playClientboundName is the name of a clientbound play packet id, without "minecraft:".
func (v *version) playClientboundName(id int32) string {
	v.namesOnce.Do(func() {
		v.playNames = make(map[int32]string, len(v.packet.PlayClientbound))
		for name, i := range v.packet.PlayClientbound {
			v.playNames[i] = strings.TrimPrefix(name, "minecraft:")
		}
	})
	if name, ok := v.playNames[id]; ok {
		return name
	}
	return fmt.Sprintf("0x%02x", id)
}
