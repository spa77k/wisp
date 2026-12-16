package server

import (
	"bufio"
	_ "embed"
	"fmt"
	"math"
	"math/bits"
	"sort"
	"strconv"
	"strings"
)

// World is a single in-memory overworld (height -64..319). It starts empty (void)
// and is never saved. Its methods must be called from the game loop.

const (
	worldMinY    = -64
	worldHeight  = 384
	sectionCount = worldHeight / 16
)

// BlockState is a block state id (for example the default state of minecraft:stone is 1).
type BlockState int32

// Air is the air block.
const Air BlockState = 0

type blockInfo struct {
	entityKind    string
	name          string
	def, min, max BlockState
	props         []blockProp // sorted by name; the first is the most significant digit
}

type blockProp struct {
	name   string
	values []string
}

//go:embed blocks.tsv
var blocksTSV string

var blocks, blocksByID = func() (map[string]*blockInfo, []*blockInfo) {
	m := map[string]*blockInfo{}
	var list []*blockInfo
	sc := bufio.NewScanner(strings.NewReader(blocksTSV))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) < 4 {
			continue
		}
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(f[i+1])
		}
		b := &blockInfo{name: f[0], entityKind: blockEntityKind(f[0]), def: BlockState(v[0]), min: BlockState(v[1]), max: BlockState(v[2])}
		if len(f) > 4 && f[4] != "" {
			for _, p := range strings.Split(f[4], ";") {
				k, vals, _ := strings.Cut(p, "=")
				b.props = append(b.props, blockProp{k, strings.Split(vals, ",")})
			}
		}
		m[f[0]] = b
		list = append(list, b)
	}
	return m, list
}()

// maxBlockState is the highest state id, which sets the bits per entry of a direct palette.
var maxBlockState = func() BlockState {
	var m BlockState
	for _, b := range blocks {
		m = max(m, b.max)
	}
	return m
}()

// Block returns a block state by name: "stone", "minecraft:stone", or with properties,
// "oak_stairs[facing=east,half=top]". Properties left out take their default values.
func Block(name string) (BlockState, bool) {
	name = strings.TrimPrefix(name, "minecraft:")
	base, props, hasProps := strings.Cut(name, "[")
	b, ok := blocks[base]
	if !ok {
		return 0, false
	}
	if !hasProps {
		return b.def, true
	}
	props, ok = strings.CutSuffix(props, "]")
	if !ok {
		return 0, false
	}
	st := b.def
	if strings.TrimSpace(props) == "" {
		return st, true
	}
	for _, kv := range strings.Split(props, ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return 0, false
		}
		if st, ok = st.With(strings.TrimSpace(k), strings.TrimSpace(v)); !ok {
			return 0, false
		}
	}
	return st, true
}

func (b BlockState) info() *blockInfo {
	i := sort.Search(len(blocksByID), func(i int) bool { return blocksByID[i].max >= b })
	if i < len(blocksByID) && blocksByID[i].min <= b {
		return blocksByID[i]
	}
	return nil
}

// Name returns the block's name without properties, or "" for an unknown state.
func (b BlockState) Name() string {
	if bi := b.info(); bi != nil {
		return bi.name
	}
	return ""
}

// String returns the block with its properties, as Block accepts it.
func (b BlockState) String() string {
	bi := b.info()
	if bi == nil {
		return fmt.Sprintf("unknown(%d)", int32(b))
	}
	if len(bi.props) == 0 {
		return bi.name
	}
	var sb strings.Builder
	sb.WriteString(bi.name)
	sb.WriteByte('[')
	for i, p := range bi.props {
		if i > 0 {
			sb.WriteByte(',')
		}
		v, _ := b.Property(p.name)
		sb.WriteString(p.name + "=" + v)
	}
	sb.WriteByte(']')
	return sb.String()
}

// Property returns the value of a property, such as "facing".
func (b BlockState) Property(name string) (string, bool) {
	bi := b.info()
	if bi == nil {
		return "", false
	}
	idx := int(b - bi.min)
	for i := len(bi.props) - 1; i >= 0; i-- {
		p := bi.props[i]
		v := p.values[idx%len(p.values)]
		idx /= len(p.values)
		if p.name == name {
			return v, true
		}
	}
	return "", false
}

