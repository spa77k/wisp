package server

import (
	"bufio"
	"compress/gzip"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRCON(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{RCONPassword: "pw", MaxPlayers: 5})
	logged := &syncBuffer{}
	s.log = &Logger{out: logged, now: time.Now}
	go s.loop()
	defer func() { s.Stop(); <-s.loopDone }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go s.serveRCON(ln)

	nc, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(nc)
	req := func(id, typ int32, body string) (int32, int32, string) {
		t.Helper()
		if err := writeRCON(nc, id, typ, body); err != nil {
			t.Fatal(err)
		}
		rid, rtyp, rbody, err := readRCON(br)
		if err != nil {
			t.Fatal(err)
		}
		return rid, rtyp, rbody
	}

	if id, _, _ := req(1, rconCommand, "list"); id != -1 {
		t.Fatal("ran a command before logging in")
	}
	if id, typ, _ := req(2, rconAuth, "pw"); id != 2 || typ != rconAuthReply {
		t.Fatalf("login: id %d type %d", id, typ)
	}
	if id, typ, body := req(3, rconCommand, "list"); id != 3 || typ != rconResponse || body != "There are 0 of a max of 5 players online: " {
		t.Fatalf("list: %d %d %q", id, typ, body)
	}
	if _, _, body := req(4, rconCommand, "minecraft:whitelist off"); !strings.Contains(body, "turned off") {
		t.Fatalf("whitelist off: %q", body)
	}
	// The health check's list is not logged, other commands are.
	if log := logged.String(); strings.Contains(log, "/list") || !strings.Contains(log, "Rcon issued server command: /minecraft:whitelist off") {
		t.Fatalf("log: %q", log)
	}
}

func TestRCONWrongPassword(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{RCONPassword: "pw"})
	a, b := net.Pipe()
	defer a.Close()
	go s.rconSession(b)
	a.SetDeadline(time.Now().Add(5 * time.Second))
	writeRCON(a, 1, rconAuth, "nope")
	id, _, _, err := readRCON(a)
	if err != nil || id != -1 {
		t.Fatalf("wrong password: id %d, %v", id, err)
	}
}

func TestLoggerArchives(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 12, 10, 23, 59, 0, 0, time.Local)
	now := day
	if err := os.WriteFile(filepath.Join(dir, "latest.log"), []byte("old run\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(filepath.Join(dir, "latest.log"), day, day)

	l, err := newLogger(io.Discard, dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	l.Infof("first")
	now = day.Add(2 * time.Minute) // next day
	l.Infof("second")
	l.Close()

	gz := func(name string) string {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(zr)
		return string(b)
	}
	if got := gz("2026-12-10-1.log.gz"); got != "old run\n" {
		t.Errorf("previous run: %q", got)
	}
	if got := gz("2026-12-10-2.log.gz"); got != "[23:59:00 INFO]: first\n" {
		t.Errorf("day before: %q", got)
	}
	latest, _ := os.ReadFile(filepath.Join(dir, "latest.log"))
	if string(latest) != "[00:01:00 INFO]: second\n" {
		t.Errorf("latest.log: %q", latest)
	}
}

// TestRCONLongReplyEndsWithSentinel checks a reply longer than one packet comes in parts of
// the same id, and an empty response packet sent after the command comes back after the last
// part, so clients know where the reply ends.
func TestRCONLongReplyEndsWithSentinel(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, Config{RCONPassword: "pw"})
	long := strings.Repeat("0123456789", 1000)
	s.RegisterCommand(Command{Name: "long", Run: func(c *CommandContext) error { c.Reply(Text(long)); return nil }})
	go s.loop()
	defer func() { s.Stop(); <-s.loopDone }()

	a, b := net.Pipe()
	defer a.Close()
	go s.rconSession(b)
	a.SetDeadline(time.Now().Add(5 * time.Second))
	go func() {
		writeRCON(a, 1, rconAuth, "pw")
		writeRCON(a, 2, rconCommand, "long")
		writeRCON(a, 3, rconResponse, "")
		writeRCON(a, 4, rconCommand, "list")
		writeRCON(a, 5, rconResponse, "")
	}()
	if id, _, _, err := readRCON(a); err != nil || id != 1 {
		t.Fatalf("login: %d %v", id, err)
	}
	read := func(cmdID, endID int32) (string, int) {
		var out strings.Builder
		parts := 0
		for {
			id, typ, body, err := readRCON(a)
			if err != nil {
				t.Fatal(err)
			}
			if typ != rconResponse {
				t.Fatalf("type %d", typ)
			}
			switch id {
			case cmdID:
				out.WriteString(body)
				parts++
			case endID:
				if body != "" {
					t.Fatalf("sentinel came back with %q", body)
				}
				return out.String(), parts
			default:
				t.Fatalf("unexpected id %d", id)
			}
		}
	}
	if got, parts := read(2, 3); got != long || parts != 3 {
		t.Fatalf("long reply: %d bytes in %d parts", len(got), parts)
	}
	if got, _ := read(4, 5); !strings.HasPrefix(got, "There are 0") {
		t.Fatalf("list after a long reply: %q", got)
	}
}
