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

// section holds the blocks of a 16x16x16 section, indexed y<<8 | z<<4 | x. A section
// without blocks is not kept.
type section struct {
	blocks [4096]uint16
}

// chunkCache holds what is worked out from a chunk and its eight neighbours: the light and
// the chunk data packet per version. A nil field is stale or not built yet.
type chunkCache struct {
	packet [3][]byte
	light  *chunkLight
}

// chunk holds the sections of a chunk that have blocks. A chunk without blocks is not kept.
type chunk struct {
	sections [sectionCount]*section
	solid    [sectionCount]int16 // non-air blocks per section
	// derived counts the blocks per section whose shape comes from the neighbours (see shape.go)
	derived [sectionCount]int16
	chunkCache
}

// empty reports whether no section of the chunk is kept.
func (c *chunk) empty() bool {
	for _, sec := range c.sections {
		if sec != nil {
			return false
		}
	}
	return true
}

type World struct {
	s      *Server
	chunks map[chunkPos]*chunk
	spawn  Location

	// emptyCache caches the light and packets of chunks without blocks next to a chunk with
	// blocks. Chunks with no blocks around them are not kept here.
	emptyCache map[chunkPos]*chunkCache

	blockEntities map[blockPos]BlockEntity
	entities      map[int32]*Entity
	signs         map[blockPos]*Sign
	ticks         map[blockPos]int64 // scheduled block ticks: position -> due tick

	timeOfDay   int64
	timeAdvance bool

	// derivedBlocks counts the blocks whose shape comes from the neighbours (see shape.go)
	derivedBlocks int

	// batch collects the block changes of SetBlocks to send them together; nil otherwise
	batch *blockBatch

	// work buffers of light, reused between chunks
	lightDamp, lightSky, lightBlk []uint8
	lightQueue                    []int32
}

