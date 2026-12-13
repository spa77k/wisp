package server

import (
	"bytes"
	"testing"
)

func TestVarIntRoundTrip(t *testing.T) {
	vals := []int32{0, 1, 2, 127, 128, 255, 300, 25565, 1 << 20, -1, -300, -2147483648, 2147483647}
	for _, v := range vals {
		w := newWriter()
		w.varint(v)
		r := newReader(w.b)
		got := r.varint()
		if r.err != nil || got != v {
			t.Fatalf("varint %d -> %d (err %v)", v, got, r.err)
		}
	}
}

func TestStringRoundTrip(t *testing.T) {
	for _, s := range []string{"", "Bot", "日本語の名前", "a b c"} {
		w := newWriter()
		w.str(s)
		r := newReader(w.b)
		if got := r.str(); got != s || r.err != nil {
			t.Fatalf("string %q -> %q (err %v)", s, got, r.err)
		}
	}
}

func TestOfflineUUID(t *testing.T) {
	cases := map[string]string{
		"Bot":   "bb19ef2f-2f95-39a8-8bad-bda3ed373847",
		"Bot2":  "16beaa94-ff1b-37a7-8afb-c22dcb8c16d1",
		"Notch": "b50ad385-829d-3141-a216-7e7d7539ba7f",
	}
	for name, want := range cases {
		if got := OfflineUUID(name).String(); got != want {
			t.Errorf("offlineUUID(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestPositionRoundTrip(t *testing.T) {
	cases := [][3]int{{0, 64, 0}, {-24, 64, 23}, {23, 319, -24}, {-100, -64, 100}}
	for _, c := range cases {
		w := newWriter()
		w.position(c[0], c[1], c[2])
		r := newReader(w.b)
		v := r.i64()
		x, y, z := decodePosition(v)
		if x != c[0] || y != c[1] || z != c[2] {
			t.Errorf("position %v -> (%d,%d,%d)", c, x, y, z)
		}
	}
}

func TestTextComponentNBT(t *testing.T) {
	b := Text("CheckerA fell").nbt()
	want := []byte{0x0a, 0x08, 0x00, 0x04, 't', 'e', 'x', 't', 0x00, 0x0d}
	if !bytes.HasPrefix(b, want) {
		t.Fatalf("unexpected prefix % x", b[:min(len(b), 12)])
	}
	if !bytes.HasSuffix(b, []byte("CheckerA fell\x00")) {
		t.Fatalf("unexpected tail % x", b[max(0, len(b)-14):])
	}
	// anonymousNbt has no root name: the first element tag 0x08 follows the compound tag 0x0a.
	if b[1] != 0x08 {
		t.Fatalf("root name must be omitted, got % x", b[:4])
	}
}

func TestFramePacket(t *testing.T) {
	p := packet(0x2c, body(func(w *writer) { w.i64(123) }))
	r := newReader(p)
	n := r.varint()
	header := r.off
	if int(n) != len(p)-header {
		t.Fatalf("frame length %d, body %d", n, len(p)-header)
	}
	if id := r.varint(); id != 0x2c {
		t.Fatalf("packet id %d", id)
	}
	if v := r.i64(); v != 123 {
		t.Fatalf("payload %d", v)
	}
}
