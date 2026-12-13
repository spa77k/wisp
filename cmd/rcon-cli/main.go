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

func dial(addr, password string) (*client, error) {
	nc, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c := &client{Conn: nc}
	id, _, _, err := c.request(3, password)
	if err != nil {
		nc.Close()
		return nil, err
	}
	if id == -1 {
		nc.Close()
		return nil, errors.New("wrong password")
	}
	return c, nil
}

func (c *client) run(cmd string) (string, error) {
	_, _, body, err := c.request(2, cmd)
	return body, err
}

func (c *client) request(typ int32, body string) (int32, int32, string, error) {
	c.id++
	buf := make([]byte, 12, 14+len(body))
	binary.LittleEndian.PutUint32(buf[0:4], uint32(10+len(body)))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(c.id))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(typ))
	buf = append(buf, body...)
	buf = append(buf, 0, 0)
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := c.Write(buf); err != nil {
		return 0, 0, "", err
	}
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
	id := int32(binary.LittleEndian.Uint32(resp[0:4]))
	rtyp := int32(binary.LittleEndian.Uint32(resp[4:8]))
	return id, rtyp, strings.TrimRight(string(resp[8:]), "\x00"), nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
