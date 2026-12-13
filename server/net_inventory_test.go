package server

import (
	"math"
	"testing"
)

// Tests for the item stack format, the inventory and menu packets, and the clicks clients send.
// Packets are read back the way Minestom's NetworkBuffer types read them, field by field, and
// the reader must end exactly at the end of the body.

// ---- reading NBT text components ----

// nbtString reads an NBT string (a two-byte length and modified UTF-8 bytes).
func testNBTString(t *testing.T, r *reader) string {
	t.Helper()
	if r.off+2 > len(r.b) {
		t.Fatalf("bad NBT string at %d", r.off)
	}
	n := int(r.b[r.off])<<8 | int(r.b[r.off+1])
	r.off += 2
	if r.err != nil || r.off+n > len(r.b) {
		t.Fatalf("bad NBT string at %d", r.off)
	}
	s := string(r.b[r.off : r.off+n])
	r.off += n
	return s
}

func testNBTPayload(t *testing.T, r *reader, tag byte) any {
	t.Helper()
	switch tag {
	case tagByte:
		return r.u8() != 0
	case tagInt:
		return r.i32()
	case tagDouble:
		return r.f64()
	case tagString:
		return testNBTString(t, r)
	case tagCompound:
		m := map[string]any{}
		for {
			child := r.u8()
			if r.err != nil {
				t.Fatalf("bad NBT compound")
			}
			if child == tagEnd {
				return m
			}
			name := testNBTString(t, r)
			m[name] = testNBTPayload(t, r, child)
		}
	case tagList:
		kind := r.u8()
		n := int(r.i32())
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, testNBTPayload(t, r, kind))
		}
		return out
	}
	t.Fatalf("unknown NBT tag %d", tag)
	return nil
}

// component reads an anonymous NBT text component (the tag byte included).
func component(t *testing.T, r *reader) map[string]any {
	t.Helper()
	if tag := r.u8(); tag != tagCompound {
		t.Fatalf("component starts with tag %d, want a compound", tag)
	}
	v := testNBTPayload(t, r, tagCompound)
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("component is not a compound: %v", v)
	}
	return m
}

// ---- reading item stacks ----

// itemComponentValue is one decoded data component of a stack.
type itemComponentValue struct {
	name  string
	value any
}

// decodeItem reads an item stack and returns its count, item name and components.
func decodeItem(t *testing.T, v *version, r *reader) (int, string, map[string]any) {
	t.Helper()
	count := int(r.varint())
	if count == 0 {
		return 0, "", nil
	}
	name := v.idName("item", r.varint())
	added := int(r.varint())
	removed := int(r.varint())
	if removed != 0 {
		t.Fatalf("removed components: %d", removed)
	}
	out := map[string]any{}
	for i := 0; i < added; i++ {
		id := r.varint()
		componentName := v.idName("data_component_type", id)
		if componentName == "" {
			t.Fatalf("unknown component id %d", id)
		}
		out[componentName] = decodeComponent(t, v, r, componentName)
	}
	if r.err != nil {
		t.Fatalf("reading the stack: %v", r.err)
	}
	return count, name, out
}

