package server

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// Item stacks on the wire. A stack is the count, the item id of this version and its data
// components (26.2 and later always use the component form, which replaced NBT tags in 1.20.5):
//
//	count (varint, 0 for an empty slot)
//	item id (varint, in the item registry)
//	added components (varint), removed components (varint)
//	for each added component: its id (varint) and its value in that component's own format
//
// The component ids, item ids and enchantment ids differ between versions, so everything is
// looked up through the version's tables.

//go:embed itemstack.tsv
var itemStackTSV []byte

var itemStackOnce sync.Once
var itemMaxStacks map[string]int

// itemMaxStack returns the default maximum stack size of a named item, from the table of items
// that are not 64 (swords, buckets, ender pearls, ...), made from the data Minestom uses
// (tools/genitemmeta.js). The table is read when an item first needs it.
func itemMaxStack(name string) int {
	itemStackOnce.Do(func() {
		itemMaxStacks = map[string]int{}
		for _, line := range strings.Split(string(itemStackTSV), "\n") {
			if line == "" || line[0] == '#' {
				continue
			}
			if i := strings.IndexByte(line, '\t'); i > 0 {
				if n, err := strconv.Atoi(line[i+1:]); err == nil {
					itemMaxStacks[line[:i]] = n
				}
			}
		}
	})
	if n, ok := itemMaxStacks[name]; ok {
		return n
	}
	return 64
}

// dynamicIDs are the ids of the data-driven registries (enchantment, painting_variant, ...).
// They are not in the static tables: they are the order of the entries in the Registry Data
// packet this version sends, so they are read from that packet's names blob.
var dynamicIDsOnce [len(versions)]sync.Once
var dynamicIDs [len(versions)]map[string]map[string]int32

func (v *version) registryIDs(reg string) map[string]int32 {
	i := v.packetIndex
	dynamicIDsOnce[i].Do(func() {
		dynamicIDs[i] = parseRegistryNames(v.names)
	})
	return dynamicIDs[i][reg]
}

// registryID returns the id of name in a data-driven registry, or -1.
func (v *version) registryID(reg, name string) int32 {
	if id, ok := v.registryIDs(reg)[trimNamespace(name)]; ok {
		return id
	}
	return -1
}

// parseRegistryNames reads the registries of a Registry Data blob (the names-only one) as
// registry name to entry name to id.
func parseRegistryNames(b []byte) map[string]map[string]int32 {
	out := map[string]map[string]int32{}
	r := newReader(b)
	for r.err == nil && r.off < len(b) {
		n := int(r.varint())
		if r.err != nil || n <= 0 || r.off+n > len(b) {
			break
		}
		end := r.off + n
		r.varint() // packet id: registry_data
		name := trimNamespace(r.str())
		count := int(r.varint())
		ids := make(map[string]int32, count)
		for i := 0; i < count && r.err == nil; i++ {
			key := trimNamespace(r.str())
			if r.u8() != 0 { // element data: the names blob never has any
				r.off = end
				break
			}
			ids[key] = int32(i)
		}
		if r.err != nil {
			break
		}
		out[name] = ids
		r.off = end
	}
	return out
}

// itemComponent is one data component to add to a stack.
type itemComponent struct {
	id    int32
	write func(w *writer)
}

