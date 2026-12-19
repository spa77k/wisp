package main

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/spa77k/wisp/server"
)

// startServer runs a wisp server with RCON on a free port and returns the RCON address.
func startServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	s, err := server.New(server.Config{Addr: "127.0.0.1:0", RCONAddr: addr, RCONPassword: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("0123456789", 1000)
	s.RegisterCommand(server.Command{Name: "long", Run: func(c *server.CommandContext) error {
		c.Reply(server.Text(long))
		return nil
	}})
	done := make(chan error, 1)
	go func() { done <- s.Run() }()
	t.Cleanup(func() {
		s.Stop()
		<-done
	})
	for range 1000 {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			return addr
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the server did not start")
	return ""
}

// TestLongReplyAndSeveralCommands checks a reply split into several packets comes back whole,
// and commands after it on the same connection (as in interactive mode) get their own reply.
func TestLongReplyAndSeveralCommands(t *testing.T) {
	addr := startServer(t)
	if _, err := dial(addr, "nope"); err == nil || err.Error() != "wrong password" {
		t.Fatalf("wrong password: %v", err)
	}
	c, err := dial(addr, "pw")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for range 2 {
		out, err := c.run("long")
		if err != nil {
			t.Fatal(err)
		}
		if out != strings.Repeat("0123456789", 1000) {
			t.Fatalf("long reply: %d bytes", len(out))
		}
		out, err = c.run("list")
		if err != nil || !strings.HasPrefix(out, "There are 0") {
			t.Fatalf("list: %q, %v", out, err)
		}
	}
}

// TestEndWhenSentinelIsRejected checks a server that answers the empty packet as
// unauthorized (id -1), as vanilla does, still ends the reply.
func TestEndWhenSentinelIsRejected(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		b, err := ln.Accept()
		if err != nil {
			return
		}
		defer b.Close()
		for {
			var n int32
			if err := binary.Read(b, binary.LittleEndian, &n); err != nil {
				return
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(b, buf); err != nil {
				return
			}
			id := int32(binary.LittleEndian.Uint32(buf[0:4]))
			switch typ := int32(binary.LittleEndian.Uint32(buf[4:8])); typ {
			case typeCommand:
				reply(b, id, typeResponse, "part one, ")
				reply(b, id, typeResponse, "part two")
			default:
				reply(b, -1, typeCommand, "")
			}
		}
	}()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := &client{Conn: a}
	for range 2 {
		out, err := c.run("anything")
		if err != nil || out != "part one, part two" {
			t.Fatalf("got %q, %v", out, err)
		}
	}
}

func reply(w io.Writer, id, typ int32, body string) {
	buf := make([]byte, 12, 14+len(body))
	binary.LittleEndian.PutUint32(buf[0:4], uint32(10+len(body)))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(id))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(typ))
	buf = append(buf, body...)
	buf = append(buf, 0, 0)
	w.Write(buf)
}
