package server

import "testing"

// TestEntityPlayHurt sends the hurt animation of an entity to the players who see it.
func TestEntityPlayHurt(t *testing.T) {
	ts, err := NewTestServer(Config{MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	p := ts.Join("alice")
	loc := p.Location()
	e := ts.World().SpawnEntity(EntityKind("iron_golem"), Location{X: loc.X + 2, Y: loc.Y, Z: loc.Z})
	ts.Tick(1)
	if !e.VisibleTo(p) {
		t.Fatal("the golem is not shown")
	}
	e.PlayHurt(p)
	e.PlayHurt(nil)
}
