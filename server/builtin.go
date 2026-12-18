package server

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The built-in commands follow vanilla's names and replies, so tools written for vanilla
// or Paper servers (RCON scripts, admin panels) work unchanged.

func registerBuiltins(s *Server) {
	for _, c := range []Command{
		{Name: "help", Aliases: []string{"?"}, Description: "Lists the commands", Run: cmdHelp},
		{Name: "list", Description: "Lists the online players", Run: cmdList},
		{Name: "msg", Aliases: []string{"tell", "w"}, Usage: "<player> <message>", Description: "Sends a private message", Run: cmdMsg},
		{Name: "say", Usage: "<message>", Description: "Broadcasts a message", OpOnly: true, Run: cmdSay},
		{Name: "tellraw", Usage: "<targets> <json>", Description: "Sends a JSON text component", OpOnly: true, Run: cmdTellraw},
		{Name: "kick", Usage: "<targets> [reason]", Description: "Disconnects players", OpOnly: true, Run: cmdKick},
		{Name: "gamemode", Usage: "<mode> [targets]", Description: "Sets game modes", OpOnly: true, Run: cmdGameMode},
		{Name: "tp", Aliases: []string{"teleport"}, Usage: "<x> <y> <z> | <player> | <targets> <x> <y> <z> | <targets> <player>", Description: "Teleports players", OpOnly: true, Run: cmdTeleport},
		{Name: "whitelist", Usage: "on|off|list", Description: "Turns the whitelist on or off", OpOnly: true, Run: cmdWhitelist},
		{Name: "tps", Description: "Shows ticks per second", OpOnly: true, Run: cmdTPS},
		{Name: "save-all", Usage: "[flush]", Description: "Saves the server (nothing is stored on disk)", OpOnly: true, Run: cmdSaveAll},
		{Name: "save-on", Description: "Turns automatic saving on", OpOnly: true, Run: cmdSaveOn},
		{Name: "save-off", Description: "Turns automatic saving off", OpOnly: true, Run: cmdSaveOff},
		{Name: "stop", Description: "Stops the server", OpOnly: true, Run: cmdStop},
	} {
		if err := s.cmds.register(c); err != nil {
			panic(err)
		}
	}
}

// targets resolves a player name, @a (everyone), or @s/@p (the sender, when a player).
func targets(c *CommandContext, sel string) ([]*Player, error) {
	switch sel {
	case "@a":
		ps := c.Server.Players()
		if len(ps) == 0 {
			return nil, Fail(Translate("argument.entity.notfound.player"))
		}
		return ps, nil
	case "@s", "@p":
		if p := c.Sender.Player(); p != nil {
			return []*Player{p}, nil
		}
	default:
		if p := c.Server.Player(sel); p != nil {
			return []*Player{p}, nil
		}
	}
	return nil, Fail(Translate("argument.entity.notfound.player"))
}

// rest returns the input after the first n arguments, as typed.
func rest(c *CommandContext, n int) string {
	s := c.Input
	for i := 0; i < n; i++ {
		s = strings.TrimLeft(s, " ")
		if j := strings.IndexByte(s, ' '); j >= 0 {
			s = s[j:]
		} else {
			return ""
		}
	}
	return strings.TrimLeft(s, " ")
}

func cmdHelp(c *CommandContext) error {
	for _, cmd := range c.Server.cmds.list {
		if cmd.OpOnly && !c.Sender.IsOp() {
			continue
		}
		line := "/" + cmd.Name
		if cmd.Usage != "" {
			line += " " + cmd.Usage
		}
		if cmd.Description != "" {
			line += " - " + cmd.Description
		}
		c.Reply(Text(line))
	}
	return nil
}

func cmdList(c *CommandContext) error {
	ps := c.Server.Players()
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.name
	}
	c.Reply(Translate("commands.list.players", len(ps), c.Server.cfg.MaxPlayers, strings.Join(names, ", ")))
	return nil
}

func cmdMsg(c *CommandContext) error {
	if len(c.Args) < 2 {
		return ErrUsage
	}
	ps, err := targets(c, c.Args[0])
	if err != nil {
		return err
	}
	msg := rest(c, 1)
	if !validChat(msg) {
		return Fail(Translate("multiplayer.disconnect.illegal_characters"))
	}
	for _, p := range ps {
		if c.Server.privateMessageBlocked(c.Sender.Player(), p, msg) {
			continue
		}
		c.Reply(Translate("commands.message.display.outgoing", Text(p.name), Text(msg)).Color("gray").With("italic", true))
		p.SendMessage(Translate("commands.message.display.incoming", Text(c.Sender.Name()), Text(msg)).Color("gray").With("italic", true))
	}
	return nil
}

// privateMessageBlocked asks the modules whether a private message may reach to.
func (s *Server) privateMessageBlocked(from, to *Player, msg string) bool {
	for _, m := range s.modules {
		if h, ok := m.(PrivateMessageHandler); ok && h.OnPrivateMessage(from, to, msg) {
			return true
		}
	}
	return false
}

func cmdSay(c *CommandContext) error {
	if c.Input == "" {
		return ErrUsage
	}
	c.Server.Broadcast(Translate("chat.type.announcement", Text(c.Sender.Name()), Text(c.Input)))
	return nil
}

func cmdTellraw(c *CommandContext) error {
	if len(c.Args) < 2 {
		return ErrUsage
	}
	ps, err := targets(c, c.Args[0])
	if err != nil {
		return err
	}
	msg, err := ParseComponent(rest(c, 1))
	if err != nil {
		return Fail(Text("Invalid JSON text: " + err.Error()))
	}
	for _, p := range ps {
		p.SendMessage(msg)
	}
	return nil
}

