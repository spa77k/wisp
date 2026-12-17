package server

import (
	_ "embed"
	"encoding/binary"
	"strings"
)

// Shapes that vanilla works out from the neighbours (Block.updateShape): the connections of
// fences, panes and iron bars and walls, whether a fence gate sits in a wall, the shape of
// stairs and snowy dirt. The client draws these blocks only from their state, so SetBlock
// derives them for the block it sets and for the blocks beside it, the way vanilla does when
// a block is placed. A fence is then joined to the fence next to it in whatever order the
// two are set.

// blockshape.bin (tools/genshape) holds, for every block state in order, runs of a varint
// length and a varint of the shape flags below, taken from the vanilla server.
//
//go:embed blockshape.bin
var blockShapeBin []byte

const (
	// The face toward north, east, south and west is sturdy (a full face that supports).
	shapeSturdyNorth uint32 = 1 << iota
	shapeSturdyEast
	shapeSturdySouth
	shapeSturdyWest
	shapeException        // Block.isExceptionForConnection: leaves, barrier, pumpkins, melon, shulker boxes
	shapeFenceTag         // #fences
	shapeWoodenFenceTag   // #wooden_fences
	shapeFence            // FenceBlock
	shapeBars             // IronBarsBlock: panes and iron bars
	shapeWallTag          // #walls
	shapeWall             // WallBlock
	shapeGate             // FenceGateBlock
	shapeStairs           // StairBlock
	shapeSnowy            // SnowyBlock: grass, podzol, mycelium
	shapeSnowTag          // #snow
	shapeWallPostOverride // #wall_post_override
	// As the block above a wall, its bottom face covers the wall's post test shape, then the
	// tall side test shape toward north, east, south and west.
	shapeCoversPost
	shapeCoversTallNorth
	shapeCoversTallEast
	shapeCoversTallSouth
	shapeCoversTallWest

	// blockSign is not from blockshape.bin: the block can hold a sign's text.
	blockSign uint32 = 1 << 31
)

// shapeDerived marks the blocks whose state SetBlock derives from the neighbours.
const shapeDerived = shapeFence | shapeBars | shapeWall | shapeGate | shapeStairs | shapeSnowy

var blockShape = func() []uint32 {
	out := make([]uint32, 0, maxBlockState+1)
	b := blockShapeBin
	for len(b) > 0 {
		run, n := binary.Uvarint(b)
		if n <= 0 {
			panic("blockshape.bin is corrupt")
		}
		v, m := binary.Uvarint(b[n:])
		if m <= 0 {
			panic("blockshape.bin is corrupt")
		}
		b = b[n+m:]
		for range run {
			out = append(out, uint32(v))
		}
	}
	if len(out) != int(maxBlockState)+1 {
		panic("blockshape.bin does not match blocks.tsv")
	}
	for _, bi := range blocksByID {
		if strings.HasSuffix(bi.name, "_sign") {
			for st := bi.min; st <= bi.max; st++ {
				out[st] |= blockSign
			}
		}
	}
	return out
}()

func (b BlockState) shapeFlags() uint32 {
	if b < 0 || int(b) >= len(blockShape) {
		return 0
	}
	return blockShape[b]
}

// The horizontal sides, in the order of the flag bits: north, east, south, west. Turning
// clockwise adds one, the opposite side adds two.
var sideNames = [4]string{"north", "east", "south", "west"}

// sideOffsets are the x and z steps toward each side.
var sideOffsets = [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}

const (
	sideDown = 4
	sideUp   = 5
)

func sideIndex(name string) int {
	for i, n := range sideNames {
		if n == name {
			return i
		}
	}
	return -1
}

func opposite(side int) int { return (side + 2) % 4 }

// facingSide returns the side a block's facing property points to, or -1.
func facingSide(b BlockState) int {
	v, ok := b.Property("facing")
	if !ok {
		return -1
	}
	return sideIndex(v)
}

func withBool(b BlockState, name string, v bool) BlockState {
	s := "false"
	if v {
		s = "true"
	}
	out, _ := b.With(name, s)
	return out
}