func newWorld(s *Server) *World {
	return &World{
		s: s, spawn: Location{X: 0.5, Y: 65, Z: 0.5},
		chunks:        map[chunkPos]*chunk{},
		emptyCache:    map[chunkPos]*chunkCache{},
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
	if w.place(x, y, z, b) {
		w.updateShapesAround(x, y, z)
	}
}

// BlockChange is one block of SetBlocks.
type BlockChange struct {
	X, Y, Z int
	Block   BlockState
}

// SetBlocks changes many blocks as SetBlock does, one after another, and shows the changes
// together: one packet per 16x16x16 section that changed (a single block update when only one
// block of it did).
func (w *World) SetBlocks(changes []BlockChange) {
	if w.batch != nil { // called from a handler of an outer SetBlocks: that one sends
		for _, c := range changes {
			w.SetBlock(c.X, c.Y, c.Z, c.Block)
		}
		return
	}
	w.batch = &blockBatch{}
	defer func() {
		bt := w.batch
		w.batch = nil
		w.flushBatch(bt)
	}()
	for _, c := range changes {
		w.SetBlock(c.X, c.Y, c.Z, c.Block)
	}
}

// sectionKey names a 16x16x16 section by its section coordinates.
type sectionKey struct{ x, y, z int32 }

// blockBatch is the block changes waiting to be sent by SetBlocks, by section in the order
// they first changed.
type blockBatch struct {
	order []sectionKey
	pos   map[sectionKey][]blockPos
	seen  map[blockPos]bool
}

func (bt *blockBatch) add(x, y, z int) {
	p := blockPos{x, y, z}
	if bt.seen[p] {
		return
	}
	if bt.seen == nil {
		bt.seen = map[blockPos]bool{}
		bt.pos = map[sectionKey][]blockPos{}
	}
	bt.seen[p] = true
	k := sectionKey{floorDiv16(x), floorDiv16(y), floorDiv16(z)}
	if _, ok := bt.pos[k]; !ok {
		bt.order = append(bt.order, k)
	}
	bt.pos[k] = append(bt.pos[k], p)
}

// flushBatch sends the changed blocks as they are now.
func (w *World) flushBatch(bt *blockBatch) {
	for _, k := range bt.order {
		ps := bt.pos[k]
		filter := func(p *Player) bool { return w.inView(p, k.x, k.z) }
		if len(ps) == 1 {
			p := ps[0]
			b := w.Block(p.x, p.y, p.z)
			w.s.broadcastPacket(func(v *version) []byte { return v.blockChangePacket(p.x, p.y, p.z, b) }, nil, filter)
			continue
		}
		states := make([]BlockState, len(ps))
		for i, p := range ps {
			states[i] = w.Block(p.x, p.y, p.z)
		}
		w.s.broadcastPacket(func(v *version) []byte { return v.sectionBlocksPacket(k, ps, states) }, nil, filter)
	}
}

// place stores a block, shows it and tells the modules. It reports whether the block changed.
func (w *World) place(x, y, z int, b BlockState) bool {
	old, changed := w.set(x, y, z, b)
	if !changed {
		return false
	}
	if w.batch != nil {
		w.batch.add(x, y, z)
	} else {
		cx, cz := floorDiv16(x), floorDiv16(z)
		w.s.broadcastPacket(func(v *version) []byte {
			return v.blockChangePacket(x, y, z, b)
		}, nil, func(p *Player) bool { return w.inView(p, cx, cz) })
	}
	w.s.fireBlockChange(x, y, z, old, b)
	return true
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

// SectionHasBlocks reports whether the 16x16x16 section holding a position has any block
// other than air (false outside the world's height).
func (w *World) SectionHasBlocks(x, y, z int) bool {
	if y < worldMinY || y >= worldMinY+worldHeight {
		return false
	}
	c := w.chunks[chunkPos{floorDiv16(x), floorDiv16(z)}]
	return c != nil && c.solid[(y-worldMinY)>>4] > 0
}

// set stores a block and returns the previous state and whether it changed. A section left
// without blocks is let go, and so is a chunk left without sections.
func (w *World) set(x, y, z int, b BlockState) (old BlockState, changed bool) {
	if y < worldMinY || y >= worldMinY+worldHeight || b < 0 || b > maxBlockState {
		return Air, false
	}
	pos := chunkPos{floorDiv16(x), floorDiv16(z)}
	c := w.chunks[pos]
	if c == nil {
		if b == Air {
			return Air, false
		}
		c = &chunk{}
		w.chunks[pos] = c
	}
	si := (y - worldMinY) >> 4
	sec := c.sections[si]
	if sec == nil {
		if b == Air {
			return Air, false
		}
		sec = &section{}
		c.sections[si] = sec
	}
	i := (y&15)<<8 | (z&15)<<4 | (x & 15)
	old = BlockState(sec.blocks[i])
	if old == b {
		return old, false
	}
	sec.blocks[i] = uint16(b)
	switch {
	case old == Air:
		c.solid[si]++
	case b == Air:
		c.solid[si]--
	}
	if old.shapeFlags()&shapeDerived != 0 {
		c.derived[si]--
		w.derivedBlocks--
	}
	if b.shapeFlags()&shapeDerived != 0 {
		c.derived[si]++
		w.derivedBlocks++
	}
	// the light of the chunks around it may change too
	w.invalidateAround(pos)
	if c.solid[si] == 0 && c.derived[si] == 0 {
		c.sections[si] = nil
		if c.empty() {
			delete(w.chunks, pos)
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
	return old, true
}

// invalidateAround drops the cached light and packets of a chunk and its eight neighbours.
func (w *World) invalidateAround(pos chunkPos) {
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			p := chunkPos{pos.x + dx, pos.z + dz}
			if n := w.chunks[p]; n != nil {
				n.chunkCache = chunkCache{}
			}
			if len(w.emptyCache) > 0 {
				delete(w.emptyCache, p)
			}
		}
	}
}

// dropPackets drops the cached packets of a chunk (its light stays).
func (w *World) dropPackets(pos chunkPos) {
	if c := w.chunks[pos]; c != nil {
		c.packet = [3][]byte{}
	}
	if e := w.emptyCache[pos]; e != nil {
		e.packet = [3][]byte{}
	}
}

// signBlocks marks the block states that can hold a sign's text.
var signBlocks = func() []bool {
	out := make([]bool, maxBlockState+1)
	for _, bi := range blocksByID {
		if strings.HasSuffix(bi.name, "_sign") {
			for st := bi.min; st <= bi.max; st++ {
				out[st] = true
			}
		}
	}
	return out
}()

// isSignBlock reports whether a block can hold a sign's text.
func isSignBlock(b BlockState) bool {
	return b >= 0 && int(b) < len(signBlocks) && signBlocks[b]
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
	pkts := make([][]byte, 0, (2*vd+1)*(2*vd+1))
	for cz := p.chunkZ - vd; cz <= p.chunkZ+vd; cz++ {
		for cx := p.chunkX - vd; cx <= p.chunkX+vd; cx++ {
			pkts = append(pkts, w.chunkPacket(cx, cz, v))
		}
	}
	p.conn.send(v.chunkBatchStartPacket())
	p.conn.send(joinPackets(pkts))
	p.conn.send(v.chunkBatchFinishedPacket(int32(len(pkts))))
}

// joinPackets puts packets one after another in one new slice.
func joinPackets(pkts [][]byte) []byte {
	n := 0
	for _, b := range pkts {
		n += len(b)
	}
	out := make([]byte, 0, n)
	for _, b := range pkts {
		out = append(out, b...)
	}
	return out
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
	var pkts [][]byte
	for z := cz - vd; z <= cz+vd; z++ {
		for x := cx - vd; x <= cx+vd; x++ {
			if abs32(x-ox) > vd || abs32(z-oz) > vd {
				pkts = append(pkts, w.chunkPacket(x, z, v))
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
	if len(pkts) > 0 {
		p.conn.send(v.chunkBatchStartPacket())
		p.conn.send(joinPackets(pkts))
		p.conn.send(v.chunkBatchFinishedPacket(int32(len(pkts))))
	}
}

// blocksAround reports whether a chunk next to pos (not pos itself) has blocks.
func (w *World) blocksAround(pos chunkPos) bool {
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			if (dx != 0 || dz != 0) && w.chunks[chunkPos{pos.x + dx, pos.z + dz}] != nil {
				return true
			}
		}
	}
	return false
}

// cacheOf returns where the light and packets of a chunk are cached, or nil for a chunk with
// no blocks in or around it, whose light is empty.
func (w *World) cacheOf(pos chunkPos) *chunkCache {
	if c := w.chunks[pos]; c != nil {
		return &c.chunkCache
	}
	if !w.blocksAround(pos) {
		return nil
	}
	e := w.emptyCache[pos]
	if e == nil {
		e = &chunkCache{}
		w.emptyCache[pos] = e
	}
	return e
}

// noLight is the light of a chunk with no blocks in or around it. It is shared: never change it.
var noLight chunkLight

// chunkLightOf returns the (cached) light of a chunk. The result must not be changed.
func (w *World) chunkLightOf(cx, cz int32) *chunkLight {
	cache := w.cacheOf(chunkPos{cx, cz})
	if cache == nil {
		return &noLight
	}
	if cache.light == nil {
		l := w.light(cx, cz)
		cache.light = &l
	}
	return cache.light
}

// chunkPacket builds (or reuses) the Chunk Data packet with its light.
func (w *World) chunkPacket(cx, cz int32, v *version) []byte {
	pos := chunkPos{cx, cz}
	cache := w.cacheOf(pos)
	if cache == nil {
		if len(w.signs) == 0 {
			return v.emptyChunkPacket(cx, cz)
		}
		return w.buildChunkPacket(cx, cz, v, &noLight)
	}
	if pkt := cache.packet[v.packetIndex]; pkt != nil {
		return pkt
	}
	pkt := w.buildChunkPacket(cx, cz, v, w.chunkLightOf(cx, cz))
	cache.packet[v.packetIndex] = pkt
	return pkt
}

// buildChunkPacket builds the Chunk Data packet of a chunk with the given light.
func (w *World) buildChunkPacket(cx, cz int32, v *version, light *chunkLight) []byte {
	c := w.chunks[chunkPos{cx, cz}]
	b := newWriter()
	b.i32(cx)
	b.i32(cz)
	b.varint(0) // no heightmaps
	writeChunkData(b, c, v)
	w.writeChunkBlockEntities(b, cx, cz, v)
	writeLight(b, v, *light)
	return packet(v.playID("minecraft:level_chunk_with_light"), b.b)
}

// writeChunkData writes the size and the sections of a chunk (nil for one without blocks).
func writeChunkData(b *writer, c *chunk, v *version) {
	data := newWriter()
	for i := 0; i < sectionCount; i++ {
		var sec *section
		solid := 0
		if c != nil {
			sec, solid = c.sections[i], int(c.solid[i])
		}
		writeSection(data, sec, solid, v)
	}
	b.varint(int32(len(data.b)))
	b.b = append(b.b, data.b...)
}

// emptyChunkPacket returns the packet of a chunk without blocks, signs or light around it.
// Such packets differ only in the coordinates, so one built ahead is copied.
func (v *version) emptyChunkPacket(cx, cz int32) []byte {
	v.emptyChunkOnce.Do(func() {
		b := newWriter()
		b.i32(0)
		b.i32(0)
		b.varint(0) // no heightmaps
		writeChunkData(b, nil, v)
		b.varint(0) // no block entities
		writeLight(b, v, noLight)
		v.emptyChunk = packet(v.playID("minecraft:level_chunk_with_light"), b.b)
		v.emptyChunkAt = len(v.emptyChunk) - len(b.b)
	})
	out := make([]byte, len(v.emptyChunk))
	copy(out, v.emptyChunk)
	at := out[v.emptyChunkAt:]
	at[0], at[1], at[2], at[3] = byte(cx>>24), byte(cx>>16), byte(cx>>8), byte(cx)
	at[4], at[5], at[6], at[7] = byte(cz>>24), byte(cz>>16), byte(cz>>8), byte(cz)
	return out
}

// writeSection writes block states (single value, indirect palette, or direct) and one biome.
// solid is the number of non-air blocks in the section.
func writeSection(w *writer, sec *section, solid int, ver *version) {
	if sec == nil || solid == 0 {
		w.i16(0)
		w.i16(0) // fluid count
		w.u8(0)
		w.varint(int32(Air))
	} else {
		w.i16(int16(solid))
		w.i16(0)
		// The palette lists the states in the order they first appear. A section with more
		// than 256 states is sent with the direct palette, so no more are tracked.
		var palette [256]uint16
		var converted [4096]uint16
		var index [4096]uint8
		n, direct := 0, false
		last, lastIdx := -1, 0
		for i, b := range sec.blocks {
			cb := uint16(ver.block(BlockState(b)))
			converted[i] = cb
			if direct {
				continue
			}
			if int(cb) == last {
				index[i] = uint8(lastIdx)
				continue
			}
			j := 0
			for j < n && palette[j] != cb {
				j++
			}
			if j == n {
				if n == len(palette) {
					direct = true
					continue
				}
				palette[n] = cb
				n++
			}
			index[i] = uint8(j)
			last, lastIdx = int(cb), j
		}
		if !direct && n == 1 {
			w.u8(0)
			w.varint(int32(palette[0]))
		} else {
			bpe := ver.stateBits
			if !direct {
				bpe = max(4, bits.Len(uint(n-1)))
			}
			w.u8(byte(bpe))
			if !direct {
				w.varint(int32(n))
				for _, b := range palette[:n] {
					w.varint(int32(b))
				}
			}
			perLong := 64 / bpe
			var buf [1024]uint64
			var longs []uint64
			if nl := (4096 + perLong - 1) / perLong; nl <= len(buf) {
				longs = buf[:nl]
			} else {
				longs = make([]uint64, nl)
			}
			for i, b := range converted {
				v := uint64(b)
				if !direct {
					v = uint64(index[i])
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
