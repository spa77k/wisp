package server

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
)

// Static registry ids (items, entity types, sounds, particles, effects, attributes, menus and
// more) differ between versions. Each version's names are embedded compressed and decoded on
// first use, so a server that never needs them keeps nothing in memory.

//go:embed ids_26.2.txt.gz
var ids776 []byte

//go:embed ids_26.3.txt.gz
var ids777 []byte

//go:embed ids_26.4.txt.gz
var ids778 []byte

var idsData = [len(versions)][]byte{ids776, ids777, ids778}

// idTable is one static registry of one version.
type idTable struct {
	names []string         // by protocol id, without the minecraft: prefix
	ids   map[string]int32 // by name without the prefix
}

var idsOnce [len(versions)]sync.Once
var idTables [len(versions)]map[string]*idTable

func (v *version) idTables() map[string]*idTable {
	i := v.packetIndex
	idsOnce[i].Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(idsData[i]))
		if err != nil {
			panic(err)
		}
		raw, err := io.ReadAll(zr)
		if err != nil {
			panic(err)
		}
		tables := map[string]*idTable{}
		var cur *idTable
		for _, line := range strings.Split(string(raw), "\n") {
			switch {
			case line == "":
				cur = nil
			case cur == nil:
				cur = &idTable{ids: map[string]int32{}}
				tables[line] = cur
			default:
				cur.ids[line] = int32(len(cur.names))
				cur.names = append(cur.names, line)
			}
		}
		idTables[i] = tables
	})
	return idTables[i]
}

// id returns the protocol id of name ("stone" or "minecraft:stone") in the static registry reg
// ("item", "entity_type", "sound_event", "particle_type", "mob_effect", "attribute", "menu",
// "data_component_type", "block_entity_type", "potion", "villager_profession", "villager_type"),
// or -1 when this version does not have it.
func (v *version) id(reg, name string) int32 {
	t := v.idTables()[reg]
	if t == nil {
		return -1
	}
	if id, ok := t.ids[strings.TrimPrefix(name, "minecraft:")]; ok {
		return id
	}
	return -1
}

// idName returns the name (without the minecraft: prefix) of id in the static registry reg,
// or "" when it is out of range.
func (v *version) idName(reg string, id int32) string {
	t := v.idTables()[reg]
	if t == nil || id < 0 || int(id) >= len(t.names) {
		return ""
	}
	return t.names[id]
}
