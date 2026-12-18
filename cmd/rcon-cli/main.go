// Command rcon-cli sends commands to a server over RCON.
//
//	rcon-cli [--host h] [--port p] [--password pw] [command...]
//
// The defaults come from RCON_HOST (localhost), RCON_PORT (25575) and RCON_PASSWORD.
// With a command it prints the reply and exits; without one it reads commands from stdin.
package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

func main() {
	host := flag.String("host", env("RCON_HOST", "localhost"), "server host")
	port := flag.String("port", env("RCON_PORT", "25575"), "RCON port")
	password := flag.String("password", os.Getenv("RCON_PASSWORD"), "RCON password")
	flag.Parse()

	c, err := dial(net.JoinHostPort(*host, *port), *password)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rcon:", err)
		os.Exit(1)
	}
	defer c.Close()

	if flag.NArg() > 0 {
		out, err := c.run(strings.Join(flag.Args(), " "))
		if err != nil {
			fmt.Fprintln(os.Stderr, "rcon:", err)
			os.Exit(1)
		}
		if out != "" {
			fmt.Println(out)
		}
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	fmt.Print("> ")
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			out, err := c.run(line)
			if err != nil {
				fmt.Fprintln(os.Stderr, "rcon:", err)
				os.Exit(1)
			}
			if out != "" {
				fmt.Println(out)
			}
		}
		fmt.Print("> ")
	}
}

type client struct {
	net.Conn
	id int32
}

// Packet types of the Source RCON protocol.
const (
	typeResponse = 0
	typeCommand  = 2
	typeAuth     = 3
)

func dial(addr, password string) (*client, error) {
	nc, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c := &client{Conn: nc}
	if err := c.login(password); err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

func (c *client) login(password string) error {
	c.SetDeadline(time.Now().Add(15 * time.Second))
	authID, err := c.send(typeAuth, password)
	if err != nil {
		return err
	}
	for {
		id, typ, _, err := c.recv()
		switch {
		case err != nil:
			return err
		case typ == typeResponse:
			// some servers send an empty response before the auth reply
		case id == -1:
			return errors.New("wrong password")
		case id == authID:
			return nil
		default:
			return fmt.Errorf("unexpected reply id %d to login", id)
		}
	}
}

// run sends a command and returns its reply. A long reply comes in several packets, so an
// empty response packet is sent after the command: the server answers it after the last
// part of the reply, which marks the end.
func (c *client) run(cmd string) (string, error) {
	c.SetDeadline(time.Now().Add(15 * time.Second))
	cmdID, err := c.send(typeCommand, cmd)
	if err != nil {
		return "", err
	}
	endID, err := c.send(typeResponse, "")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for {
		id, _, body, err := c.recv()
		if err != nil {
			return "", err
		}
		switch id {
		case cmdID:
			out.WriteString(body)
		case endID, -1: // servers that do not know the empty packet answer it as unauthorized
			return out.String(), nil
		}
	}
}

// send writes a packet with the next id and returns the id.
func (c *client) send(typ int32, body string) (int32, error) {
	c.id++
	buf := make([]byte, 12, 14+len(body))
	binary.LittleEndian.PutUint32(buf[0:4], uint32(10+len(body)))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(c.id))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(typ))
	buf = append(buf, body...)
	buf = append(buf, 0, 0)
	_, err := c.Write(buf)
	return c.id, err
}

func (c *client) recv() (id, typ int32, body string, err error) {
	var n int32
	if err := binary.Read(c, binary.LittleEndian, &n); err != nil {
		return 0, 0, "", err
	}
	if n < 10 || n > 1<<20 {
		return 0, 0, "", fmt.Errorf("bad packet length %d", n)
	}
	resp := make([]byte, n)
	if _, err := io.ReadFull(c, resp); err != nil {
		return 0, 0, "", err
	}
	id = int32(binary.LittleEndian.Uint32(resp[0:4]))
	typ = int32(binary.LittleEndian.Uint32(resp[4:8]))
	return id, typ, strings.TrimRight(string(resp[8:]), "\x00"), nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