// sturdyToward reports whether a neighbour's face toward the given side is sturdy.
func sturdyToward(f uint32, side int) bool { return f&(shapeSturdyNorth<<side) != 0 }

// gateJoins is FenceGateBlock.connectsToDirection: a gate joins on the sides across its facing.
func gateJoins(gate BlockState, side int) bool {
	f := facingSide(gate)
	return f >= 0 && f%2 != side%2
}

// deriveShape returns a block with the properties vanilla derives from the neighbours set
// from them. around holds the blocks to the north, east, south, west, below and above.
func deriveShape(b BlockState, around *[6]BlockState) BlockState {
	f := b.shapeFlags()
	switch {
	case f&shapeFence != 0:
		wooden := f&shapeWoodenFenceTag != 0
		for side := range 4 {
			n := around[side]
			nf := n.shapeFlags()
			toward := opposite(side)
			same := nf&shapeFenceTag != 0 && (nf&shapeWoodenFenceTag != 0) == wooden
			gate := nf&shapeGate != 0 && gateJoins(n, toward)
			joined := nf&shapeException == 0 && sturdyToward(nf, toward) || same || gate
			b = withBool(b, sideNames[side], joined)
		}
	case f&shapeBars != 0:
		for side := range 4 {
			nf := around[side].shapeFlags()
			joined := nf&shapeException == 0 && sturdyToward(nf, opposite(side)) || nf&shapeBars != 0 || nf&shapeWallTag != 0
			b = withBool(b, sideNames[side], joined)
		}
	case f&shapeWall != 0:
		b = deriveWall(b, around)
	case f&shapeGate != 0:
		inWall := false
		if facing := facingSide(b); facing >= 0 {
			left, right := (facing+1)%4, (facing+3)%4
			inWall = around[left].shapeFlags()&shapeWallTag != 0 || around[right].shapeFlags()&shapeWallTag != 0
		}
		b = withBool(b, "in_wall", inWall)
	case f&shapeStairs != 0:
		b, _ = b.With("shape", stairShape(b, around))
	case f&shapeSnowy != 0:
		b = withBool(b, "snowy", around[sideUp].shapeFlags()&shapeSnowTag != 0)
	}
	return b
}

// deriveWall is WallBlock's updateShape: the sides that join, low or tall by what is above,
// and whether the post shows.
func deriveWall(b BlockState, around *[6]BlockState) BlockState {
	above := around[sideUp]
	af := above.shapeFlags()
	var sides [4]string
	for side := range 4 {
		n := around[side]
		nf := n.shapeFlags()
		toward := opposite(side)
		gate := nf&shapeGate != 0 && gateJoins(n, toward)
		joined := nf&shapeWallTag != 0 || nf&shapeException == 0 && sturdyToward(nf, toward) || nf&shapeBars != 0 || gate
		switch {
		case !joined:
			sides[side] = "none"
		case af&(shapeCoversTallNorth<<side) != 0:
			sides[side] = "tall"
		default:
			sides[side] = "low"
		}
		b, _ = b.With(sideNames[side], sides[side])
	}
	return withBool(b, "up", wallPost(sides, above, af))
}

// wallPost is WallBlock.shouldRaisePost.
func wallPost(sides [4]string, above BlockState, af uint32) bool {
	if af&shapeWall != 0 {
		if up, _ := above.Property("up"); up == "true" {
			return true
		}
	}
	n, e, s, w := sides[0], sides[1], sides[2], sides[3]
	nNone, eNone, sNone, wNone := n == "none", e == "none", s == "none", w == "none"
	if nNone && sNone && wNone && eNone || nNone != sNone || wNone != eNone {
		return true
	}
	if n == "tall" && s == "tall" || e == "tall" && w == "tall" {
		return false
	}
	return af&shapeWallPostOverride != 0 || af&shapeCoversPost != 0
}