// With returns the state with a property set to a value; ok is false when the block has no
// such property or value.
func (b BlockState) With(name, value string) (BlockState, bool) {
	bi := b.info()
	if bi == nil {
		return b, false
	}
	stride := 1
	idx := int(b - bi.min)
	for i := len(bi.props) - 1; i >= 0; i-- {
		p := bi.props[i]
		n := len(p.values)
		if p.name == name {
			cur := (idx / stride) % n
			for j, v := range p.values {
				if v == value {
					return bi.min + BlockState(idx+(j-cur)*stride), true
				}
			}
			return b, false
		}
		stride *= n
	}
	return b, false
}

// MustBlock is Block that panics on an unknown name.
func MustBlock(name string) BlockState {
	b, ok := Block(name)
	if !ok {
		panic(fmt.Sprintf("unknown block %q", name))
	}
	return b
}

type chunkPos struct{ x, z int32 }

type section struct {
	blocks [4096]uint16 // index y<<8 | z<<4 | x
	solid  int          // non-air blocks
	// derived counts the blocks whose shape comes from the neighbours (see shape.go)
	derived int
}

type chunk struct {
	sections [sectionCount]*section
	// cached chunk data packet per version, nil when stale or not sent yet
	packet [3][]byte
}

type World struct {
	s      *Server
	chunks map[chunkPos]*chunk
	spawn  Location

	blockEntities map[blockPos]BlockEntity
	entities      map[int32]*Entity
	signs         map[blockPos]*Sign
	ticks         map[blockPos]int64 // scheduled block ticks: position -> due tick

	timeOfDay   int64
	timeAdvance bool

	// derivedBlocks counts the blocks whose shape comes from the neighbours (see shape.go)
	derivedBlocks int
}

func newWorld(s *Server) *World {
	return &World{
		s: s, spawn: Location{X: 0.5, Y: 65, Z: 0.5},
		chunks:        map[chunkPos]*chunk{},
		blockEntities: map[blockPos]BlockEntity{},
		entities:      map[int32]*Entity{},
		signs:         map[blockPos]*Sign{},
		ticks:         map[blockPos]int64{},
	}
}

// Spawn returns where players appear.
func (w *World) Spawn() Location { return w.spawn }

// SetSpawn sets where players appear.
func (w *World) SetSpawn(l Location) { w.spawn = l }

func floorDiv16(v int) int32 { return int32(v >> 4) }

// Block returns the block at a position.
func (w *World) Block(x, y, z int) BlockState {
	if y < worldMinY || y >= worldMinY+worldHeight {
		return Air
	}
	c := w.chunks[chunkPos{floorDiv16(x), floorDiv16(z)}]
	if c == nil {
		return Air
	}
	sec := c.sections[(y-worldMinY)>>4]
	if sec == nil {
		return Air
	}
	return BlockState(sec.blocks[(y&15)<<8|(z&15)<<4|(x&15)])
}

// SetBlock changes a block and shows the change to players who have the chunk. Modules
// implementing BlockChangeHandler are told about the change afterwards. As in vanilla, the
// properties that come from the neighbours (the connections of fences, panes and walls, the
// shape of stairs, snowy grass) are derived for the block and updated on the blocks beside
// it, so the block's own values for them are not kept.
func (w *World) SetBlock(x, y, z int, b BlockState) {
	if b.shapeFlags()&shapeDerived != 0 {
		b = deriveShape(b, w.around(x, y, z))
	}
	if sec := w.place(x, y, z, b); sec != nil {
		w.updateShapesAround(x, y, z, sec)
	}
}

// place stores a block, shows it and tells the modules. It returns the block's section, or
// nil when the block did not change.
func (w *World) place(x, y, z int, b BlockState) *section {
	old, sec := w.set(x, y, z, b)
	if sec == nil {
		return nil
	}
	cx, cz := floorDiv16(x), floorDiv16(z)
	w.s.broadcastPacket(func(v *version) []byte {
		return v.blockChangePacket(x, y, z, b)
	}, nil, func(p *Player) bool { return w.inView(p, cx, cz) })
	w.s.fireBlockChange(x, y, z, old, b)
	return sec
}

