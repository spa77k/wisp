package server

import (
	"bufio"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
	"unicode/utf8"
)

// RCON (the Source RCON protocol, as vanilla implements it). Commands run as an operator
// named "Rcon", and their replies come back as plain English text.

const (
	rconResponse  = 0
	rconCommand   = 2
	rconAuth      = 3
	rconAuthReply = 2

	rconMaxRequest  = 4096 + 10 // id, type, body and two NULs
	rconMaxResponse = 4096      // replies are split into packets of this size
	rconMaxClients  = 8
)

func (s *Server) serveRCON(ln net.Listener) {
	sem := make(chan struct{}, rconMaxClients)
	var delay time.Duration
	for {
		nc, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || s.stopping() {
				return
			}
			delay = acceptBackoff(delay)
			s.log.Warnf("rcon accept: %v (retrying in %v)", err, delay)
			if !s.sleep(delay) {
				return
			}
			continue
		}
		delay = 0
		select {
		case sem <- struct{}{}:
		default:
			nc.Close()
			continue
		}
		go func() {
			defer func() { <-sem }()
			defer nc.Close()
			s.rconSession(nc)
		}()
	}
}

func (s *Server) rconSession(nc net.Conn) {
	br := bufio.NewReader(nc)
	authed := false
	for {
		nc.SetReadDeadline(time.Now().Add(5 * time.Minute))
		id, typ, body, err := readRCON(br)
		if err != nil {
			return
		}
		nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		switch {
		case typ == rconAuth:
			if subtle.ConstantTimeCompare([]byte(body), []byte(s.cfg.RCONPassword)) == 1 {
				authed = true
				writeRCON(nc, id, rconAuthReply, "")
			} else {
				s.log.Warnf("RCON login failed from %s", nc.RemoteAddr())
				time.Sleep(time.Second)
				writeRCON(nc, -1, rconAuthReply, "")
			}
		case typ == rconCommand && authed:
			// health checks ask for the player list every few seconds: logging each would bury
			// everything else
			if commandName(body) != "list" {
				s.log.Infof("Rcon issued server command: /%s", body)
			}
			lines, err := s.Execute("Rcon", body)
			out := strings.Join(lines, "\n")
			if err != nil {
				out = err.Error()
			}
			for {
				n := min(len(out), rconMaxResponse)
				for n < len(out) && n > 0 && !utf8.RuneStart(out[n]) {
					n-- // do not split a character
				}
				if err := writeRCON(nc, id, rconResponse, out[:n]); err != nil {
					return
				}
				out = out[n:]
				if out == "" {
					break
				}
			}
		case typ == rconResponse && authed:
			// Clients send an empty response packet after a command and read until it comes
			// back, so they know where a reply split into several packets ends (as mcrcon does).
			if err := writeRCON(nc, id, rconResponse, ""); err != nil {
				return
			}
		default:
			writeRCON(nc, -1, rconAuthReply, "")
		}
	}
}

func readRCON(r io.Reader) (id, typ int32, body string, err error) {
	var n int32
	if err = binary.Read(r, binary.LittleEndian, &n); err != nil {
		return
	}
	if n < 10 || n > rconMaxRequest {
		return 0, 0, "", fmt.Errorf("rcon packet length %d", n)
	}
	buf := make([]byte, n)
	if _, err = io.ReadFull(r, buf); err != nil {
		return
	}
	id = int32(binary.LittleEndian.Uint32(buf[0:4]))
	typ = int32(binary.LittleEndian.Uint32(buf[4:8]))
	b := buf[8:]
	if len(b) < 2 || b[len(b)-1] != 0 {
		return 0, 0, "", errors.New("rcon packet not terminated")
	}
	body, _, _ = strings.Cut(string(b[:len(b)-1]), "\x00")
	return id, typ, body, nil
}

func writeRCON(w io.Writer, id, typ int32, body string) error {
	buf := make([]byte, 12, 14+len(body))
	binary.LittleEndian.PutUint32(buf[0:4], uint32(10+len(body)))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(id))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(typ))
	buf = append(buf, body...)
	buf = append(buf, 0, 0)
	_, err := w.Write(buf)
	return err
}