// stairShape is StairBlock.getStairsShape: a stair turns into a corner with a stair of the
// same half behind or in front of it that faces across it.
func stairShape(b BlockState, around *[6]BlockState) string {
	facing := facingSide(b)
	if facing < 0 {
		return "straight"
	}
	half, _ := b.Property("half")
	isStairs := func(s BlockState) bool { return s.shapeFlags()&shapeStairs != 0 }
	sameHalf := func(s BlockState) bool {
		h, _ := s.Property("half")
		return h == half
	}
	canTakeShape := func(side int) bool {
		n := around[side]
		return !isStairs(n) || facingSide(n) != facing || !sameHalf(n)
	}
	ccw := (facing + 3) % 4
	if behind := around[facing]; isStairs(behind) && sameHalf(behind) {
		bf := facingSide(behind)
		if bf >= 0 && bf%2 != facing%2 && canTakeShape(opposite(bf)) {
			if bf == ccw {
				return "outer_left"
			}
			return "outer_right"
		}
	}
	if front := around[opposite(facing)]; isStairs(front) && sameHalf(front) {
		ff := facingSide(front)
		if ff >= 0 && ff%2 != facing%2 && canTakeShape(ff) {
			if ff == ccw {
				return "inner_left"
			}
			return "inner_right"
		}
	}
	return "straight"
}

// around returns the blocks next to a position: north, east, south, west, below, above.
func (w *World) around(x, y, z int) *[6]BlockState {
	var a [6]BlockState
	for side, d := range sideOffsets {
		a[side] = w.Block(x+d[0], y, z+d[1])
	}
	a[sideDown] = w.Block(x, y-1, z)
	a[sideUp] = w.Block(x, y+1, z)
	return &a
}

// maxShapeUpdates bounds a chain of shape updates, as vanilla's update depth does.
const maxShapeUpdates = 512

// updateShapesAround derives again the shapes of the blocks next to a changed block, and
// next to those that change in turn.
func (w *World) updateShapesAround(x, y, z int) {
	if w.derivedBlocks == 0 || !w.derivedNear(x, y, z) {
		return
	}
	queue := []blockPos{{x, y, z}}
	for updates := 0; len(queue) > 0 && updates < maxShapeUpdates; {
		p := queue[0]
		queue = queue[1:]
		for _, n := range [6]blockPos{
			{p.x, p.y, p.z - 1}, {p.x + 1, p.y, p.z}, {p.x, p.y, p.z + 1},
			{p.x - 1, p.y, p.z}, {p.x, p.y - 1, p.z}, {p.x, p.y + 1, p.z},
		} {
			old := w.Block(n.x, n.y, n.z)
			if old.shapeFlags()&shapeDerived == 0 {
				continue
			}
			b := deriveShape(old, w.around(n.x, n.y, n.z))
			if b == old {
				continue
			}
			w.place(n.x, n.y, n.z, b)
			queue = append(queue, n)
			updates++
		}
	}
}

// derivedNear reports whether the section of a position, or a section it touches, holds a
// block whose shape is derived.
func (w *World) derivedNear(x, y, z int) bool {
	check := func(x, y, z int) bool {
		if y < worldMinY || y >= worldMinY+worldHeight {
			return false
		}
		c := w.chunks[chunkPos{floorDiv16(x), floorDiv16(z)}]
		return c != nil && c.derived[(y-worldMinY)>>4] > 0
	}
	if check(x, y, z) {
		return true
	}
	if x&15 != 0 && x&15 != 15 && z&15 != 0 && z&15 != 15 && y&15 != 0 && y&15 != 15 {
		return false
	}
	switch x & 15 {
	case 0:
		if check(x-1, y, z) {
			return true
		}
	case 15:
		if check(x+1, y, z) {
			return true
		}
	}
	switch z & 15 {
	case 0:
		if check(x, y, z-1) {
			return true
		}
	case 15:
		if check(x, y, z+1) {
			return true
		}
	}
	switch y & 15 {
	case 0:
		return check(x, y-1, z)
	case 15:
		return check(x, y+1, z)
	}
	return false
}
