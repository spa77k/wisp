package server

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"sync"
)

// Packet encoding and decoding for Minecraft 26.1 (protocol 775).
// Compression is not used: a frame is a varint length, the packet id (varint) and the body.

type writer struct {
	b []byte
}

func newWriter() *writer { return &writer{} }

func (w *writer) varint(v int32) {
	u := uint32(v)
	for {
		b := byte(u & 0x7f)
		u >>= 7
		if u != 0 {
			b |= 0x80
		}
		w.b = append(w.b, b)
		if u == 0 {
			return
		}
	}
}

func (w *writer) varlong(v int64) {
	u := uint64(v)
	for {
		b := byte(u & 0x7f)
		u >>= 7
		if u != 0 {
			b |= 0x80
		}
		w.b = append(w.b, b)
		if u == 0 {
			return
		}
	}
}

func (w *writer) u8(v byte) { w.b = append(w.b, v) }
func (w *writer) i8(v int8) { w.b = append(w.b, byte(v)) }
func (w *writer) bool(v bool) {
	if v {
		w.b = append(w.b, 1)
	} else {
		w.b = append(w.b, 0)
	}
}

func (w *writer) i16(v int16) {
	w.b = append(w.b, byte(v>>8), byte(v))
}

func (w *writer) u16(v uint16) { w.i16(int16(v)) }

