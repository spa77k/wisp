package server

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Conn is one client connection. Packets are queued with send and written by writeLoop.
type Conn struct {
	nc     net.Conn
	br     *bufio.Reader
	sendCh chan []byte
	closed chan struct{}
	once   sync.Once
	enc    atomic.Pointer[cfb8] // nil while unencrypted
	onFull func()               // called when the send queue overflows
	trail  packetTrail          // the last play packets written, for disconnect logs
}

func newConn(nc net.Conn) *Conn {
	c := &Conn{
		nc:     nc,
		br:     bufio.NewReaderSize(nc, 4096),
		sendCh: make(chan []byte, 512),
		closed: make(chan struct{}),
	}
	go c.writeLoop()
	return c
}

func (c *Conn) close() {
	c.once.Do(func() {
		close(c.closed)
		c.nc.Close()
	})
}

// kick sends a disconnect packet and closes the connection after giving it time to arrive.
func (c *Conn) kick(reason []byte) {
	c.send(reason)
	time.Sleep(100 * time.Millisecond)
	c.close()
}

// kickLater is kick without blocking (for the game loop).
func (c *Conn) kickLater(reason []byte) {
	c.send(reason)
	time.AfterFunc(100*time.Millisecond, c.close)
}

func (c *Conn) send(b []byte) bool {
	select {
	case <-c.closed:
		return false
	default:
	}
	select {
	case c.sendCh <- b:
		return true
	case <-c.closed:
		return false
	default:
		if c.onFull != nil {
			c.onFull()
		}
		c.close()
		return false
	}
}

// writeLoop writes every queued packet in one go. Plain connections use writev without copying;
// encrypted ones encrypt into a private buffer, because packets are shared between connections.
func (c *Conn) writeLoop() {
	const maxBatch = 64
	bufs := make(net.Buffers, 0, maxBatch)
	var encBuf []byte
	for {
		select {
		case <-c.closed:
			return
		case b := <-c.sendCh:
			c.trail.record(b)
			bufs = append(bufs[:0], b)
		drain:
			for len(bufs) < maxBatch {
				select {
				case b = <-c.sendCh:
					c.trail.record(b)
					bufs = append(bufs, b)
				default:
					break drain
				}
			}
			c.nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
			var err error
			if enc := c.enc.Load(); enc != nil {
				if encBuf == nil {
					encBuf = make([]byte, 16<<10)
				}
				n := 0
				for _, b := range bufs {
					for len(b) > 0 && err == nil {
						m := copy(encBuf[n:], b)
						enc.XORKeyStream(encBuf[n:n+m], encBuf[n:n+m])
						n += m
						b = b[m:]
						if n == len(encBuf) {
							_, err = c.nc.Write(encBuf)
							n = 0
						}
					}
				}
				if n > 0 && err == nil {
					_, err = c.nc.Write(encBuf[:n])
				}
			} else {
				out := bufs
				_, err = out.WriteTo(c.nc)
			}
			clear(bufs)
			if err != nil {
				c.close()
				return
			}
		}
	}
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
			return 0, errors.New("varint too long")
		}
	}
}

// maxPacketLen bounds packets from clients. Everything this server reads is small
// (the limit leaves room for the 32767-byte plugin message limit).
const maxPacketLen = 64 << 10

func (c *Conn) readPacket() (int32, []byte, error) {
	n, err := readVarInt(c.br)
	if err != nil {
		return 0, nil, err
	}
	if n < 0 || n > maxPacketLen {
		return 0, nil, fmt.Errorf("packet length %d", n)
	}
	var buf []byte
	if n <= 4096 {
		buf = make([]byte, n)
		if _, err := io.ReadFull(c.br, buf); err != nil {
			return 0, nil, err
		}
	} else {
		// Grow only as data arrives, so a peer announcing a large packet cannot reserve memory up front.
		var bb bytes.Buffer
		if _, err := io.CopyN(&bb, c.br, int64(n)); err != nil {
			return 0, nil, err
		}
		buf = bb.Bytes()
	}
	r := newReader(buf)
	id := r.varint()
	if r.err != nil {
		return 0, nil, r.err
	}
	return id, buf[r.off:], nil
}