func decodeComponent(t *testing.T, v *version, r *reader, name string) any {
	t.Helper()
	switch name {
	case "custom_name":
		return component(t, r)
	case "lore":
		n := int(r.varint())
		lines := make([]map[string]any, n)
		for i := range lines {
			lines[i] = component(t, r)
		}
		return lines
	case "enchantment_glint_override":
		return r.bool()
	case "enchantments":
		n := int(r.varint())
		out := map[string]int{}
		for i := 0; i < n; i++ {
			id := r.varint()
			level := int(r.varint())
			out[registryName(v, "enchantment", id)] = level
		}
		return out
	case "unbreakable":
		return true
	case "tooltip_display":
		out := map[string]any{}
		if v.protocol >= 778 {
			out["split_lines"] = r.bool()
		}
		out["hide_tooltip"] = r.bool()
		n := int(r.varint())
		hidden := make([]string, n)
		for i := range hidden {
			hidden[i] = v.idName("data_component_type", r.varint())
		}
		out["hidden_components"] = hidden
		return out
	case "item_model":
		return r.str()
	case "dyed_color":
		return r.i32()
	case "potion_contents":
		out := map[string]any{}
		if r.bool() {
			out["potion"] = v.idName("potion", r.varint())
		}
		if r.bool() {
			out["custom_color"] = r.i32()
		}
		n := int(r.varint())
		for i := 0; i < n; i++ {
			t.Fatalf("custom potion effects are not supported")
		}
		if r.bool() {
			out["custom_name"] = r.str()
		}
		return out
	case "profile":
		out := map[string]any{}
		if r.bool() {
			t.Fatalf("the test writes partial profiles, not full ones")
		}
		if r.bool() {
			out["name"] = r.str()
		}
		if r.bool() {
			out["uuid"] = r.uuid()
		}
		n := int(r.varint())
		props := map[string]string{}
		for i := 0; i < n; i++ {
			key, value := r.str(), r.str()
			if r.bool() {
				r.str() // signature
			}
			props[key] = value
		}
		out["properties"] = props
		for _, key := range []string{"texture", "cape", "elytra"} {
			if r.bool() {
				out[key] = r.str()
			}
		}
		if r.bool() {
			out["slim"] = r.bool()
		}
		return out
	case "max_stack_size":
		return int(r.varint())
	case "food":
		return map[string]any{
			"nutrition":      int(r.varint()),
			"saturation":     r.f32(),
			"can_always_eat": r.bool(),
		}
	case "consumable":
		out := map[string]any{
			"consume_seconds": math.Round(float64(r.f32())*1000) / 1000,
			"animation":       r.varint(),
		}
		hasSound := true
		if v.protocol >= 778 {
			hasSound = r.bool()
		}
		if hasSound {
			out["sound"] = v.idName("sound_event", r.varint()-1)
		}
		out["has_consume_particles"] = r.bool()
		n := int(r.varint())
		for i := 0; i < n; i++ {
			t.Fatalf("consume effects are not supported")
		}
		return out
	case "swing_animation", "attack_animation", "interact_animation":
		return map[string]any{"type": r.varint(), "duration": int(r.varint())}
	case "attribute_modifiers":
		n := int(r.varint())
		out := make([]map[string]any, n)
		for i := range out {
			m := map[string]any{}
			m["attribute"] = v.idName("attribute", r.varint())
			m["id"] = r.str()
			m["amount"] = r.f64()
			m["operation"] = r.varint()
			m["slot"] = r.varint()
			m["display"] = r.varint()
			out[i] = m
		}
		return out
	}
	t.Fatalf("the test does not decode %q", name)
	return nil
}

// registryName is the reverse of version.registryID, for reading data-driven registries back.
func registryName(v *version, reg string, id int32) string {
	for name, i := range v.registryIDs(reg) {
		if i == id {
			return name
		}
	}
	return ""
}

// writeAndReadItem writes a stack into a packet and reads it back.
func writeAndReadItem(t *testing.T, v *version, s ItemStack) []byte {
	t.Helper()
	p := v.containerSetSlotPacket(1, 7, 5, s)
	f := splitFrames(t, p)[0]
	if f.id != v.playID("minecraft:container_set_slot") {
		t.Fatalf("%s set slot id %#x", v.name, f.id)
	}
	return f.body
}