// itemComponents lists the components of s for this version, in a fixed order.
func (v *version) itemComponents(s ItemStack) []itemComponent {
	list := make([]itemComponent, 0, 12)
	add := func(name string, write func(w *writer)) {
		if id := v.id("data_component_type", name); id >= 0 {
			list = append(list, itemComponent{id: id, write: write})
		}
	}
	if s.Name != nil {
		name := s.Name
		add("custom_name", func(w *writer) { w.b = append(w.b, customNameNBT(name)...) })
	}
	if len(s.Lore) > 0 {
		lore := s.Lore
		add("lore", func(w *writer) {
			w.varint(int32(len(lore)))
			for _, line := range lore {
				if line == nil {
					line = Text("")
				}
				w.b = append(w.b, line.nbt()...)
			}
		})
	}
	if s.Glint != nil {
		on := *s.Glint
		add("enchantment_glint_override", func(w *writer) { w.bool(on) })
	}
	if len(s.Enchants) > 0 {
		type enchant struct {
			id    int32
			level int
		}
		var list []enchant
		for _, name := range sortedKeys(s.Enchants) {
			if id := v.registryID("enchantment", name); id >= 0 && s.Enchants[name] > 0 {
				list = append(list, enchant{id: id, level: s.Enchants[name]})
			}
		}
		if len(list) > 0 {
			add("enchantments", func(w *writer) {
				w.varint(int32(len(list)))
				for _, e := range list {
					w.varint(e.id)
					w.varint(int32(e.level))
				}
			})
		}
	}
	if s.Unbreakable {
		add("unbreakable", func(w *writer) {})
	}
	if s.HideTooltip {
		add("tooltip_display", func(w *writer) {
			if v.protocol >= 778 {
				w.bool(true) // split lines
			}
			w.bool(false) // hide the whole tooltip
			var hidden []int32
			for _, name := range extraTooltipComponents {
				if id := v.id("data_component_type", name); id >= 0 {
					hidden = append(hidden, id)
				}
			}
			w.varint(int32(len(hidden)))
			for _, id := range hidden {
				w.varint(id)
			}
		})
	}
	if s.Model != "" {
		model := s.Model
		add("item_model", func(w *writer) { w.str(model) })
	}
	if s.Color != 0 {
		color := s.Color
		add("dyed_color", func(w *writer) { w.i32(color) })
	}
	if s.Potion != "" {
		if id := v.id("potion", s.Potion); id >= 0 {
			add("potion_contents", func(w *writer) {
				w.bool(true) // potion
				w.varint(id)
				w.bool(false) // custom color
				w.varint(0)   // custom effects
				w.bool(false) // custom name
			})
		}
	}
	if s.Profile != nil {
		prof := *s.Profile
		add("profile", func(w *writer) { writeProfile(w, prof) })
	}
	if s.MaxStack > 0 {
		max := s.MaxStack
		add("max_stack_size", func(w *writer) { w.varint(int32(max)) })
	}
	if s.Food {
		add("food", func(w *writer) {
			w.varint(1)  // nutrition
			w.f32(0)     // saturation
			w.bool(true) // can always eat
		})
	}
	if s.Food || s.ConsumeSeconds > 0 {
		seconds := float32(s.ConsumeSeconds)
		if seconds <= 0 {
			seconds = 1.6 // vanilla's default for food
		}
		// Sound events count from 1 on the wire; 0 is a custom sound. 26.4 made the sound
		// optional, so only there can it be left out.
		sound := v.id("sound_event", "entity.generic.eat") + 1
		if sound > 0 || v.protocol >= 778 {
			add("consumable", func(w *writer) {
				w.f32(seconds)
				w.varint(1) // animation: eat
				if v.protocol >= 778 {
					w.bool(sound > 0)
				}
				if sound > 0 {
					w.varint(sound)
				}
				w.bool(true) // particles
				w.varint(0)  // effects
			})
		}
	}
	if s.NoSwing {
		if v.protocol >= 777 {
			none := func(w *writer) {
				w.varint(0) // animation: none
				w.varint(6) // duration
			}
			add("attack_animation", none)
			add("interact_animation", none)
		} else {
			add("swing_animation", func(w *writer) {
				w.varint(0) // animation: none
				w.varint(6) // duration
			})
		}
	}
	if len(s.Attributes) > 0 {
		type modifier struct {
			attribute int32
			mod       AttributeModifier
		}
		var list []modifier
		for _, m := range s.Attributes {
			if id := v.id("attribute", m.Attribute); id >= 0 {
				list = append(list, modifier{attribute: id, mod: m})
			}
		}
		if len(list) > 0 {
			add("attribute_modifiers", func(w *writer) {
				w.varint(int32(len(list)))
				for _, m := range list {
					w.varint(m.attribute)
					w.str(m.mod.ID)
					w.f64(m.mod.Amount)
					w.varint(attributeOperationID(m.mod.Operation))
					w.varint(equipmentSlotGroupID(m.mod.Slot))
					w.varint(0) // display: default
				}
			})
		}
	}
	return list
}

// extraTooltipComponents are the components HideTooltip keeps out of the tooltip, as
// ItemStack.hideExtraTooltip does in Minestom (and as vanilla's hide tooltip does).
var extraTooltipComponents = []string{
	"banner_patterns", "bees", "block_entity_data", "block_state", "bundle_contents",
	"charged_projectiles", "container", "container_loot", "firework_explosion", "fireworks",
	"instrument", "map_id", "painting_variant", "pot_decorations", "potion_contents",
	"tropical_fish_pattern", "written_book_content", "unbreakable", "attribute_modifiers",
}

// customNameNBT writes a custom name that is never italic (26.x shows custom names upright
// already; the client still slants a style that says so, so say it does not).
func customNameNBT(c Component) []byte {
	if _, ok := c["italic"]; !ok {
		c = c.With("italic", false)
	}
	return c.nbt()
}

// writeProfile writes a ResolvableProfile component: a partial profile (name, UUID and the
// textures property) with no skin patch.
func writeProfile(w *writer, p Profile) {
	w.bool(false) // partial profile, not a full game profile
	if p.Name != "" {
		w.bool(true)
		w.str(p.Name)
	} else {
		w.bool(false)
	}
	if p.UUID != (UUID{}) {
		w.bool(true)
		w.uuid(p.UUID)
	} else {
		w.bool(false)
	}
	if p.Textures != "" {
		w.varint(1)
		w.str("textures")
		w.str(p.Textures)
		w.bool(false) // no signature
	} else {
		w.varint(0)
	}
	w.bool(false) // skin: body (26.x keeps skins in a separate patch)
	w.bool(false) // cape
	w.bool(false) // elytra
	w.bool(false) // slim
}

// attributeOperationID maps a modifier's operation name to its number.
func attributeOperationID(op string) int32 {
	switch op {
	case "add_multiplied_base":
		return 1
	case "add_multiplied_total":
		return 2
	}
	return 0
}

// equipmentSlotGroupID maps a modifier's slot name to its number.
func equipmentSlotGroupID(slot string) int32 {
	switch slot {
	case "mainhand":
		return 1
	case "offhand":
		return 2
	case "hand":
		return 3
	case "feet":
		return 4
	case "legs":
		return 5
	case "chest":
		return 6
	case "head":
		return 7
	case "armor":
		return 8
	case "body":
		return 9
	case "saddle":
		return 10
	}
	return 0 // any
}

// sortedKeys returns the keys of a string map in order, so that packets are deterministic.
func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
