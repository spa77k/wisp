package server

import "testing"

// The entity kinds the server can spawn. A new kind has to say which data items it sends.
var entityMetaKinds = []EntityKind{
	KindArmorStand, KindVillager, KindItem, KindArrow, KindSnowball, KindFireball,
	KindSmallFireball, KindFirework, KindFallingBlock, KindTNT, KindBlockDisplay,
	KindItemDisplay, KindTextDisplay, KindInteraction, KindWindCharge, KindEnderPearl, KindEgg,
}

// TestSetEntityDataMatchesVanilla parses every set_entity_data the server builds and checks
// each index and serializer against that version's vanilla definition.
func TestSetEntityDataMatchesVanilla(t *testing.T) {
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			for _, kind := range entityMetaKinds {
				t.Run(string(kind), func(t *testing.T) {
					e, fields := entityWithMeta(kind)
					pkt := e.metaPacket(v, false)
					if pkt == nil {
						t.Fatal("no entity data")
					}
					checkEntityData(t, v, string(kind), pkt, fields)
				})
			}
			t.Run("player", func(t *testing.T) {
				p := &Player{eid: 9, sneaking: true, usingSince: 1, usingHand: OffHand}
				fields := []string{"DATA_SHARED_FLAGS_ID", "DATA_POSE", "DATA_LIVING_ENTITY_FLAGS", "DATA_PLAYER_MODE_CUSTOMISATION"}
				got := checkEntityData(t, v, "player", v.playerMetaPacket(p), fields)
				sleepAt, _ := v.entityMetaField("player", "SLEEPING_POS_ID")
				skinAt, skinTyp := v.entityMetaField("player", "DATA_PLAYER_MODE_CUSTOMISATION")
				if got[skinAt] != skinTyp {
					t.Fatalf("skin layers: index %d type %d, packet %v", skinAt, skinTyp, got)
				}
				// 2026-12-15: the skin byte was sent at the sleeping-position index and clients
				// disconnected with "Invalid entity data item type for field 14".
				if typ, ok := got[sleepAt]; ok && typ == skinTyp {
					t.Fatalf("skin layers were sent as the sleeping position (index %d)", sleepAt)
				}
			})
			t.Run("living flags", func(t *testing.T) {
				p := &Player{eid: 9, usingSince: 1, usingHand: MainHand}
				checkEntityData(t, v, "player", v.livingFlagsPacket(p), []string{"DATA_LIVING_ENTITY_FLAGS"})
			})
		})
	}
}

// entityWithMeta builds an entity with every data item that kind's packet can carry set.
func entityWithMeta(kind EntityKind) (*Entity, []string) {
	e := &Entity{kind: kind, eid: 3, name: Text("n"), nameVisible: true, silent: true, noGravity: true,
		invisible: true, glowing: true, fireTicks: 5}
	fields := []string{"DATA_SHARED_FLAGS_ID", "DATA_CUSTOM_NAME", "DATA_CUSTOM_NAME_VISIBLE", "DATA_SILENT", "DATA_NO_GRAVITY"}
	switch kind {
	case KindArmorStand:
		e.small, e.arms, e.noBasePlate, e.marker = true, true, true, true
		fields = append(fields, "DATA_CLIENT_FLAGS")
	case KindItem:
		e.item = NewItem("diamond", 1)
		fields = append(fields, "DATA_ITEM")
	case KindTNT:
		e.fuse = 40
		fields = append(fields, "DATA_FUSE_ID", "DATA_BLOCK_STATE_ID")
	case KindFirework:
		e.life = 20
		e.firework = Firework{Explosions: []FireworkExplosion{{
			Shape: "star", Colors: []int32{1}, FadeColors: []int32{2}, Trail: true,
		}}}
		fields = append(fields, "DATA_ID_FIREWORKS_ITEM")
	case KindInteraction:
		e.width, e.height = 2, 3
		fields = append(fields, "DATA_WIDTH_ID", "DATA_HEIGHT_ID")
	case KindBlockDisplay:
		e.block = MustBlock("stone")
		e.scale = 2
		fields = append(fields, "DATA_BLOCK_STATE_ID", "DATA_SCALE_ID")
	case KindItemDisplay:
		e.item = NewItem("diamond", 1)
		e.scale = 2
		fields = append(fields, "DATA_ITEM_STACK_ID", "DATA_SCALE_ID")
	case KindTextDisplay:
		e.text = Text("hi")
		e.scale = 2
		fields = append(fields, "DATA_TEXT_ID", "DATA_SCALE_ID")
	}
	return e, fields
}

