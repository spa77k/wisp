// Command check-ui runs the server with the "checkui" module, which uses the display packets
// (titles, tab list, boss bar, sidebar, teams, effects, attributes, experience, sounds, particles,
// time, weather, signs and the player list name) so that check/ui/check.js can see them.
//
//	go run ./check/ui/server
//	node check/ui/check.js 127.0.0.1 25583
package main

import (
	"github.com/spa77k/wisp/launcher"
	"github.com/spa77k/wisp/server"
)

func init() { server.RegisterModule("checkui", func() server.Module { return &ui{} }) }

func main() { launcher.Main() }

// signPos is the sign whose text is in the chunk packet (set before anyone joins);
// updatePos is the sign changed after a player joined, so block entity data is used too.
var (
	signPos   = [3]int{2, 65, 0}
	updatePos = [3]int{3, 65, 0}
)

type ui struct {
	s   *server.Server
	bar *server.BossBar
}

func (m *ui) Name() string { return "checkui" }

// OnJoin shows everything once per player, and once, updates the sign so the block entity
// packet is used too.
func (m *ui) Init(s *server.Server) error {
	m.s = s
	w := s.World()
	w.SetSpawn(server.Location{X: 0.5, Y: 65, Z: 0.5})
	w.Fill(0, 64, 0, 3, 64, 3, server.MustBlock("stone"))
	sign := server.MustBlock("oak_sign")
	w.SetBlock(signPos[0], signPos[1], signPos[2], sign)
	w.SetSign(signPos[0], signPos[1], signPos[2], server.Sign{
		Front: [4]server.Component{server.Text("Welcome"), server.Text("to the"), server.Text("UI check"), nil},
		Color: "blue", Glowing: true,
	})
	w.SetBlock(updatePos[0], updatePos[1], updatePos[2], sign)
	m.bar = server.NewBossBar(server.Text("UI Boss"), 0.25, "red", "notched_10")
	return nil
}

func (m *ui) OnJoin(p *server.Player) {
	loc := p.Location()
	p.SendTitle(server.Text("UI Title"), server.Text("UI Subtitle"), 10, 200, 10)
	p.SetTabList(server.Text("UI header"), server.Text("UI footer"))
	p.SetSidebar(server.Text("UI board"), []server.Component{server.Text("first line"), server.Text("second line")})
	m.bar.AddPlayer(p)
	m.bar.SetTitle(server.Text("UI Boss"))
	m.bar.SetProgress(0.75)
	p.SetTeam(server.Team{
		Name: "ui", Prefix: server.Text("[UI] "), Suffix: server.Text(" done"),
		Color: "aqua", NameTags: "always", Collision: "always", FriendlyFire: true,
		Members: []string{p.Name()},
	})
	p.AddEffect(server.PotionEffect{Type: "speed", Amplifier: 1, Duration: 1200, Particles: true, Icon: true})
	p.SetAttribute("movement_speed", 0.15)
	p.SetExperience(5, 0.5)
	p.SetBelowName(server.Text("HP"))
	p.SetBelowNameScore(p.Name(), 7)
	p.SetTime(6000, false)
	p.SetWeather(true)
	p.SetListName(server.Text("Ranked").Color("gold"))
	p.PlaySoundHere("entity.experience_orb.pickup", 1, 1)
	p.SpawnParticle(server.Particle{
		Name: "dust", X: loc.X, Y: loc.Y + 1, Z: loc.Z,
		DX: 0.2, DY: 0.2, DZ: 0.2, Speed: 0.1, Count: 3, Color: 0x00ff00, Size: 1,
	})
	m.s.World().SetSign(updatePos[0], updatePos[1], updatePos[2], server.Sign{
		Front: [4]server.Component{server.Text("Before"), nil, nil, nil},
	})
	m.s.Later(60, func() {
		m.s.World().SetSign(updatePos[0], updatePos[1], updatePos[2], server.Sign{
			Front: [4]server.Component{server.Text("Updated"), server.Text("sign text"), nil, nil},
			Color: "blue",
		})
	})
}
