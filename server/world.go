package server

import (
	"bufio"
	_ "embed"
	"fmt"
	"math"
	"math/bits"
	"slices"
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
// the chunk data packet per version. A nil field is not built yet.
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

	// cache holds the light and packets of chunks with blocks in or around them, dropped when
	// a block around changes. clean is a chunk whose neighbourhood has nothing cached since it
	// was last dropped, so further changes there have nothing to drop.
	cache   map[chunkPos]*chunkCache
	clean   chunkPos
	isClean bool
	// viewersStale is set when a player changed chunks, joined or left: every entity's
	// viewers are brought up to date on the next tick
	viewersStale bool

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

	// gen counts the restores, so that work going over the chunks can tell they were replaced
	gen uint64

	// work buffers of light, reused between chunks
	lightDamp, lightSky, lightBlk []uint8
	lightQueue                    []int32
}

func newWorld(s *Server) *World {
	return &World{
		s: s, spawn: Location{X: 0.5, Y: 65, Z: 0.5},
		chunks:        map[chunkPos]*chunk{},
		cache:         map[chunkPos]*chunkCache{},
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
	w.batched(func() {
		for _, c := range changes {
			w.SetBlock(c.X, c.Y, c.Z, c.Block)
		}
	})
}

// Fill sets every block in the box between two corners (inclusive) as SetBlocks does.
func (w *World) Fill(x1, y1, z1, x2, y2, z2 int, b BlockState) {
	w.batched(func() {
		for x := min(x1, x2); x <= max(x1, x2); x++ {
			for y := min(y1, y2); y <= max(y1, y2); y++ {
				for z := min(z1, z2); z <= max(z1, z2); z++ {
					w.SetBlock(x, y, z, b)
				}
			}
		}
	})
}

// batched runs f with the block changes collected and sent together at the end. Called again
// from inside f (by a handler of a change), it just runs f: the outer call sends.
func (w *World) batched(f func()) {
	if w.batch != nil {
		f()
		return
	}
	w.batch = &blockBatch{}
	defer func() {
		bt := w.batch
		w.batch = nil
		w.flushBatch(bt)
	}()
	f()
}

// sectionKey names a 16x16x16 section by its section coordinates.
type sectionKey struct{ x, y, z int32 }

// blockBatch is the block changes waiting to be sent: per section in the order they first
// changed, a bit for each changed block (index y<<8 | z<<4 | x).
type blockBatch struct {
	order   []sectionKey
	changed map[sectionKey]*[64]uint64
	signs   []blockPos // signs whose text is sent again after the blocks
}

func (bt *blockBatch) add(x, y, z int) {
	k := sectionKey{floorDiv16(x), floorDiv16(y), floorDiv16(z)}
	m := bt.changed[k]
	if m == nil {
		if bt.changed == nil {
			bt.changed = map[sectionKey]*[64]uint64{}
		}
		m = new([64]uint64)
		bt.changed[k] = m
		bt.order = append(bt.order, k)
	}
	i := (y&15)<<8 | (z&15)<<4 | (x & 15)
	m[i>>6] |= 1 << (i & 63)
}

// flushBatch sends the changed blocks as they are now to the players who have the section.
func (w *World) flushBatch(bt *blockBatch) {
	for _, k := range bt.order {
		m := bt.changed[k]
		w.sendToViewers(k.x, k.z, func(v *version) []byte {
			sec := w.section(k)
			n := 0
			for _, word := range m {
				n += bits.OnesCount64(word)
			}
			if n == 1 {
				i := firstBit(m)
				return v.blockChangePacket(int(k.x)*16+i&15, int(k.y)*16+i>>8, int(k.z)*16+i>>4&15, sec.at(i))
			}
			return v.sectionBlocksPacket(k, m, n, sec)
		})
	}
	for _, p := range bt.signs {
		if w.signs[p] != nil {
			w.sendBlockEntity(p.x, p.y, p.z)
		}
	}
}

// section returns a section, or nil when it has no blocks.
func (w *World) section(k sectionKey) *section {
	si := int(k.y) - worldMinY>>4
	c := w.chunks[chunkPos{k.x, k.z}]
	if c == nil || si < 0 || si >= sectionCount {
		return nil
	}
	return c.sections[si]
}

// firstBit returns the index of the lowest set bit of m.
func firstBit(m *[64]uint64) int {
	for i, word := range m {
		if word != 0 {
			return i<<6 | bits.TrailingZeros64(word)
		}
	}
	return -1
}

// at returns the block at index i of the section (air in a nil section).
func (sec *section) at(i int) BlockState {
	if sec == nil {
		return Air
	}
	return BlockState(sec.blocks[i])
}

// sendToViewers sends a packet, built once per version, to the players who have the chunk in
// view. Nothing is built while nobody has it.
func (w *World) sendToViewers(cx, cz int32, build func(v *version) []byte) {
	var pv perVersion
	for _, p := range w.s.players {
		if w.inView(p, cx, cz) {
			pv.send(p, build)
		}
	}
}

// place stores a block, shows it and tells the modules. It reports whether the block changed.
func (w *World) place(x, y, z int, b BlockState) bool {
	hadSign := len(w.signs) > 0 && w.signs[blockPos{x, y, z}] != nil
	old, changed := w.set(x, y, z, b)
	if !changed {
		return false
	}
	if w.batch != nil {
		if len(w.s.players) > 0 {
			w.batch.add(x, y, z)
		}
	} else {
		w.sendToViewers(floorDiv16(x), floorDiv16(z), func(v *version) []byte { return v.blockChangePacket(x, y, z, b) })
	}
	if hadSign && isSignBlock(b) && old.Name() != b.Name() {
		// the text stays, but the client drops it with the old block: send it again
		if w.batch != nil {
			if len(w.s.players) > 0 {
				w.batch.signs = append(w.batch.signs, blockPos{x, y, z})
			}
		} else {
			w.sendBlockEntity(x, y, z)
		}
	}
	w.s.fireBlockChange(x, y, z, old, b)
	return true
}

// ClearBox sets every block in the box between two corners (inclusive) to air. A section that
// lies wholly in the box is let go at once, and the chunks around it are sent again to the
// players who have them; the blocks of the other sections go as Fill would clear them. Modules
// implementing BlockChangeHandler are told about every block removed, and the blocks next to
// the box whose shape comes from the neighbours (fences, panes, walls, stairs) are derived again.
func (w *World) ClearBox(x1, y1, z1, x2, y2, z2 int) {
	x1, x2 = min(x1, x2), max(x1, x2)
	y1, y2 = max(min(y1, y2), worldMinY), min(max(y1, y2), worldMinY+worldHeight-1)
	z1, z2 = min(z1, z2), max(z1, z2)
	if y1 > y2 {
		return
	}
	cx1, cx2, cz1, cz2 := floorDiv16(x1), floorDiv16(x2), floorDiv16(z1), floorDiv16(z2)
	var inBox []chunkPos
	if area := (int64(cx2) - int64(cx1) + 1) * (int64(cz2) - int64(cz1) + 1); area > int64(len(w.chunks)) {
		for pos := range w.chunks {
			if pos.x >= cx1 && pos.x <= cx2 && pos.z >= cz1 && pos.z <= cz2 {
				inBox = append(inBox, pos)
			}
		}
	} else {
		for cx := cx1; cx <= cx2; cx++ {
			for cz := cz1; cz <= cz2; cz++ {
				if w.chunks[chunkPos{cx, cz}] != nil {
					inBox = append(inBox, chunkPos{cx, cz})
				}
			}
		}
	}
	type goneSection struct {
		k   sectionKey
		sec *section
	}
	var gone []goneSection
	gen := w.gen
	w.batched(func() {
		for _, pos := range inBox {
			if w.gen != gen {
				return // a module restored the world while being told about a change
			}
			c := w.chunks[pos]
			if c == nil {
				continue // a module cleared it while being told about a change
			}
			bx, bz := int(pos.x)*16, int(pos.z)*16
			for si := (y1 - worldMinY) >> 4; si <= (y2-worldMinY)>>4; si++ {
				if c.sections[si] == nil {
					continue
				}
				by := worldMinY + si*16
				if bx >= x1 && bx+15 <= x2 && by >= y1 && by+15 <= y2 && bz >= z1 && bz+15 <= z2 {
					gone = append(gone, goneSection{sectionKey{pos.x, int32(si + worldMinY>>4), pos.z}, c.sections[si]})
					w.derivedBlocks -= int(c.derived[si])
					c.sections[si], c.solid[si], c.derived[si] = nil, 0, 0
					continue
				}
				for y := max(y1, by); y <= min(y2, by+15); y++ {
					for z := max(z1, bz); z <= min(z2, bz+15); z++ {
						for x := max(x1, bx); x <= min(x2, bx+15); x++ {
							sec := c.sections[si]
							if sec == nil {
								break
							}
							if sec.blocks[(y&15)<<8|(z&15)<<4|(x&15)] != 0 {
								w.place(x, y, z, Air)
							}
						}
					}
				}
			}
		}
		if w.derivedBlocks > 0 && w.gen == gen {
			w.updateShapesOnFaces(x1, y1, z1, x2, y2, z2)
		}
		if len(gone) == 0 || w.gen != gen {
			return
		}
		goneAt := make(map[sectionKey]bool, len(gone))
		for _, g := range gone {
			goneAt[g.k] = true
			pos := chunkPos{g.k.x, g.k.z}
			w.invalidateAround(pos)
			if c := w.chunks[pos]; c != nil && c.empty() {
				delete(w.chunks, pos)
			}
		}
		at := func(p blockPos) sectionKey { return sectionKey{floorDiv16(p.x), floorDiv16(p.y), floorDiv16(p.z)} }
		for p := range w.blockEntities {
			if goneAt[at(p)] {
				delete(w.blockEntities, p)
			}
		}
		for p := range w.signs {
			if goneAt[at(p)] {
				delete(w.signs, p)
			}
		}
		if w.s.hasBlockChangeHandler() {
			for _, g := range gone {
				for i, b := range g.sec.blocks {
					if b != 0 {
						w.s.fireBlockChange(int(g.k.x)*16+i&15, int(g.k.y)*16+i>>8, int(g.k.z)*16+i>>4&15, BlockState(b), Air)
					}
				}
			}
		}
	})
	if len(gone) > 0 && len(w.s.players) > 0 && w.gen == gen {
		// their light changed too, which only a chunk packet carries
		around := map[chunkPos]bool{}
		for _, g := range gone {
			for dz := int32(-1); dz <= 1; dz++ {
				for dx := int32(-1); dx <= 1; dx++ {
					around[chunkPos{g.k.x + dx, g.k.z + dz}] = true
				}
			}
		}
		w.resendChunks(around)
	}
}

// resendChunks sends chunks again to the players who have them in view.
func (w *World) resendChunks(chunks map[chunkPos]bool) {
	for _, p := range w.s.players {
		var pkts [][]byte
		for pos := range chunks {
			if w.inView(p, pos.x, pos.z) {
				if pkts == nil {
					pkts = append(pkts, p.ver.chunkBatchStartPacket())
				}
				pkts = append(pkts, w.chunkPacket(pos.x, pos.z, p.ver))
			}
		}
		if pkts != nil {
			p.conn.sendBatch(append(pkts, p.ver.chunkBatchFinishedPacket(int32(len(pkts)-1))))
		}
	}
}

// updateShapesOnFaces derives again the shapes of the blocks next to the faces of a box.
// Only the columns of chunks next to a chunk with blocks are gone over, since a position with
// no chunk around it has nothing to derive; the order is the same as going over the whole box.
func (w *World) updateShapesOnFaces(x1, y1, z1, x2, y2, z2 int) {
	cx1, cx2, cz1, cz2 := floorDiv16(x1), floorDiv16(x2), floorDiv16(z1), floorDiv16(z2)
	cols := map[int32][]int32{} // chunk x -> chunk z of the columns to go over
	seen := map[chunkPos]bool{}
	mark := func(pos chunkPos) {
		for dx := int32(-1); dx <= 1; dx++ {
			for dz := int32(-1); dz <= 1; dz++ {
				c := chunkPos{pos.x + dx, pos.z + dz}
				if c.x < cx1 || c.x > cx2 || c.z < cz1 || c.z > cz2 || seen[c] {
					continue
				}
				seen[c] = true
				cols[c.x] = append(cols[c.x], c.z)
			}
		}
	}
	if area := (int64(cx2) - int64(cx1) + 3) * (int64(cz2) - int64(cz1) + 3); area > int64(len(w.chunks)) {
		for pos := range w.chunks {
			if pos.x >= cx1-1 && pos.x <= cx2+1 && pos.z >= cz1-1 && pos.z <= cz2+1 {
				mark(pos)
			}
		}
	} else {
		for cx := cx1 - 1; cx <= cx2+1; cx++ {
			for cz := cz1 - 1; cz <= cz2+1; cz++ {
				if w.chunks[chunkPos{cx, cz}] != nil {
					mark(chunkPos{cx, cz})
				}
			}
		}
	}
	xs := make([]int32, 0, len(cols))
	for cx, czs := range cols {
		xs = append(xs, cx)
		slices.Sort(czs)
	}
	slices.Sort(xs)
	for _, cx := range xs {
		for x := max(x1, int(cx)*16); x <= min(x2, int(cx)*16+15); x++ {
			for y := y1; y <= y2; y++ {
				onFace := x == x1 || x == x2 || y == y1 || y == y2
				for _, cz := range cols[cx] {
					lo, hi := max(z1, int(cz)*16), min(z2, int(cz)*16+15)
					for z := lo; z <= hi; z++ {
						if onFace || z == z1 || z == z2 {
							w.updateShapesAround(x, y, z)
						} else if z2 <= hi {
							z = z2 - 1 // skip to the far face
						} else {
							break
						}
					}
				}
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
	if c.solid[si] == 0 {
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
	if len(w.cache) == 0 || w.isClean && w.clean == pos {
		return
	}
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			delete(w.cache, chunkPos{pos.x + dx, pos.z + dz})
		}
	}
	w.clean, w.isClean = pos, true
}

// dropPackets drops the cached packets of a chunk (its light stays).
func (w *World) dropPackets(pos chunkPos) {
	if c := w.cache[pos]; c != nil {
		c.packet = [3][]byte{}
	}
}

// isSignBlock reports whether a block can hold a sign's text.
func isSignBlock(b BlockState) bool { return b.shapeFlags()&blockSign != 0 }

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
	w.viewersStale = true
	vd := int32(w.s.cfg.ViewDistance)
	pkts := make([][]byte, 0, (2*vd+1)*(2*vd+1)+2)
	pkts = append(pkts, v.chunkBatchStartPacket())
	for cz := p.chunkZ - vd; cz <= p.chunkZ+vd; cz++ {
		for cx := p.chunkX - vd; cx <= p.chunkX+vd; cx++ {
			pkts = append(pkts, w.chunkPacket(cx, cz, v))
		}
	}
	p.conn.sendBatch(append(pkts, v.chunkBatchFinishedPacket(int32(len(pkts)-1))))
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
	w.viewersStale = true
	v := p.ver
	p.conn.send(v.updateViewPositionPacket(cx, cz))
	pkts := [][]byte{v.chunkBatchStartPacket()}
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
	if len(pkts) > 1 {
		p.conn.sendBatch(append(pkts, v.chunkBatchFinishedPacket(int32(len(pkts)-1))))
	}
}

// blocksNear reports whether a chunk or one next to it has blocks: only then does it have
// light or packets worth keeping.
func (w *World) blocksNear(pos chunkPos) bool {
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			if w.chunks[chunkPos{pos.x + dx, pos.z + dz}] != nil {
				return true
			}
		}
	}
	return false
}

