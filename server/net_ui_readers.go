package server

// The client's answer to a resource pack push, as names the modules see (see ResourcePackHandler).

// resourcePackStatuses maps the protocol's status numbers to those names.
var resourcePackStatuses = map[int32]string{
	0: "loaded",
	1: "declined",
	2: "failed_download",
	3: "accepted",
	4: "downloaded",
	5: "invalid_url",
	6: "failed_reload",
	7: "discarded",
}

func init() {
	onPlay("minecraft:resource_pack", func(s *Server, p *Player, r *reader) {
		id := r.uuid()
		status, ok := resourcePackStatuses[r.varint()]
		if r.err != nil || !ok {
			return
		}
		s.postFrom(event{kind: evFunc, fn: func() {
			if p.online {
				s.fireResourcePack(p, id, status)
			}
		}})
	})
}