// checkEntityData reads one set_entity_data packet and checks its entries against the vanilla
// definition of entity. It returns the index to serializer id map.
func checkEntityData(t *testing.T, v *version, entity string, pkt []byte, fields []string) map[byte]int32 {
	t.Helper()
	got := parseSetEntityData(t, v, pkt)
	def := definedEntityMeta(t, v, entity)
	if len(got) != len(fields) {
		t.Fatalf("%s: %d entries, want %d (have %v)", entity, len(got), len(fields), got)
	}
	for index, typ := range got {
		want, ok := def[index]
		if !ok || want != typ {
			t.Fatalf("%s: index %d has type %d, definition has %v", entity, index, typ, def)
		}
	}
	for _, field := range fields {
		index, typ := v.entityMetaField(entity, field)
		if got[index] != typ {
			t.Fatalf("%s %s: packet has type %d at %d, want %d (entries %v)", entity, field, got[index], index, typ, got)
		}
	}
	return got
}

// definedEntityMeta is index to serializer id for one entity type, including inherited items.
func definedEntityMeta(t *testing.T, v *version, entity string) map[byte]int32 {
	t.Helper()
	classes := entityMetaClasses[v.packetIndex]
	class := entityMetaOwner[v.packetIndex][entity]
	if class == "" {
		t.Fatalf("%s has no entity class in %s", entity, v.name)
	}
	out := map[byte]int32{}
	for range 64 {
		if class == "" {
			return out
		}
		c, ok := classes[class]
		if !ok {
			t.Fatalf("%s: class %s missing from %s", entity, class, v.name)
		}
		for name, f := range c.fields {
			if prev, exists := out[f.index]; exists && prev != f.typ {
				t.Fatalf("%s %s reuses index %d", entity, name, f.index)
			}
			out[f.index] = f.typ
		}
		class = c.parent
	}
	t.Fatalf("%s: metadata class chain did not end", entity)
	return nil
}

// parseSetEntityData reads the indices and serializer ids of one set_entity_data packet.
func parseSetEntityData(t *testing.T, v *version, pkt []byte) map[byte]int32 {
	t.Helper()
	fs := splitFrames(t, pkt)
	if len(fs) != 1 || fs[0].id != v.playID("minecraft:set_entity_data") {
		t.Fatalf("want one set_entity_data, got %d frames", len(fs))
	}
	r := newReader(fs[0].body)
	r.varint()
	out := map[byte]int32{}
	for {
		index := r.u8()
		if r.err != nil {
			t.Fatalf("entity data: %v", r.err)
		}
		if index == 0xff {
			break
		}
		typ := r.varint()
		if _, dup := out[index]; dup {
			t.Fatalf("duplicate metadata index %d", index)
		}
		out[index] = typ
		skipMetaValue(t, v, r, typ)
	}
	if r.err != nil || r.off != len(fs[0].body) {
		t.Fatalf("entity data: %v, %d of %d bytes", r.err, r.off, len(fs[0].body))
	}
	return out
}

// skipMetaValue walks one metadata value. The layout follows the serializer the server writes.
func skipMetaValue(t *testing.T, v *version, r *reader, typ int32) {
	t.Helper()
	names := metaSerializers[v.packetIndex]
	if typ < 0 || int(typ) >= len(names) {
		t.Fatalf("serializer id %d", typ)
	}
	switch names[typ] {
	case "BYTE", "BOOLEAN":
		r.u8()
	case "INT", "BLOCK_STATE", "POSE":
		r.varint()
	case "FLOAT":
		r.f32()
	case "COMPONENT":
		skipEntityNBT(r)
	case "OPTIONAL_COMPONENT":
		if r.bool() {
			skipEntityNBT(r)
		}
	case "ITEM_STACK":
		skipMetaItem(t, v, r)
	case "VECTOR3":
		r.f32()
		r.f32()
		r.f32()
	default:
		t.Fatalf("cannot skip serializer %s", names[typ])
	}
	if r.err != nil {
		t.Fatalf("serializer %s: %v", names[typ], r.err)
	}
}