// cacheOf returns the cache of a chunk, or nil for a chunk with no blocks in or around it.
func (w *World) cacheOf(pos chunkPos) *chunkCache {
	c := w.cache[pos]
	if c == nil && w.blocksNear(pos) {
		c = &chunkCache{}
		w.cache[pos] = c
		w.isClean = false
	}
	return c
}

// chunkLightOf returns the (cached) light of a chunk, nil when it has none. The result must
// not be changed.
func (w *World) chunkLightOf(cx, cz int32) *chunkLight {
	c := w.cacheOf(chunkPos{cx, cz})
	if c == nil {
		return nil
	}
	if c.light == nil {
		c.light = w.light(cx, cz)
	}
	return c.light
}

// chunkPacket builds (or reuses) the Chunk Data packet with its light. The packet of a chunk
// with no blocks in or around it is built each time rather than kept.
func (w *World) chunkPacket(cx, cz int32, v *version) []byte {
	c := w.cacheOf(chunkPos{cx, cz})
	if c == nil {
		return w.buildChunkPacket(cx, cz, v, nil)
	}
	if c.packet[v.packetIndex] == nil {
		c.packet[v.packetIndex] = w.buildChunkPacket(cx, cz, v, w.chunkLightOf(cx, cz))
	}
	return c.packet[v.packetIndex]
}