func (w *writer) i32(v int32) {
	w.b = append(w.b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

func (w *writer) i64(v int64) {
	w.b = append(w.b, byte(v>>56), byte(v>>48), byte(v>>40), byte(v>>32), byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

func (w *writer) f32(v float32) { w.i32(int32(math.Float32bits(v))) }
func (w *writer) f64(v float64) { w.i64(int64(math.Float64bits(v))) }

func (w *writer) str(s string) {
	w.varint(int32(len(s)))
	w.b = append(w.b, s...)
}

func (w *writer) uuid(u UUID) { w.b = append(w.b, u[:]...) }

// position packs x (26 bits), z (26 bits) and y (12 bits) into one long.
func (w *writer) position(x, y, z int) {
	v := (uint64(uint32(x))&0x3ffffff)<<38 | (uint64(uint32(z))&0x3ffffff)<<12 | (uint64(uint32(y)) & 0xfff)
	w.i64(int64(v))
}

// varintLen returns how many bytes v takes as a varint.
func varintLen(v int32) int {
	u := uint32(v)
	n := 1
	for u >= 0x80 {
		u >>= 7
		n++
	}
	return n
}

// putVarint writes v at the start of b, which must be long enough, and returns its length.
func putVarint(b []byte, v int32) int {
	u := uint32(v)
	i := 0
	for u >= 0x80 {
		b[i] = byte(u) | 0x80
		u >>= 7
		i++
	}
	b[i] = byte(u)
	return i + 1
}

// framePacket prefixes a packet (id + body) with its length.
func framePacket(body []byte) []byte {
	out := make([]byte, varintLen(int32(len(body)))+len(body))
	n := putVarint(out, int32(len(body)))
	copy(out[n:], body)
	return out
}

func packet(id int32, body ...[]byte) []byte {
	n := varintLen(id)
	for _, b := range body {
		n += len(b)
	}
	out := make([]byte, varintLen(int32(n))+n)
	off := putVarint(out, int32(n))
	off += putVarint(out[off:], id)
	for _, b := range body {
		off += copy(out[off:], b)
	}
	return out
}

// frameRoom is the room left before a packet in a pooled writer for its length.
const frameRoom = 5

// packetWriters are the writers buildPacket builds packets in. A packet is copied out once
// it is built, since the packets go to other goroutines and are shared between connections.
var packetWriters = sync.Pool{New: func() any { return &writer{b: make([]byte, 0, 512)} }}

// maxPooledWriter is the largest buffer put back in the pool, so one large packet (a chunk)
// does not keep its memory.
const maxPooledWriter = 64 << 10

// buildPacket builds a packet with f writing its body, in a pooled buffer, and returns it
// framed in a new slice of its own.
func buildPacket(id int32, f func(w *writer)) []byte {
	w := packetWriters.Get().(*writer)
	w.b = w.b[:frameRoom]
	w.varint(id)
	f(w)
	n := len(w.b) - frameRoom
	start := frameRoom - varintLen(int32(n))
	putVarint(w.b[start:], int32(n))
	out := make([]byte, len(w.b)-start)
	copy(out, w.b[start:])
	if cap(w.b) <= maxPooledWriter {
		w.b = w.b[:0]
		packetWriters.Put(w)
	}
	return out
}

// body builds a packet body with f.
func body(f func(w *writer)) []byte {
	w := newWriter()
	f(w)
	return w.b
}

type reader struct {
	b   []byte
	off int
	err error
}

func newReader(b []byte) *reader { return &reader{b: b} }

func (r *reader) fail() {
	if r.err == nil {
		r.err = fmt.Errorf("packet too short")
	}
	r.off = len(r.b)
}

func (r *reader) varint() int32 {
	var v uint32
	var s uint
	for {
		if r.off >= len(r.b) {
			r.fail()
			return 0
		}
		b := r.b[r.off]
		r.off++
		v |= uint32(b&0x7f) << s
		if b&0x80 == 0 {
			return int32(v)
		}
		s += 7
		if s > 35 {
			r.fail()
			return 0
		}
	}
}

func (r *reader) u8() byte {
	if r.off >= len(r.b) {
		r.fail()
		return 0
	}
	v := r.b[r.off]
	r.off++
	return v
}

func (r *reader) i8() int8   { return int8(r.u8()) }
func (r *reader) bool() bool { return r.u8() != 0 }

func (r *reader) i16() int16 {
	if r.off+2 > len(r.b) {
		r.fail()
		return 0
	}
	v := int16(uint16(r.b[r.off])<<8 | uint16(r.b[r.off+1]))
	r.off += 2
	return v
}

func (r *reader) i32() int32 {
	if r.off+4 > len(r.b) {
		r.fail()
		return 0
	}
	v := int32(uint32(r.b[r.off])<<24 | uint32(r.b[r.off+1])<<16 | uint32(r.b[r.off+2])<<8 | uint32(r.b[r.off+3]))
	r.off += 4
	return v
}

func (r *reader) i64() int64 {
	if r.off+8 > len(r.b) {
		r.fail()
		return 0
	}
	var v uint64
	for i := 0; i < 8; i++ {
		v = v<<8 | uint64(r.b[r.off+i])
	}
	r.off += 8
	return int64(v)
}

func (r *reader) f32() float32 { return math.Float32frombits(uint32(r.i32())) }
func (r *reader) f64() float64 { return math.Float64frombits(uint64(r.i64())) }

func (r *reader) str() string {
	n := int(r.varint())
	if r.err != nil || n < 0 || r.off+n > len(r.b) {
		r.fail()
		return ""
	}
	s := string(r.b[r.off : r.off+n])
	r.off += n
	return s
}

func (r *reader) uuid() UUID {
	var u UUID
	if r.off+16 > len(r.b) {
		r.fail()
		return u
	}
	copy(u[:], r.b[r.off:r.off+16])
	r.off += 16
	return u
}

func (r *reader) rest() []byte {
	v := r.b[r.off:]
	r.off = len(r.b)
	return v
}

// UUID is a player's 128-bit id.
type UUID [16]byte

// String formats u in the usual dashed form.
func (u UUID) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

// ParseUUID accepts the dashed or undashed hex form.
func ParseUUID(s string) (UUID, bool) {
	var u UUID
	raw, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil || len(raw) != 16 {
		return u, false
	}
	copy(u[:], raw)
	return u, true
}

// OfflineUUID is the UUID an offline-mode server gives a name (same as Java's UUID.nameUUIDFromBytes).
func OfflineUUID(name string) UUID {
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	sum[6] = (sum[6] & 0x0f) | 0x30
	sum[8] = (sum[8] & 0x3f) | 0x80
	return sum
}