// Fill sets every block in the box between two corners (inclusive).
func (w *World) Fill(x1, y1, z1, x2, y2, z2 int, b BlockState) {
	for x := min(x1, x2); x <= max(x1, x2); x++ {
		for y := min(y1, y2); y <= max(y1, y2); y++ {
			for z := min(z1, z2); z <= max(z1, z2); z++ {
				w.SetBlock(x, y, z, b)
			}
		}
	}
}

// set stores a block and returns the previous state and the block's section, or a nil
// section when nothing changed.
func (w *World) set(x, y, z int, b BlockState) (old BlockState, changed *section) {
	if y < worldMinY || y >= worldMinY+worldHeight || b < 0 || b > maxBlockState {
		return Air, nil
	}
	pos := chunkPos{floorDiv16(x), floorDiv16(z)}
	c := w.chunks[pos]
	if c == nil {
		if b == Air {
			return Air, nil
		}
		c = &chunk{}
		w.chunks[pos] = c
	}
	si := (y - worldMinY) >> 4
	sec := c.sections[si]
	if sec == nil {
		if b == Air {
			return Air, nil
		}
		sec = &section{}
		c.sections[si] = sec
	}
	i := (y&15)<<8 | (z&15)<<4 | (x & 15)
	old = BlockState(sec.blocks[i])
	if old == b {
		return old, nil
	}
	sec.blocks[i] = uint16(b)
	switch {
	case old == Air:
		sec.solid++
	case b == Air:
		sec.solid--
	}
	if old.shapeFlags()&shapeDerived != 0 {
		sec.derived--
		w.derivedBlocks--
	}
	if b.shapeFlags()&shapeDerived != 0 {
		sec.derived++
		w.derivedBlocks++
	}
	// the light of the chunks around it may change too
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			if n := w.chunks[chunkPos{pos.x + dx, pos.z + dz}]; n != nil {
				n.packet = [3][]byte{}
			}
		}
	}
	if len(w.blockEntities) > 0 {
		p := blockPos{x, y, z}
		if _, ok := w.blockEntities[p]; ok && !keepBlockEntity(old, b) {
			delete(w.blockEntities, p)
		}
	}
	if len(w.signs) > 0 && !isSignBlock(b) {
		delete(w.signs, blockPos{x, y, z}) // the text goes with the block
	}
	return old, sec
}

// isSignBlock reports whether a block can hold a sign's text.
func isSignBlock(b BlockState) bool {
	name := b.Name()
	return strings.HasSuffix(name, "_sign")
}

// ---- sending chunks ----

