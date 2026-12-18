package server

import (
	"slices"
	"strings"
	"testing"
)

func console(s *Server, line string) []string {
	b := &bufferSender{name: "Server"}
	s.cmds.dispatch(s, b, line)
	return b.lines
}

func TestVanillaReplies(t *testing.T) {
	s := newTestServer(t, Config{MaxPlayers: 10})
	cases := []struct{ cmd, want string }{
		{"list", "There are 0 of a max of 10 players online: "},
		{"minecraft:whitelist on", "Whitelist is now turned on"},
		{"whitelist on", "Whitelist is already turned on"},
		{"/minecraft:whitelist off", "Whitelist is now turned off"},
		{"whitelist off", "Whitelist is already turned off"},
		{"whitelist list", "There are no whitelisted players"},
		{"save-all flush", "Saving the game (this may take a moment!)"},
		{"save-off", "Automatic saving is now disabled"},
		{"save-on", "Automatic saving is now enabled"},
		{"tps", "TPS from last 1m, 5m, 15m: 20.0, 20.0, 20.0"},
		{"kick @a bye", "No player was found"},
		{"nonsense", "Unknown or incomplete command. See below for error"},
	}
	for _, c := range cases {
		got := console(s, c.cmd)
		if len(got) == 0 || got[0] != c.want {
			t.Errorf("%s: %q, want %q", c.cmd, got, c.want)
		}
	}
	addPlayer(s, "Alex")
	addPlayer(s, "Steve")
	if got := console(s, "list"); got[0] != "There are 2 of a max of 10 players online: Alex, Steve" {
		t.Errorf("list: %q", got)
	}
}

func TestSayAndTellraw(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Alex")
	plainMessages(p)
	b := &bufferSender{name: "Rcon"}
	s.cmds.dispatch(s, b, "say Restarting in 30 seconds")
	s.cmds.dispatch(s, b, `minecraft:tellraw @a {"text":"Gold","color":"gold"}`)
	if got := plainMessages(p); !slices.Equal(got, []string{"[Rcon] Restarting in 30 seconds", "Gold"}) {
		t.Fatalf("player got %q", got)
	}
	if got := console(s, `tellraw @a {"text":`); len(got) != 1 || !strings.HasPrefix(got[0], "Invalid JSON text") {
		t.Fatalf("broken JSON: %q", got)
	}
}

func TestKick(t *testing.T) {
	s := newTestServer(t, Config{})
	addPlayer(s, "Alex")
	p := addPlayer(s, "Steve")
	got := console(s, "kick steve Go away")
	if len(got) != 1 || got[0] != "Kicked Steve: Go away" || p.Online() {
		t.Fatalf("kick: %q, online %v", got, p.Online())
	}
	if got := console(s, "minecraft:kick @a Restarting"); len(got) != 1 || got[0] != "Kicked Alex: Restarting" {
		t.Fatalf("kick @a: %q", got)
	}
	if len(s.players) != 0 {
		t.Fatal("players left online")
	}
}

func TestPlayerChatAndCommands(t *testing.T) {
	s := newTestServer(t, Config{Ops: []string{"Admin"}})
	a := addPlayer(s, "Alex")
	admin := addPlayer(s, "Admin")
	plainMessages(a)
	plainMessages(admin)

	s.handle(event{kind: evChat, p: a, text: "hello"})
	if got := plainMessages(admin); !slices.Equal(got, []string{"<Alex> hello"}) {
		t.Fatalf("chat: %q", got)
	}
	plainMessages(a)

	s.handle(event{kind: evCommand, p: a, text: "stop"}) // not an operator
	if got := plainMessages(a); len(got) != 1 || !strings.HasPrefix(got[0], "Unknown or incomplete command") || s.stopping() {
		t.Fatalf("non-op ran stop: %q", got)
	}
	s.handle(event{kind: evCommand, p: a, text: "msg admin psst"})
	if got := plainMessages(admin); !slices.Equal(got, []string{"Alex whispers to you: psst"}) {
		t.Fatalf("msg: %q", got)
	}
	s.handle(event{kind: evCommand, p: admin, text: "gamemode creative alex"})
	if a.GameMode() != Creative {
		t.Fatal("game mode not changed")
	}
	if got := plainMessages(admin); !slices.Equal(got, []string{"Set Alex's game mode to Creative Mode"}) {
		t.Fatalf("gamemode: %q", got)
	}
	s.handle(event{kind: evCommand, p: admin, text: "tp alex 10 70 ~5"})
	if l := a.Location(); l.X != 10 || l.Y != 70 || l.Z != 5.5 {
		t.Fatalf("tp: %+v", l)
	}
}

