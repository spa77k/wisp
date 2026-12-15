package server

import (
	"maps"
	"reflect"
	"slices"
	"strings"
)

// BlockEntity holds the inventory and module-defined data of one block.
// Kind is the Java block entity type without the minecraft: prefix.
// Sign text is managed separately by World.SetSign.
type BlockEntity struct {
	Kind  string
	Items []ItemStack
	Data  map[string]string
}

// BlockEntityChangeHandler receives inventory and data edits made by SetBlockEntity.
// Use BlockChangeHandler for placement and removal.
type BlockEntityChangeHandler interface {
	OnBlockEntityChange(x, y, z int)
}

func blockEntityKind(name string) string {
	switch name {
	case "furnace", "chest", "trapped_chest", "ender_chest", "jukebox", "dispenser", "dropper",
		"creaking_heart", "brewing_stand", "enchanting_table", "end_portal", "beacon",
		"daylight_detector", "hopper", "comparator", "structure_block", "end_gateway",
		"command_block", "shulker_box", "conduit", "barrel", "smoker", "blast_furnace",
		"lectern", "bell", "jigsaw", "campfire", "beehive", "sculk_sensor", "calibrated_sculk_sensor",
		"sculk_catalyst", "sculk_shrieker", "chiseled_bookshelf", "decorated_pot", "crafter",
		"trial_spawner", "vault", "test_block", "test_instance_block", "potent_sulfur":
		return name
	case "spawner":
		return "mob_spawner"
	case "moving_piston":
		return "piston"
	case "repeating_command_block", "chain_command_block":
		return "command_block"
	case "soul_campfire":
		return "campfire"
	case "bee_nest":
		return "beehive"
	case "suspicious_sand", "suspicious_gravel":
		return "brushable_block"
	case "piston_head":
		return ""
	}
	switch {
	case strings.HasSuffix(name, "copper_chest"):
		return "chest"
	case strings.HasSuffix(name, "copper_golem_statue"):
		return "copper_golem_statue"
	case strings.HasSuffix(name, "_hanging_sign"):
		return "hanging_sign"
	case strings.HasSuffix(name, "_sign"):
		return "sign"
	case strings.HasSuffix(name, "_skull"), strings.HasSuffix(name, "_head"):
		return "skull"
	case strings.HasSuffix(name, "_banner"):
		return "banner"
	case strings.HasSuffix(name, "_shulker_box"):
		return "shulker_box"
	case strings.HasSuffix(name, "_shelf"):
		return "shelf"
	}
	return ""
}

// Copper blocks keep their contents through weathering, waxing and scraping.
func keepBlockEntity(old, next BlockState) bool {
	a, b := old.Name(), next.Name()
	if a == b {
		return true
	}
	for _, suffix := range []string{"copper_chest", "copper_golem_statue"} {
		if strings.HasSuffix(a, suffix) && strings.HasSuffix(b, suffix) {
			return true
		}
	}
	return false
}

func blockEntitySlots(kind string) int {
	switch kind {
	case "chest", "trapped_chest", "barrel", "shulker_box":
		return 27
	case "dispenser", "dropper", "crafter":
		return 9
	case "chiseled_bookshelf":
		return 6
	case "hopper", "brewing_stand":
		return 5
	case "campfire":
		return 4
	case "furnace", "smoker", "blast_furnace", "shelf":
		return 3
	case "decorated_pot", "lectern", "jukebox", "brushable_block":
		return 1
	}
	return 0
}

// BlockEntityKind returns the block entity type, or "" for ordinary blocks.
func (b BlockState) BlockEntityKind() string {
	if info := b.info(); info != nil {
		return info.entityKind
	}
	return ""
}

// BlockEntity returns a detached copy. Empty inventories are materialized on demand.
func (w *World) BlockEntity(x, y, z int) (BlockEntity, bool) {
	if e, ok := w.blockEntities[blockPos{x, y, z}]; ok {
		return e.clone(), true
	}
	kind := w.Block(x, y, z).BlockEntityKind()
	if kind == "" {
		return BlockEntity{}, false
	}
	e := BlockEntity{Kind: kind, Data: map[string]string{}}
	if n := blockEntitySlots(kind); n > 0 {
		e.Items = make([]ItemStack, n)
	}
	return e, true
}

// SetBlockEntity replaces data for a matching block and slot count. It returns
// false if the block is missing or the entity does not fit.
func (w *World) SetBlockEntity(x, y, z int, e BlockEntity) bool {
	if !w.validBlockEntity(x, y, z, e) {
		return false
	}
	p := blockPos{x, y, z}
	if e.Data == nil {
		e.Data = map[string]string{}
	}
	old, ok := w.blockEntities[p]
	if !ok {
		old, _ = w.BlockEntity(x, y, z)
	}
	if reflect.DeepEqual(old, e) {
		return true
	}
	w.blockEntities[p] = e.clone()
	for _, m := range w.s.modules {
		if h, ok := m.(BlockEntityChangeHandler); ok {
			h.OnBlockEntityChange(x, y, z)
		}
	}
	return true
}

func (w *World) validBlockEntity(x, y, z int, e BlockEntity) bool {
	return e.Kind != "" && e.Kind == w.Block(x, y, z).BlockEntityKind() && len(e.Items) == blockEntitySlots(e.Kind)
}

func (e BlockEntity) clone() BlockEntity {
	e.Data = maps.Clone(e.Data)
	if e.Data == nil {
		e.Data = map[string]string{}
	}
	e.Items = slices.Clone(e.Items)
	for i := range e.Items {
		s := &e.Items[i]
		s.Tags = maps.Clone(s.Tags)
		s.Enchants = maps.Clone(s.Enchants)
		s.Attributes = slices.Clone(s.Attributes)
		if s.Profile != nil {
			p := *s.Profile
			s.Profile = &p
		}
		if s.Glint != nil {
			g := *s.Glint
			s.Glint = &g
		}
		if s.Name != nil {
			s.Name = cloneTextValue(s.Name).(Component)
		}
		s.Lore = slices.Clone(s.Lore)
		for j, line := range s.Lore {
			s.Lore[j] = cloneTextValue(line).(Component)
		}
	}
	return e
}

func cloneTextValue(v any) any {
	switch t := v.(type) {
	case Component:
		c := maps.Clone(t)
		for k, val := range c {
			c[k] = cloneTextValue(val)
		}
		return c
	case map[string]any:
		return map[string]any(cloneTextValue(Component(t)).(Component))
	case []any:
		a := slices.Clone(t)
		for i, val := range a {
			a[i] = cloneTextValue(val)
		}
		return a
	case []Component:
		a := slices.Clone(t)
		for i, val := range a {
			a[i] = cloneTextValue(val).(Component)
		}
		return a
	}
	return v
}