// TestItemStackFormat writes a stack with every field the server supports and reads it back
// the way the client's side (Minestom's types) does, for each version.
func TestItemStackFormat(t *testing.T) {
	profile := &Profile{Name: "Alex", UUID: OfflineUUID("Alex"), Textures: "dGV4dHVyZXM="}
	stack := NewItem("diamond_sword", 1)
	stack.Name = Text("Sword of Testing")
	stack.Lore = []Component{Text("line one"), Text("line two")}
	glint := true
	stack.Glint = &glint
	stack.Enchants = map[string]int{"sharpness": 5, "unbreaking": 3}
	stack.Unbreakable = true
	stack.HideTooltip = true
	stack.Model = "spa77:rifle"
	stack.Color = 0xff8800
	stack.Potion = "swiftness"
	stack.Profile = profile
	stack.MaxStack = 8
	stack.Food = true
	stack.ConsumeSeconds = 2.5
	stack.NoSwing = true
	stack.Attributes = []AttributeModifier{{Attribute: "attack_damage", ID: "test:gun", Amount: 3.5, Operation: "add_value", Slot: "mainhand"}}

	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			body := writeAndReadItem(t, v, stack)
			r := newReader(body)
			if windowID := r.varint(); windowID != 1 {
				t.Fatalf("window id %d", windowID)
			}
			if state := r.varint(); state != 7 {
				t.Fatalf("state %d", state)
			}
			if slot := r.i16(); slot != 5 {
				t.Fatalf("slot %d", slot)
			}
			count, name, components := decodeItem(t, v, r)
			if count != 1 || name != "diamond_sword" {
				t.Fatalf("stack %d x %s", count, name)
			}
			if r.off != len(body) {
				t.Fatalf("%d of %d bytes read", r.off, len(body))
			}

			if name := components["custom_name"].(map[string]any); name["text"] != "Sword of Testing" || name["italic"] != false {
				t.Fatalf("custom name %v", name)
			}
			lore := components["lore"].([]map[string]any)
			if len(lore) != 2 || lore[0]["text"] != "line one" || lore[1]["text"] != "line two" {
				t.Fatalf("lore %v", lore)
			}
			if glint, ok := components["enchantment_glint_override"].(bool); !ok || !glint {
				t.Fatalf("glint %v", components["enchantment_glint_override"])
			}
			enchants := components["enchantments"].(map[string]int)
			if enchants["sharpness"] != 5 || enchants["unbreaking"] != 3 || len(enchants) != 2 {
				t.Fatalf("enchantments %v", enchants)
			}
			if components["unbreakable"] != true {
				t.Fatal("unbreakable missing")
			}
			tooltip := components["tooltip_display"].(map[string]any)
			if tooltip["hide_tooltip"] != false {
				t.Fatalf("hide tooltip %v", tooltip["hide_tooltip"])
			}
			if v.protocol >= 778 && tooltip["split_lines"] != true {
				t.Fatalf("split lines %v", tooltip["split_lines"])
			}
			hidden := tooltip["hidden_components"].([]string)
			if len(hidden) < 10 || hidden[0] != "banner_patterns" {
				t.Fatalf("hidden components %v", hidden)
			}
			if components["item_model"] != "spa77:rifle" {
				t.Fatalf("item model %v", components["item_model"])
			}
			if components["dyed_color"] != int32(0xff8800) {
				t.Fatalf("dyed color %v", components["dyed_color"])
			}
			potion := components["potion_contents"].(map[string]any)
			if potion["potion"] != "swiftness" {
				t.Fatalf("potion %v", potion)
			}
			prof := components["profile"].(map[string]any)
			if prof["name"] != "Alex" || prof["uuid"] != OfflineUUID("Alex") {
				t.Fatalf("profile %v", prof)
			}
			if prof["properties"].(map[string]string)["textures"] != "dGV4dHVyZXM=" {
				t.Fatalf("profile textures %v", prof["properties"])
			}
			if components["max_stack_size"] != 8 {
				t.Fatalf("max stack %v", components["max_stack_size"])
			}
			food := components["food"].(map[string]any)
			if food["nutrition"] != 1 || food["can_always_eat"] != true {
				t.Fatalf("food %v", food)
			}
			eat := components["consumable"].(map[string]any)
			if eat["consume_seconds"] != 2.5 || eat["animation"] != int32(1) || eat["sound"] != "entity.generic.eat" {
				t.Fatalf("consumable %v", eat)
			}
			if v.protocol < 777 {
				a, ok := components["swing_animation"].(map[string]any)
				if !ok || a["type"] != int32(0) {
					t.Fatalf("swing animation %v", components["swing_animation"])
				}
			} else {
				for _, key := range []string{"attack_animation", "interact_animation"} {
					a, ok := components[key].(map[string]any)
					if !ok || a["type"] != int32(0) {
						t.Fatalf("%s %v", key, components[key])
					}
				}
			}
			mods := components["attribute_modifiers"].([]map[string]any)
			if len(mods) != 1 || mods[0]["attribute"] != "attack_damage" || mods[0]["id"] != "test:gun" ||
				mods[0]["amount"] != 3.5 || mods[0]["operation"] != int32(0) || mods[0]["slot"] != int32(1) {
				t.Fatalf("attribute modifiers %v", mods)
			}
		})
	}
}

