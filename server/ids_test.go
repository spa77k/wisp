package server

import "testing"

func TestStaticRegistryIDs(t *testing.T) {
	// ids from each version's vanilla registries.json
	cases := []struct {
		v         *version
		reg, name string
		id        int32
	}{
		{versions[2], "item", "acacia_boat", 1006},
		{versions[2], "item", "minecraft:abandoned_camp_map", 1277},
		{versions[2], "entity_type", "acacia_boat", 0},
		{versions[2], "mob_effect", "absorption", 21},
		{versions[2], "menu", "anvil", 9},
		{versions[2], "entity_type", "player", versions[2].playerType},
		{versions[1], "entity_type", "player", versions[1].playerType},
		{versions[0], "entity_type", "player", versions[0].playerType},
	}
	for _, c := range cases {
		if got := c.v.id(c.reg, c.name); got != c.id {
			t.Errorf("%s %s %s = %d, want %d", c.v.name, c.reg, c.name, got, c.id)
		}
	}
	for _, v := range versions {
		if v.id("item", "no_such_item") != -1 || v.id("no_such_registry", "stone") != -1 {
			t.Errorf("%s: unknown names must be -1", v.name)
		}
		if id := v.id("item", "stone"); v.idName("item", id) != "stone" {
			t.Errorf("%s: idName(id(stone)) = %q", v.name, v.idName("item", id))
		}
		if v.idName("item", -1) != "" || v.idName("item", 1<<20) != "" {
			t.Errorf("%s: out of range ids must be empty", v.name)
		}
	}
}