// PrepareChunk works out the light and the packets of a chunk ahead of time, so that sending
// it later costs nothing; call it for the chunks of a map spread over a few ticks before the
// players arrive. Packets are made for the versions of the players online.
func (w *World) PrepareChunk(cx, cz int32) {
	if w.cacheOf(chunkPos{cx, cz}) == nil {
		return
	}
	var done [len(versions)]bool
	for _, p := range w.s.players {
		if i := p.ver.packetIndex; !done[i] {
			done[i] = true
			w.chunkPacket(cx, cz, p.ver)
		}
	}
	w.chunkLightOf(cx, cz)
}

// buildChunkPacket builds the Chunk Data packet of a chunk with the given light (nil for none).
func (w *World) buildChunkPacket(cx, cz int32, v *version, light *chunkLight) []byte {
	c := w.chunks[chunkPos{cx, cz}]
	return buildPacket(v.playID("minecraft:level_chunk_with_light"), func(b *writer) {
		b.i32(cx)
		b.i32(cz)
		b.varint(0) // no heightmaps
		writeChunkData(b, c, v)
		w.writeChunkBlockEntities(b, cx, cz, v)
		writeLight(b, v, light)
	})
}

// writeChunkData writes the size and the sections of a chunk (nil for one without blocks).
func writeChunkData(b *writer, c *chunk, v *version) {
	data := packetWriters.Get().(*writer)
	data.b = data.b[:0]
	emptyAt, emptyEnd := 0, 0 // the bytes of the first empty section, which the others copy
	for i := 0; i < sectionCount; i++ {
		var sec *section
		if c != nil {
			sec = c.sections[i]
		}
		switch {
		case sec != nil:
			writeSection(data, sec, int(c.solid[i]), v)
		case emptyEnd == 0:
			emptyAt = len(data.b)
			writeSection(data, nil, 0, v)
			emptyEnd = len(data.b)
		default:
			data.b = append(data.b, data.b[emptyAt:emptyEnd]...)
		}
	}
	b.varint(int32(len(data.b)))
	b.b = append(b.b, data.b...)
	putWriter(data)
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
