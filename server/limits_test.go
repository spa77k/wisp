package server

import (
	"bufio"
	"bytes"
	"net"
	"testing"
	"time"
)

func TestAccess(t *testing.T) {
	notch, _ := ParseUUID("069a79f4-44e9-4726-a5be-fca90e38aaf5")
	a := &access{whitelist: newPlayerList([]string{" Alice ", "069a79f4-44e9-4726-a5be-fca90e38aaf5", ""}), ops: newPlayerList([]string{"Admin"})}
	if a.whitelist.size() != 2 {
		t.Fatalf("size %d", a.whitelist.size())
	}
	if !a.allows(OfflineUUID("Bob"), "Bob") {
		t.Fatal("a whitelist that is off refused someone")
	}
	a.setWhitelist(true)
	cases := []struct {
		name string
		id   UUID
		want bool
	}{
		{"alice", OfflineUUID("alice"), true},
		{"Bob", OfflineUUID("Bob"), false},
		{"Renamed", notch, true},
		{"admin", OfflineUUID("admin"), true}, // operators may always join
	}
	for _, c := range cases {
		if got := a.allows(c.id, c.name); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if a.setWhitelist(true) || !a.setWhitelist(false) {
		t.Error("setWhitelist does not report changes")
	}
}

func TestThrottle(t *testing.T) {
	t.Parallel()
	th := newThrottle(50 * time.Millisecond)
	a := &net.TCPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 1000}
	a2 := &net.TCPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 2000}
	b := &net.TCPAddr{IP: net.IPv4(5, 6, 7, 8), Port: 1000}
	if !th.allow(a) || th.allow(a2) || !th.allow(b) {
		t.Fatal("only the second login from the same IP is refused")
	}
	time.Sleep(60 * time.Millisecond)
	if !th.allow(a) {
		t.Fatal("refused after waiting")
	}
	if off := newThrottle(0); !off.allow(a) || !off.allow(a) {
		t.Fatal("0 must not limit")
	}
}

func TestReadPacketLimit(t *testing.T) {
	read := func(b []byte) error {
		c := &Conn{br: bufio.NewReader(bytes.NewReader(b))}
		_, _, err := c.readPacket()
		return err
	}
	big := packet(0x02, make([]byte, maxPacketLen-1))
	if err := read(big); err != nil {
		t.Fatalf("packet at the limit: %v", err)
	}
	if err := read(packet(0x02, make([]byte, maxPacketLen))); err == nil {
		t.Fatal("accepted a packet over the limit")
	}
	if err := read(big[:100]); err == nil {
		t.Fatal("accepted a truncated packet")
	}
}