// skipMetaItem walks an item stack. The only component the entity metadata writer adds is fireworks.
func skipMetaItem(t *testing.T, v *version, r *reader) {
	t.Helper()
	if r.varint() == 0 {
		return
	}
	r.varint()
	added, removed := int(r.varint()), int(r.varint())
	fw := v.id("data_component_type", "fireworks")
	for range added {
		if comp := r.varint(); comp != fw {
			t.Fatalf("cannot skip component %d", comp)
		}
		r.varint()
		n := int(r.varint())
		for range n {
			r.varint()
			for range int(r.varint()) {
				r.i32()
			}
			for range int(r.varint()) {
				r.i32()
			}
			r.bool()
			r.bool()
		}
	}
	for range removed {
		r.varint()
	}
}

// TestSetEntityDataFull checks the update packet of an entity at its defaults: every data item
// the kind can carry goes out, so one set back to its default reaches the client, and each
// matches the vanilla definition. The first packet leaves the defaults out.
func TestSetEntityDataFull(t *testing.T) {
	always := map[EntityKind][]string{
		KindTNT:          {"DATA_FUSE_ID", "DATA_BLOCK_STATE_ID"},
		KindFirework:     {"DATA_ID_FIREWORKS_ITEM"},
		KindBlockDisplay: {"DATA_BLOCK_STATE_ID"},
		KindItemDisplay:  {"DATA_ITEM_STACK_ID"},
	}
	for _, v := range versions {
		t.Run(v.name, func(t *testing.T) {
			for _, kind := range entityMetaKinds {
				t.Run(string(kind), func(t *testing.T) {
					_, fields := entityWithMeta(kind)
					e := &Entity{kind: kind, eid: 3}
					checkEntityData(t, v, string(kind), e.metaPacket(v, true), fields)
					first := e.metaPacket(v, false)
					if want := always[kind]; want == nil {
						if first != nil {
							t.Fatalf("defaults were sent on spawn: %v", parseSetEntityData(t, v, first))
						}
					} else {
						checkEntityData(t, v, string(kind), first, want)
					}
				})
			}
		})
	}
}

// TestSetEntityDataFullDefaults checks the values of the update packet for an entity at its
// defaults: no flags, no name, an empty text and the scale 1.
func TestSetEntityDataFullDefaults(t *testing.T) {
	v := defaultVersion
	e := &Entity{kind: KindTextDisplay, eid: 3}
	fs := splitFrames(t, e.metaPacket(v, true))
	r := newReader(fs[0].body)
	r.varint()
	flagsAt, _ := v.entityMetaField("text_display", "DATA_SHARED_FLAGS_ID")
	nameAt, _ := v.entityMetaField("text_display", "DATA_CUSTOM_NAME")
	textAt, _ := v.entityMetaField("text_display", "DATA_TEXT_ID")
	scaleAt, _ := v.entityMetaField("text_display", "DATA_SCALE_ID")
	seen := map[byte]bool{}
	for {
		index := r.u8()
		if index == 0xff || r.err != nil {
			break
		}
		typ := r.varint()
		seen[index] = true
		switch index {
		case flagsAt:
			if f := r.u8(); f != 0 {
				t.Fatalf("flags %#x, want 0", f)
			}
		case nameAt:
			if r.bool() {
				t.Fatal("the absent name was sent as present")
			}
		case textAt:
			skipEntityNBT(r)
		case scaleAt:
			for range 3 {
				if s := r.f32(); s != 1 {
					t.Fatalf("scale %v, want 1", s)
				}
			}
		default:
			skipMetaValue(t, v, r, typ)
		}
	}
	for _, at := range []byte{flagsAt, nameAt, textAt, scaleAt} {
		if !seen[at] {
			t.Fatalf("index %d missing (have %v)", at, seen)
		}
	}
}
