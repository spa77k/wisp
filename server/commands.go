package server

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// CommandSender is whoever runs a command: a player, the console or RCON.
type CommandSender interface {
	Name() string
	SendMessage(msg Component)
	IsOp() bool
	Player() *Player // nil for the console and RCON
}

// Command is a slash command.
type Command struct {
	Name        string
	Aliases     []string
	Usage       string // arguments, e.g. "<player> [reason]"
	Description string
	OpOnly      bool // players need to be operators (the console and RCON always may)
	Run         func(c *CommandContext) error
}

// CommandContext is passed to Command.Run.
type CommandContext struct {
	Server *Server
	Sender CommandSender
	Label  string   // the name the command was typed with
	Args   []string // the arguments split on spaces
	Input  string   // everything after the label, as typed
}

// Reply sends a message to whoever ran the command.
func (c *CommandContext) Reply(msg Component) { c.Sender.SendMessage(msg) }

// ErrUsage makes the dispatcher show the command's usage.
var ErrUsage = errors.New("usage")

// CommandError is shown to the sender in red.
type CommandError struct{ Msg Component }

func (e *CommandError) Error() string { return e.Msg.PlainText() }

// Fail returns an error that shows msg to the sender.
func Fail(msg Component) error { return &CommandError{Msg: msg} }

type commandMap struct {
	byName map[string]*Command // names and aliases
	list   []*Command
}

func newCommandMap() *commandMap { return &commandMap{byName: map[string]*Command{}} }

func (m *commandMap) register(c Command) error {
	if c.Name == "" || c.Run == nil {
		return errors.New("command needs a name and Run")
	}
	names := append([]string{c.Name}, c.Aliases...)
	for _, n := range names {
		if n != strings.ToLower(n) || strings.ContainsAny(n, " /:") {
			return fmt.Errorf("command name %q must be lower case without spaces, '/' or ':'", n)
		}
		if _, ok := m.byName[n]; ok {
			return fmt.Errorf("command %q is already registered", n)
		}
	}
	cmd := &c
	for _, n := range names {
		m.byName[n] = cmd
	}
	m.list = append(m.list, cmd)
	sort.Slice(m.list, func(i, j int) bool { return m.list[i].Name < m.list[j].Name })
	return nil
}

// visible returns the command names and aliases a sender may use, for the client's command tree.
func (m *commandMap) visible(op bool) []string {
	var out []string
	for n, c := range m.byName {
		if op || !c.OpOnly {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// commandName is the lower-case name in a command line, without "/" and "minecraft:".
func commandName(line string) string {
	label, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "/"), " ")
	return strings.TrimPrefix(strings.ToLower(label), "minecraft:")
}

func (m *commandMap) dispatch(s *Server, sender CommandSender, line string) {
	line = strings.TrimPrefix(strings.TrimSpace(line), "/")
	_, input, _ := strings.Cut(line, " ")
	label := commandName(line)
	cmd, ok := m.byName[label]
	if !ok || (cmd.OpOnly && !sender.IsOp()) {
		sender.SendMessage(Translate("command.unknown.command").Color("red"))
		return
	}
	ctx := &CommandContext{Server: s, Sender: sender, Label: label, Args: strings.Fields(input), Input: strings.TrimSpace(input)}
	var err error
	if !s.safeCall("command /"+label, func() { err = cmd.Run(ctx) }) {
		sender.SendMessage(Text("An unexpected error occurred trying to execute that command").Color("red"))
		return
	}
	var ce *CommandError
	switch {
	case err == nil:
	case errors.Is(err, ErrUsage):
		sender.SendMessage(Text(fmt.Sprintf("Usage: /%s %s", label, cmd.Usage)).Color("red"))
	case errors.As(err, &ce):
		sender.SendMessage(ce.Msg.Color("red"))
	default:
		sender.SendMessage(Text(err.Error()).Color("red"))
	}
}

// ---- console and RCON ----

// bufferSender is an operator sender that collects replies as plain text.
type bufferSender struct {
	name  string
	lines []string
}

func (b *bufferSender) Name() string              { return b.name }
func (b *bufferSender) SendMessage(msg Component) { b.lines = append(b.lines, msg.PlainText()) }
func (b *bufferSender) IsOp() bool                { return true }
func (b *bufferSender) Player() *Player           { return nil }

// ErrStopped is returned by Execute once the server has stopped.
var ErrStopped = errors.New("server is stopped")

// ErrQueueFull is returned by Execute when the game loop has too much queued to take the command.
var ErrQueueFull = errors.New("event queue full")

// Execute runs a command as an operator named senderName ("Server" for the console,
// "Rcon" for RCON) and returns its replies. It may be called from any goroutine.
func (s *Server) Execute(senderName, line string) ([]string, error) {
	req := &execRequest{sender: &bufferSender{name: senderName}, line: line, done: make(chan struct{})}
	select {
	case <-s.loopDone:
		return nil, ErrStopped
	default:
	}
	s.post(event{kind: evExec, exec: req})
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	select {
	case <-req.done:
		if req.dropped.Load() {
			return nil, ErrQueueFull
		}
		return req.sender.lines, nil
	case <-s.loopDone:
		return nil, ErrStopped
	case <-timeout.C:
		// the loop may still get to it: it must not run once the caller has given up
		req.cancelled.Store(true)
		return nil, errors.New("timed out")
	}
}