// TestItemStackVersions checks the components whose format changed between versions.
func TestItemStackVersions(t *testing.T) {
	// tooltip_display gained split_lines in 26.4.
	name := Text("x").With("italic", false).nbt()
	for _, v := range versions {
		body := writeAndReadItem(t, v, NewItem("stone", 1).WithName(Text("x")))
		r := newReader(body)
		r.varint()
		r.varint()
		r.i16()
		if count := r.varint(); count != 1 {
			t.Fatalf("%s count %d", v.name, count)
		}
		r.varint() // item
		if added := r.varint(); added != 1 {
			t.Fatalf("%s added %d", v.name, added)
		}
		if removed := r.varint(); removed != 0 {
			t.Fatalf("%s removed %d", v.name, removed)
		}
		if got, want := r.varint(), v.id("data_component_type", "custom_name"); got != want {
			t.Fatalf("%s custom name id %d, want %d", v.name, got, want)
		}
		got := r.raw(len(name))
		if string(got) != string(name) {
			t.Fatalf("%s custom name % x", v.name, got)
		}
	}

	// An empty slot is a single 0.
	for _, v := range versions {
		w := newWriter()
		v.writeItem(w, ItemStack{})
		if len(w.b) != 1 || w.b[0] != 0 {
			t.Fatalf("%s empty item % x", v.name, w.b)
		}
	}

	// 26.2 has swing_animation, 26.3 and 26.4 attack_animation and interact_animation.
	for _, v := range versions {
		body := writeAndReadItem(t, v, NewItem("stick", 1).withNoSwing())
		r := newReader(body)
		r.varint()
		r.varint()
		r.i16()
		decodeItem(t, v, r)
		if r.off != len(body) {
			t.Fatalf("%s no swing: %d of %d bytes", v.name, r.off, len(body))
		}
	}
}

// withNoSwing returns a copy with the arm swing turned off.
func (s ItemStack) withNoSwing() ItemStack { s.NoSwing = true; return s }

// TestEnchantmentIDs checks that enchantment ids come from the registry data the version sends.
func TestEnchantmentIDs(t *testing.T) {
	for _, v := range versions {
		ids := v.registryIDs("enchantment")
		if len(ids) < 40 {
			t.Fatalf("%s has %d enchantments", v.name, len(ids))
		}
		if ids["aqua_affinity"] != 0 {
			t.Fatalf("%s aqua_affinity = %d", v.name, ids["aqua_affinity"])
		}
		if id, ok := ids["sharpness"]; !ok || id < 0 {
			t.Fatalf("%s has no sharpness", v.name)
		}
		if v.registryID("enchantment", "minecraft:sharpness") != ids["sharpness"] {
			t.Fatalf("%s namespace prefix", v.name)
		}
		if v.registryID("enchantment", "no_such_enchantment") != -1 {
			t.Fatalf("%s found an unknown enchantment", v.name)
		}
	}
}

// TestItemStackSizes checks the default maximum stack sizes and which items exist.
func TestItemStackSizes(t *testing.T) {
	cases := map[string]int{
		"stone":            64,
		"diamond_sword":    1,
		"bow":              1,
		"ender_pearl":      16,
		"egg":              16,
		"oak_sign":         16,
		"bucket":           16,
		"snowball":         16,
		"written_book":     16,
		"music_disc_cat":   1,
		"totem_of_undying": 1,
	}
	for name, want := range cases {
		if got := itemMaxStack(name); got != want {
			t.Errorf("itemMaxStack(%q) = %d, want %d", name, got, want)
		}
	}
	if _, ok := Item("not_a_real_item"); ok {
		t.Error("an unknown item was accepted")
	}
	if t2, ok := Item("diamond_sword"); !ok || t2.Name() != "diamond_sword" {
		t.Error("diamond_sword is unknown")
	}
	if s := NewItem("diamond_sword", 1); s.maxStack() != 1 {
		t.Errorf("maxStack() = %d", s.maxStack())
	}
	if s := NewItem("stone", 1).WithTag("a", "b"); s.maxStack() != 64 {
		t.Errorf("maxStack() with tags = %d", s.maxStack())
	}
}