func (w *World) inView(p *Player, cx, cz int32) bool {
	vd := int32(w.s.cfg.ViewDistance)
	return abs32(cx-p.chunkX) <= vd && abs32(cz-p.chunkZ) <= vd
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func playerChunk(p *Player) (int32, int32) {
	return chunkCoord(p.x), chunkCoord(p.z)
}

// maxChunkCoord bounds chunk coordinates well inside int32, so loops over a view distance
// around them cannot overflow.
const maxChunkCoord = 1 << 24

// chunkCoord returns the chunk coordinate of a block coordinate, kept within maxChunkCoord.
func chunkCoord(v float64) int32 {
	c := math.Floor(v / 16)
	switch {
	case math.IsNaN(c):
		return 0
	case c > maxChunkCoord:
		return maxChunkCoord
	case c < -maxChunkCoord:
		return -maxChunkCoord
	}
	return int32(c)
}

func (w *World) sendInitialChunks(p *Player) {
	p.chunkX, p.chunkZ = playerChunk(p)
	v := p.ver
	p.conn.send(v.levelChunksLoadStartPacket())
	p.conn.send(v.updateViewPositionPacket(p.chunkX, p.chunkZ))
	vd := int32(w.s.cfg.ViewDistance)
	var out []byte
	n := int32(0)
	for cz := p.chunkZ - vd; cz <= p.chunkZ+vd; cz++ {
		for cx := p.chunkX - vd; cx <= p.chunkX+vd; cx++ {
			out = append(out, w.chunkPacket(cx, cz, v)...)
			n++
		}
	}
	p.conn.send(v.chunkBatchStartPacket())
	p.conn.send(out)
	p.conn.send(v.chunkBatchFinishedPacket(n))
}

// updateView sends the chunks that came into view when the player crossed into another chunk,
// and tells the client to drop the ones that went out of view.
func (w *World) updateView(p *Player) {
	cx, cz := playerChunk(p)
	if cx == p.chunkX && cz == p.chunkZ {
		return
	}
	ox, oz := p.chunkX, p.chunkZ
	vd := int32(w.s.cfg.ViewDistance)
	p.chunkX, p.chunkZ = cx, cz
	v := p.ver
	p.conn.send(v.updateViewPositionPacket(cx, cz))
	var out []byte
	n := int32(0)
	for z := cz - vd; z <= cz+vd; z++ {
		for x := cx - vd; x <= cx+vd; x++ {
			if abs32(x-ox) > vd || abs32(z-oz) > vd {
				out = append(out, w.chunkPacket(x, z, v)...)
				n++
			}
		}
	}
	for z := oz - vd; z <= oz+vd; z++ {
		for x := ox - vd; x <= ox+vd; x++ {
			if abs32(x-cx) > vd || abs32(z-cz) > vd {
				p.conn.send(v.unloadChunkPacket(x, z))
			}
		}
	}
	if n > 0 {
		p.conn.send(v.chunkBatchStartPacket())
		p.conn.send(out)
		p.conn.send(v.chunkBatchFinishedPacket(n))
	}
}

// chunkPacket builds (or reuses) the Chunk Data packet with its light.
func (w *World) chunkPacket(cx, cz int32, v *version) []byte {
	c := w.chunks[chunkPos{cx, cz}]
	if c != nil && c.packet[v.packetIndex] != nil {
		return c.packet[v.packetIndex]
	}
	data := newWriter()
	for i := 0; i < sectionCount; i++ {
		var sec *section
		if c != nil {
			sec = c.sections[i]
		}
		writeSection(data, sec, v)
	}
	b := newWriter()
	b.i32(cx)
	b.i32(cz)
	b.varint(0) // no heightmaps
	b.varint(int32(len(data.b)))
	b.b = append(b.b, data.b...)
	w.writeChunkBlockEntities(b, cx, cz, v)
	writeLight(b, v, w.light(cx, cz))
	pkt := packet(v.playID("minecraft:level_chunk_with_light"), b.b)
	if c != nil {
		c.packet[v.packetIndex] = pkt
	}
	return pkt
}

// writeSection writes block states (single value, indirect palette, or direct) and one biome.
func writeSection(w *writer, sec *section, ver *version) {
	if sec == nil || sec.solid == 0 {
		w.i16(0)
		w.i16(0) // fluid count
		w.u8(0)
		w.varint(int32(Air))
	} else {
		w.i16(int16(sec.solid))
		w.i16(0)
		index := map[uint16]int{}
		var palette []uint16
		converted := make([]uint16, len(sec.blocks))
		for i, b := range sec.blocks {
			cb := uint16(ver.block(BlockState(b)))
			converted[i] = cb
			if _, ok := index[cb]; !ok {
				index[cb] = len(palette)
				palette = append(palette, cb)
			}
		}
		if len(palette) == 1 {
			w.u8(0)
			w.varint(int32(palette[0]))
		} else {
			bpe := max(4, bits.Len(uint(len(palette)-1)))
			direct := bpe > 8
			if direct {
				bpe = ver.stateBits
			}
			w.u8(byte(bpe))
			if !direct {
				w.varint(int32(len(palette)))
				for _, b := range palette {
					w.varint(int32(b))
				}
			}
			perLong := 64 / bpe
			longs := make([]uint64, (4096+perLong-1)/perLong)
			for i, b := range converted {
				v := uint64(b)
				if !direct {
					v = uint64(index[b])
				}
				longs[i/perLong] |= v << (uint(i%perLong) * uint(bpe))
			}
			for _, v := range longs {
				w.i64(int64(v))
			}
		}
	}
	w.u8(0) // biomes: single value
	w.varint(ver.biomePlains)
}

// angle8 converts degrees to a protocol angle byte.
func angle8(deg float32) int8 {
	v := math.Round(float64(deg) * 256 / 360)
	v = math.Mod(v, 256)
	if v > 127 {
		v -= 256
	} else if v < -128 {
		v += 256
	}
	return int8(v)
}