func TestChatLimits(t *testing.T) {
	s := newTestServer(t, Config{})
	p := addPlayer(s, "Alex")
	s.handle(event{kind: evChat, p: p, text: "bad §c colour"})
	if p.Online() {
		t.Fatal("illegal characters allowed")
	}
	p = addPlayer(s, "Steve")
	for range 11 {
		s.handle(event{kind: evChat, p: p, text: "spam"})
	}
	if p.Online() {
		t.Fatal("not kicked for spamming")
	}
	p = addPlayer(s, "Calm")
	for range 30 {
		s.handle(event{kind: evChat, p: p, text: "slow"})
		for range 20 {
			s.tickPlayers()
		}
	}
	if !p.Online() {
		t.Fatal("kicked for chatting once a second")
	}
}

type testModule struct {
	chats []string
}

func (m *testModule) Name() string { return "test" }
func (m *testModule) Init(s *Server) error {
	return s.RegisterCommand(Command{Name: "hello", Run: func(c *CommandContext) error {
		c.Reply(Text("hi " + c.Sender.Name() + " " + strings.Join(c.Args, "+")))
		return nil
	}})
}
func (m *testModule) OnChat(p *Player, msg string) bool {
	m.chats = append(m.chats, msg)
	return msg == "secret"
}

func TestModuleCommandAndChat(t *testing.T) {
	m := &testModule{}
	ts, err := NewTestServer(Config{}, m)
	if err != nil {
		t.Fatal(err)
	}
	a := ts.Join("Alex")
	b := ts.Join("Steve")
	ts.Messages(a)
	ts.Messages(b)
	ts.Command(a, "hello x y")
	if got := ts.Messages(a); !slices.Equal(got, []string{"hi Alex x+y"}) {
		t.Fatalf("module command: %q", got)
	}
	ts.Chat(a, "secret")
	ts.Chat(a, "public")
	if got := ts.Messages(b); !slices.Equal(got, []string{"<Alex> public"}) {
		t.Fatalf("chat handler: %q", got)
	}
	if !slices.Equal(m.chats, []string{"secret", "public"}) {
		t.Fatalf("module saw %q", m.chats)
	}
	if err := ts.RegisterCommand(Command{Name: "list", Run: func(*CommandContext) error { return nil }}); err == nil {
		t.Fatal("registered a taken name")
	}
}

type blockMsgTo struct{ name string }

func (b blockMsgTo) Name() string       { return "blockmsg" }
func (b blockMsgTo) Init(*Server) error { return nil }
func (b blockMsgTo) OnPrivateMessage(from, to *Player, msg string) bool {
	return to.Name() == b.name
}

func TestPrivateMessageHandlerBlocks(t *testing.T) {
	s := newTestServer(t, Config{})
	s.Use(blockMsgTo{name: "Steve"})
	a := addPlayer(s, "Alex")
	st := addPlayer(s, "Steve")
	plainMessages(a)
	plainMessages(st)
	s.handle(event{kind: evCommand, p: a, text: "msg steve psst"})
	if got := plainMessages(st); len(got) != 0 {
		t.Fatalf("blocked message delivered: %q", got)
	}
	if got := plainMessages(a); len(got) != 0 {
		t.Fatalf("blocked message echoed: %q", got)
	}
}

// TestTeleportRelativeIsPerPlayer checks /tp <targets> with ~ moves each player from where
// that player is.
func TestTeleportRelativeIsPerPlayer(t *testing.T) {
	s := newTestServer(t, Config{})
	a := addPlayer(s, "A")
	b := addPlayer(s, "B")
	a.Teleport(Location{X: 10, Y: 70, Z: 10})
	b.Teleport(Location{X: -20, Y: 80, Z: 5})
	console(s, "tp @a ~1 ~ ~-2")
	if l := a.Location(); l.X != 11 || l.Y != 70 || l.Z != 8 {
		t.Fatalf("A went to %+v", l)
	}
	if l := b.Location(); l.X != -19 || l.Y != 80 || l.Z != 3 {
		t.Fatalf("B went to %+v", l)
	}
	if got := console(s, "tp @a ~ ~x 0"); len(got) != 1 || !strings.HasPrefix(got[0], "Usage") {
		t.Fatalf("bad coordinates replied %q", got)
	}
	if l := a.Location(); l.X != 11 {
		t.Fatal("a bad /tp moved a player")
	}
}
