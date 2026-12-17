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
	mu     sync.Mutex
	queue  [][]byte      // packets waiting for writeLoop
	queued int           // bytes in queue
	wake   chan struct{} // tells writeLoop that queue has packets
	closed chan struct{}
	once   sync.Once
	enc    atomic.Pointer[cfb8] // nil while unencrypted
	onFull func()               // called when the send queue overflows
	trail  packetTrail          // the last play packets written, for disconnect logs
}

// maxQueued is how many bytes may wait for a client before it counts as not reading. The
// packets of one send always go in, so a client is never dropped for a large join.
const maxQueued = 4 << 20

func newConn(nc net.Conn) *Conn {
	c := newQueue(nc)
	c.br = bufio.NewReaderSize(nc, 4096)
	go c.writeLoop()
	return c
}

// newQueue returns a connection that queues packets, with nothing writing them yet.
func newQueue(nc net.Conn) *Conn {
	return &Conn{nc: nc, wake: make(chan struct{}, 1), closed: make(chan struct{})}
}

func (c *Conn) close() {
	c.once.Do(func() {
		close(c.closed)
		c.nc.Close()
		c.mu.Lock()
		c.queue, c.queued = nil, 0
		c.mu.Unlock()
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

func (c *Conn) send(b []byte) bool { return c.sendBatch([][]byte{b}) }

// sendBatch queues packets to be written in order. It closes the connection when more than
// maxQueued bytes are still waiting.
func (c *Conn) sendBatch(pkts [][]byte) bool {
	c.mu.Lock()
	select {
	case <-c.closed:
		c.mu.Unlock()
		return false
	default:
	}
	if c.queued >= maxQueued {
		c.mu.Unlock()
		if c.onFull != nil {
			c.onFull()
		}
		c.close()
		return false
	}
	for _, b := range pkts {
		c.queued += len(b)
	}
	// writeLoop is woken by the packet that finds the queue empty, and takes the later ones with it
	first := len(c.queue) == 0
	c.queue = append(c.queue, pkts...)
	c.mu.Unlock()
	if first {
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}
	return true
}

// take returns the queued packets and empties the queue, giving it the buffer of spare.
func (c *Conn) take(spare [][]byte) [][]byte {
	c.mu.Lock()
	out := c.queue
	c.queue, c.queued = spare[:0], 0
	c.mu.Unlock()
	return out
}

// writeLoop writes everything queued in one go. Plain connections use writev without copying;
// encrypted ones encrypt into a private buffer, because packets are shared between connections.
func (c *Conn) writeLoop() {
	var bufs [][]byte
	var out net.Buffers // outside the loop: WriteTo takes its address, which moves it to the heap
	var encBuf []byte
	for {
		select {
		case <-c.closed:
			return
		case <-c.wake:
		}
		bufs = c.take(bufs)
		if len(bufs) == 0 {
			continue
		}
		for _, b := range bufs {
			c.trail.record(b)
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
			out = bufs
			_, err = out.WriteTo(c.nc)
		}
		clear(bufs)
		if cap(bufs) > 4096 { // after a large join: do not keep its room
			bufs = nil
		}
		if err != nil {
			c.close()
			return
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
