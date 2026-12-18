// Command captureregistry connects to a vanilla server as an offline-mode client and saves
// the Registry Data packets and the Update Tags packet of the configuration state. The files it
// writes are embedded by the server (see server/version.go). Run it for each supported version,
// once answering the known packs request with minecraft:core (names only) and once with nothing
// (full values). The tags are the same either way.
//
// Usage:
//
//	go run ./tools/captureregistry -addr 127.0.0.1:25604 -version 26.4 -known -out server/
package main

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

const (
	// maxPacket bounds a packet's length, compressed or not, so a corrupt length cannot
	// allocate without limit.
	maxPacket = 32 << 20
	// ioTimeout bounds each read and write during login and configuration.
	ioTimeout = 30 * time.Second
)

func main() {
	addr := flag.String("addr", "127.0.0.1:25565", "vanilla server address")
	version := flag.String("version", "26.4", "version name, also the core pack version")
	protocol := flag.Int("protocol", 778, "protocol version")
	known := flag.Bool("known", true, "answer the known packs request with minecraft:core")
	out := flag.String("out", "server", "output directory")
	verbose := flag.Bool("v", false, "log every configuration packet id")
	play := flag.Bool("play", false, "save the play packets sent after the configuration")
	playSecs := flag.Int("playsecs", 2, "how long to record play packets")
	playerName := flag.String("name", "Capture", "player name")
	flag.Parse()

	nc, err := net.DialTimeout("tcp", *addr, 5*time.Second)
	if err != nil {
		fail(err)
	}
	defer nc.Close()
	c := &conn{c: nc, br: bufio.NewReaderSize(nc, 1<<16), threshold: -1}

	// handshake, login start
	c.send(0x00, func(w *buf) {
		w.varint(int32(*protocol))
		w.str(*addr)
		w.u16(25565)
		w.varint(2)
	})
	c.send(0x00, func(w *buf) {
		w.str(*playerName)
		w.uuid([16]byte{})
	})

	// login success (after an optional set compression), then acknowledged
login:
	for {
		id, data := c.readPacket()
		switch id {
		case 0x00: // login disconnect
			fail(fmt.Errorf("disconnected during login: %s", (&buf{b: data}).strRead()))
		case 0x01: // encryption request
			fail(fmt.Errorf("server requires encryption; set online-mode=false on the vanilla server"))
		case 0x02:
			break login
		case 0x03: // set compression
			r := &buf{b: data}
			c.threshold = int(r.varintRead())
			if r.err != nil {
				fail(fmt.Errorf("set compression: %w", r.err))
			}
		default:
			fail(fmt.Errorf("expected login success, got 0x%02x", id))
		}
	}
	c.send(0x03, nil)

	knownPacksID, tagsID := int32(14), int32(13)
	if *protocol >= 777 {
		knownPacksID, tagsID = 15, 14
	}

	var full, tags []byte
	plains := -1
	var registries []string
	var playData []byte
	for {
		id, data := c.readPacket()
		if *verbose {
			fmt.Printf("  config 0x%02x (%d bytes)\n", id, len(data))
		}
		switch id {
		case 0x02: // disconnect
			fail(fmt.Errorf("disconnected during configuration: %s", disconnectReason(data)))
		case 0x04: // keep alive
			c.send(0x04, func(w *buf) { w.b = append(w.b, data...) })
		case knownPacksID:
			c.send(0x07, func(w *buf) {
				if *known {
					w.varint(1)
					w.str("minecraft")
					w.str("core")
					w.str(*version)
				} else {
					w.varint(0)
				}
			})
		case 0x07: // registry data
			name, index, regs := registryInfo(data)
			registries = append(registries, name)
			if name == "minecraft:worldgen/biome" && index >= 0 {
				plains = index
			}
			_ = regs
			full = append(full, frame(append([]byte{0x07}, data...))...)
		case tagsID:
			idBuf := &buf{}
			idBuf.varint(tagsID)
			tags = frame(append(idBuf.b, data...))
		case 0x03: // finish configuration
			if *play {
				c.send(0x03, nil)
				keepAliveID := playKeepAliveID(*protocol)
				deadline := time.Now().Add(time.Duration(*playSecs) * time.Second)
				c.c.SetReadDeadline(deadline)
				for {
					pid, pdata, err := c.read()
					if err != nil {
						break
					}
					if *verbose {
						fmt.Printf("  play 0x%02x (%d bytes)\n", pid, len(pdata))
					}
					if pid == keepAliveID {
						// Answer with the same id so the server does not drop the connection.
						if c.trySend(playKeepAliveServerbound, func(w *buf) { w.b = append(w.b, pdata...) }) != nil {
							break
						}
					}
					idBuf := &buf{}
					idBuf.varint(pid)
					playData = append(playData, frame(append(idBuf.b, pdata...))...)
					if len(playData) > 4<<20 {
						break
					}
				}
			}
			goto done
		default:
			// anything else: ignore
		}
	}
done:
	if *play && len(playData) > 0 {
		if err := os.MkdirAll(*out, 0o755); err != nil {
			fail(err)
		}
		name := filepath.Join(*out, fmt.Sprintf("play_%s.bin", *version))
		if err := os.WriteFile(name, playData, 0o644); err != nil {
			fail(err)
		}
		fmt.Printf("%s: %d bytes\n", name, len(playData))
	}
	suffix := "full"
	if *known {
		suffix = "names"
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(err)
	}
	name := filepath.Join(*out, fmt.Sprintf("registry_%s_%s.bin", *version, suffix))
	if err := os.WriteFile(name, full, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%s: %d registries, %d bytes, plains=%d\n%s\n", name, len(registries), len(full), plains, registries)
	if tags == nil {
		fail(fmt.Errorf("no update tags packet"))
	}
	name = filepath.Join(*out, fmt.Sprintf("registry_%s_tags.bin", *version))
	if err := os.WriteFile(name, tags, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%s: %d bytes\n", name, len(tags))
	if plains >= 0 && *known {
		meta := map[string]int{"biome_plains": plains}
		b, _ := json.Marshal(meta)
		if err := os.WriteFile(filepath.Join(*out, fmt.Sprintf("registry_%s_index.json", *version)), append(b, '\n'), 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

// registryInfo reads the registry name and the index of minecraft:plains, skipping the values.
func registryInfo(data []byte) (string, int, int) {
	r := &buf{b: data}
	name := r.strRead()
	n := int(r.varintRead())
	plains := -1
	for i := 0; i < n && r.err == nil; i++ {
		key := r.strRead()
		if key == "minecraft:plains" {
			plains = i
		}
		if r.bool() {
			r.skipNBT()
		}
	}
	if r.err != nil {
		fail(fmt.Errorf("registry %s: %w", name, r.err))
	}
	return name, plains, n
}

// disconnectReason returns the text of a configuration disconnect reason, an NBT text
// component, when it is a plain string.
func disconnectReason(data []byte) string {
	r := &buf{b: data}
	if r.u8() == 8 {
		n := int(r.readU16())
		if v := r.read(n); r.err == nil {
			return string(v)
		}
	}
	return fmt.Sprintf("%d bytes of text component", len(data))
}

// ---- packets ----

// playKeepAliveServerbound is the play serverbound keep_alive id in 26.2 to 26.4.
const playKeepAliveServerbound = 28

// playKeepAliveID returns the play clientbound keep_alive id of a protocol version.
func playKeepAliveID(protocol int) int32 {
	switch {
	case protocol >= 778:
		return 46
	case protocol >= 777:
		return 45
	default:
		return 44
	}
}

// conn frames packets on the connection, compressing them once the server sets a
// compression threshold (threshold < 0 means no compression).
type conn struct {
	c         net.Conn
	br        *bufio.Reader
	threshold int
}

// send writes a packet, exiting on error.
func (c *conn) send(id int32, f func(w *buf)) {
	if err := c.trySend(id, f); err != nil {
		fail(err)
	}
}

func (c *conn) trySend(id int32, f func(w *buf)) error {
	b := &buf{}
	b.varint(id)
	if f != nil {
		f(b)
	}
	body := b.b
	if c.threshold >= 0 {
		out := &buf{}
		if len(body) >= c.threshold {
			var z bytes.Buffer
			zw := zlib.NewWriter(&z)
			_, _ = zw.Write(body)
			_ = zw.Close()
			out.varint(int32(len(body)))
			out.b = append(out.b, z.Bytes()...)
		} else {
			out.varint(0)
			out.b = append(out.b, body...)
		}
		body = out.b
	}
	c.c.SetWriteDeadline(time.Now().Add(ioTimeout))
	_, err := c.c.Write(frame(body))
	return err
}

// frame prefixes an uncompressed packet with its length, the format of the saved files.
func frame(body []byte) []byte {
	out := &buf{}
	out.varint(int32(len(body)))
	out.b = append(out.b, body...)
	return out.b
}

// read reads one packet and returns its id and payload, inflating it if compressed.
func (c *conn) read() (int32, []byte, error) {
	n, err := readVarInt(c.br)
	if err != nil {
		return 0, nil, err
	}
	if n < 0 || n > maxPacket {
		return 0, nil, fmt.Errorf("bad packet length %d", n)
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(c.br, data); err != nil {
		return 0, nil, err
	}
	if c.threshold >= 0 {
		rd := &buf{b: data}
		size := rd.varintRead()
		if rd.err != nil {
			return 0, nil, rd.err
		}
		if size < 0 || size > maxPacket {
			return 0, nil, fmt.Errorf("bad uncompressed length %d", size)
		}
		data = data[rd.off:]
		if size > 0 {
			zr, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				return 0, nil, err
			}
			out := make([]byte, size)
			if _, err := io.ReadFull(zr, out); err != nil {
				return 0, nil, fmt.Errorf("inflate: %w", err)
			}
			data = out
		}
	}
	rd := &buf{b: data}
	id := rd.varintRead()
	if rd.err != nil {
		return 0, nil, rd.err
	}
	return id, data[rd.off:], nil
}

// readPacket reads one packet of the login or configuration state, giving up after
// ioTimeout and exiting on any error.
func (c *conn) readPacket() (int32, []byte) {
	c.c.SetReadDeadline(time.Now().Add(ioTimeout))
	id, data, err := c.read()
	if err != nil {
		fail(err)
	}
	return id, data
}

func readVarInt(r *bufio.Reader) (int32, error) {
	var v uint32
	var s uint
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		v |= uint32(b&0x7f) << s
		if b&0x80 == 0 {
			return int32(v), nil
		}
		s += 7
		if s > 35 {
			return 0, fmt.Errorf("varint too long")
		}
	}
}

// ---- a small buffer ----

type buf struct {
	b   []byte
	off int
	err error
}

func (b *buf) varint(v int32) {
	u := uint32(v)
	for {
		c := byte(u & 0x7f)
		u >>= 7
		if u != 0 {
			c |= 0x80
		}
		b.b = append(b.b, c)
		if u == 0 {
			return
		}
	}
}

func (b *buf) u16(v uint16)    { b.b = append(b.b, byte(v>>8), byte(v)) }
func (b *buf) uuid(u [16]byte) { b.b = append(b.b, u[:]...) }

func (b *buf) str(s string) {
	b.varint(int32(len(s)))
	b.b = append(b.b, s...)
}

func (b *buf) read(n int) []byte {
	if b.err != nil || n < 0 || n > len(b.b)-b.off {
		if b.err == nil {
			if n < 0 {
				b.err = fmt.Errorf("negative length %d", n)
			} else {
				b.err = fmt.Errorf("packet too short")
			}
		}
		return nil
	}
	v := b.b[b.off : b.off+n]
	b.off += n
	return v
}

func (b *buf) u8() byte {
	v := b.read(1)
	if v == nil {
		return 0
	}
	return v[0]
}

func (b *buf) bool() bool { return b.u8() != 0 }

func (b *buf) varintRead() int32 {
	var v uint32
	var s uint
	for {
		c := b.u8()
		v |= uint32(c&0x7f) << s
		if c&0x80 == 0 {
			return int32(v)
		}
		s += 7
		if s > 35 {
			b.err = fmt.Errorf("varint too long")
			return 0
		}
	}
}

func (b *buf) strRead() string {
	n := int(b.varintRead())
	v := b.read(n)
	return string(v)
}

// varint is used both to write and read; the reader variant is varintRead.
func (b *buf) i32Read() int32 {
	v := b.read(4)
	if v == nil {
		return 0
	}
	return int32(binary.BigEndian.Uint32(v))
}

// maxNBTDepth bounds nested lists and compounds so a corrupt value cannot overflow the stack.
const maxNBTDepth = 512

// skipNBT skips one network NBT value (tag type and payload, the root has no name).
func (b *buf) skipNBT() { b.skipTag(b.u8(), 0) }

func (b *buf) skipTag(t byte, depth int) {
	if b.err != nil {
		return
	}
	if depth > maxNBTDepth {
		b.err = fmt.Errorf("nbt nested too deeply")
		return
	}
	switch t {
	case 0:
	case 1:
		b.read(1)
	case 2:
		b.read(2)
	case 3, 5:
		b.read(4)
	case 4, 6:
		b.read(8)
	case 7:
		b.read(int(b.i32Read()))
	case 8:
		n := int(b.readU16())
		b.read(n)
	case 9:
		elem := b.u8()
		n := int(b.i32Read())
		if n < 0 {
			b.err = fmt.Errorf("negative list length")
			return
		}
		if elem == 0 {
			// TAG_End elements have no payload: there is nothing to skip, whatever the count.
			return
		}
		if n > len(b.b)-b.off {
			// Every other element takes at least one byte.
			b.err = fmt.Errorf("list length %d exceeds the packet", n)
			return
		}
		for i := 0; i < n && b.err == nil; i++ {
			b.skipTag(elem, depth+1)
		}
	case 10:
		for {
			elem := b.u8()
			if elem == 0 || b.err != nil {
				return
			}
			b.skipString()
			b.skipTag(elem, depth+1)
		}
	case 11:
		b.read(4 * int(b.i32Read()))
	case 12:
		b.read(8 * int(b.i32Read()))
	default:
		b.err = fmt.Errorf("unknown nbt tag %d", t)
	}
}

func (b *buf) readU16() uint16 {
	v := b.read(2)
	if v == nil {
		return 0
	}
	return binary.BigEndian.Uint16(v)
}

func (b *buf) skipString() {
	n := int(b.readU16())
	b.read(n)
}
