package server

import "unicode/utf8"

// Chat works like vanilla with secure chat off: messages are not signed, and they are
// broadcast as system messages using the "chat.type.text" format ("<name> message").

const maxChatLength = 256

// validChat rejects what vanilla rejects: overlong messages, control characters and the section sign.
func validChat(s string) bool {
	if utf8.RuneCountInString(s) > maxChatLength || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '§' {
			return false
		}
	}
	return true
}

// countSpam adds a message to the player's spam counter and kicks them past the vanilla
// limit (more than 10 messages within about a second, slowly forgiven over time).
func (s *Server) countSpam(p *Player) bool {
	p.chatSpam += 20
	if p.chatSpam > 200 && !p.op {
		p.Kick(Translate("disconnect.spam"))
		return false
	}
	return true
}

func (s *Server) chat(p *Player, msg string) {
	if !validChat(msg) {
		p.Kick(Translate("multiplayer.disconnect.illegal_characters"))
		return
	}
	if !s.countSpam(p) || msg == "" {
		return
	}
	for _, m := range s.modules {
		if h, ok := m.(ChatHandler); ok && h.OnChat(p, msg) {
			return
		}
		if !p.online {
			return
		}
	}
	s.Broadcast(Translate("chat.type.text", Text(p.name), Text(msg)))
}

func (s *Server) playerCommand(p *Player, line string) {
	if !validChat(line) {
		p.Kick(Translate("multiplayer.disconnect.illegal_characters"))
		return
	}
	if !s.countSpam(p) {
		return
	}
	s.log.Infof("%s issued server command: /%s", p.name, line)
	s.cmds.dispatch(s, p.sender(), line)
}