func cmdKick(c *CommandContext) error {
	if len(c.Args) < 1 {
		return ErrUsage
	}
	ps, err := targets(c, c.Args[0])
	if err != nil {
		return err
	}
	reason := Translate("multiplayer.disconnect.kicked")
	if r := rest(c, 1); r != "" {
		reason = Text(r)
	}
	for _, p := range ps {
		p.Kick(reason)
		c.Reply(Translate("commands.kick.success", Text(p.name), reason))
	}
	return nil
}

func cmdGameMode(c *CommandContext) error {
	if len(c.Args) < 1 {
		return ErrUsage
	}
	mode, ok := ParseGameMode(c.Args[0])
	if !ok {
		return ErrUsage
	}
	ps := []*Player{c.Sender.Player()}
	if len(c.Args) > 1 {
		var err error
		if ps, err = targets(c, c.Args[1]); err != nil {
			return err
		}
	} else if ps[0] == nil {
		return ErrUsage
	}
	name := Translate("gameMode." + mode.String())
	for _, p := range ps {
		p.SetGameMode(mode)
		if p == c.Sender.Player() {
			c.Reply(Translate("commands.gamemode.success.self", name))
		} else {
			c.Reply(Translate("commands.gamemode.success.other", Text(p.name), name))
		}
	}
	return nil
}

func cmdTeleport(c *CommandContext) error {
	var who []*Player
	var dests []Location // one for each of who
	coords := func(args []string, base Location) (Location, error) {
		v := [3]float64{base.X, base.Y, base.Z}
		for i, a := range args {
			rel := strings.HasPrefix(a, "~")
			f, err := strconv.ParseFloat(strings.TrimPrefix(a, "~"), 64)
			if err != nil && !(rel && a == "~") || math.IsNaN(f) || math.IsInf(f, 0) {
				return base, ErrUsage
			}
			if rel {
				v[i] += f
			} else {
				v[i] = f
			}
		}
		return Location{X: v[0], Y: v[1], Z: v[2], Yaw: base.Yaw, Pitch: base.Pitch}, nil
	}
	self := c.Sender.Player()
	var err error
	switch len(c.Args) {
	case 1, 3:
		if self == nil {
			return ErrUsage
		}
		who = []*Player{self}
		if len(c.Args) == 1 {
			t, err := targets(c, c.Args[0])
			if err != nil {
				return err
			}
			dests = []Location{t[0].Location()}
		} else {
			dest, err := coords(c.Args, self.Location())
			if err != nil {
				return err
			}
			dests = []Location{dest}
		}
	case 2, 4:
		if who, err = targets(c, c.Args[0]); err != nil {
			return err
		}
		if len(c.Args) == 2 {
			t, err := targets(c, c.Args[1])
			if err != nil {
				return err
			}
			for range who {
				dests = append(dests, t[0].Location())
			}
		} else {
			// relative coordinates are from where each player is
			for _, p := range who {
				dest, err := coords(c.Args[1:], p.Location())
				if err != nil {
					return err
				}
				dests = append(dests, dest)
			}
		}
	default:
		return ErrUsage
	}
	for i, p := range who {
		dest := dests[i]
		p.Teleport(dest)
		c.Reply(Text(fmt.Sprintf("Teleported %s to %.2f, %.2f, %.2f", p.name, dest.X, dest.Y, dest.Z)))
	}
	return nil
}

func cmdWhitelist(c *CommandContext) error {
	if len(c.Args) != 1 {
		return ErrUsage
	}
	a := c.Server.access
	switch c.Args[0] {
	case "on":
		if !a.setWhitelist(true) {
			return Fail(Translate("commands.whitelist.alreadyOn"))
		}
		c.Reply(Translate("commands.whitelist.enabled"))
	case "off":
		if !a.setWhitelist(false) {
			return Fail(Translate("commands.whitelist.alreadyOff"))
		}
		c.Reply(Translate("commands.whitelist.disabled"))
	case "list":
		names := a.whitelistEntries()
		if len(names) == 0 {
			c.Reply(Translate("commands.whitelist.none"))
		} else {
			c.Reply(Translate("commands.whitelist.list", len(names), strings.Join(names, ", ")))
		}
	default:
		return ErrUsage
	}
	return nil
}

func cmdTPS(c *CommandContext) error {
	t := c.Server.tps
	c.Reply(Text(fmt.Sprintf("TPS from last 1m, 5m, 15m: %.1f, %.1f, %.1f", t.avg[0], t.avg[1], t.avg[2])))
	return nil
}

func cmdSaveAll(c *CommandContext) error {
	c.Reply(Translate("commands.save.saving"))
	flush := len(c.Args) > 0 && c.Args[0] == "flush"
	var err error
	for _, m := range c.Server.modules {
		if h, ok := m.(SaveHandler); ok {
			if e := h.OnSave(flush); e != nil {
				err = e
			}
		}
	}
	if err != nil {
		return Fail(Text("Could not save: " + err.Error()))
	}
	c.Reply(Translate("commands.save.success"))
	return nil
}

func cmdSaveOn(c *CommandContext) error {
	if c.Server.autoSave {
		return Fail(Translate("commands.save.alreadyOn"))
	}
	c.Server.autoSave = true
	c.Reply(Translate("commands.save.enabled"))
	return nil
}

func cmdSaveOff(c *CommandContext) error {
	if !c.Server.autoSave {
		return Fail(Translate("commands.save.alreadyOff"))
	}
	c.Server.autoSave = false
	c.Reply(Translate("commands.save.disabled"))
	return nil
}

func cmdStop(c *CommandContext) error {
	c.Reply(Translate("commands.stop.stopping"))
	c.Server.Stop()
	return nil
}
