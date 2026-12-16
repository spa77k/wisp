// GenShape writes server/blockshape.bin from a vanilla server jar: for every block state id, in
// order, the facts the server needs to work out the shapes that vanilla's updateShape derives
// from the neighbours (fence, pane, wall, fence gate and stair connections and snowy dirt). The
// file is a list of runs: a varint run length, then a varint of the flags (see server/shape.go).
//
// With a second argument it also writes test cases to that gzip file: vanilla's own
// Block.updateFromNeighbourShapes on random neighbourhoods, one per line as
// "centre north east south west down up result" state ids.
//
// Usage, in the directory the 26.4 server jar (the bundler) was unpacked to:
//
//	java -cp "META-INF/versions/26.4/server-26.4.jar:$(find META-INF/libraries -name '*.jar' | tr '\n' :)" <repo>/tools/genshape/GenShape.java <repo>/server/blockshape.bin [<repo>/server/testdata/shapes.txt.gz]
import java.io.ByteArrayOutputStream;
import java.io.OutputStreamWriter;
import java.io.Writer;
import java.lang.reflect.Field;
import java.lang.reflect.Proxy;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Random;
import java.util.zip.GZIPOutputStream;

import net.minecraft.SharedConstants;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Direction;
import net.minecraft.core.MappedRegistry;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.core.registries.Registries;
import net.minecraft.server.Bootstrap;
import net.minecraft.server.packs.PackType;
import net.minecraft.server.packs.repository.ServerPacksSource;
import net.minecraft.server.packs.resources.MultiPackResourceManager;
import net.minecraft.tags.BlockTags;
import net.minecraft.tags.TagLoader;
import net.minecraft.util.RandomSource;
import net.minecraft.world.level.EmptyBlockGetter;
import net.minecraft.world.level.LevelAccessor;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.Blocks;
import net.minecraft.world.level.block.FenceBlock;
import net.minecraft.world.level.block.FenceGateBlock;
import net.minecraft.world.level.block.IronBarsBlock;
import net.minecraft.world.level.block.SnowyBlock;
import net.minecraft.world.level.block.StairBlock;
import net.minecraft.world.level.block.WallBlock;
import net.minecraft.world.level.block.state.BlockState;
import net.minecraft.world.phys.shapes.BooleanOp;
import net.minecraft.world.phys.shapes.Shapes;
import net.minecraft.world.phys.shapes.VoxelShape;

public class GenShape {
    // The horizontal directions in the order of the flag bits: north, east, south, west.
    static final Direction[] SIDES = {Direction.NORTH, Direction.EAST, Direction.SOUTH, Direction.WEST};

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        bindBlockTags();

        Field postField = WallBlock.class.getDeclaredField("TEST_SHAPE_POST");
        postField.setAccessible(true);
        VoxelShape post = (VoxelShape) postField.get(null);
        Field sidesField = WallBlock.class.getDeclaredField("TEST_SHAPES_WALL");
        sidesField.setAccessible(true);
        @SuppressWarnings("unchecked")
        Map<Direction, VoxelShape> wallSides = (Map<Direction, VoxelShape>) sidesField.get(null);

        int n = Block.BLOCK_STATE_REGISTRY.size();
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        int run = 0;
        long last = -1;
        for (int id = 0; id < n; id++) {
            long v = flags(Block.BLOCK_STATE_REGISTRY.byId(id), post, wallSides);
            if (v != last && run > 0) {
                varint(out, run);
                varint(out, last);
                run = 0;
            }
            last = v;
            run++;
        }
        varint(out, run);
        varint(out, last);
        Files.write(Path.of(args[0]), out.toByteArray());
        System.out.println(n + " states, " + out.size() + " bytes");

        if (args.length > 1) {
            writeCases(Path.of(args[1]), n);
        }
    }

    // bindBlockTags loads the block tags of the vanilla data pack, which a bootstrap alone leaves
    // unbound.
    @SuppressWarnings({"unchecked", "rawtypes"})
    static void bindBlockTags() {
        var rm = new MultiPackResourceManager(PackType.SERVER_DATA, List.of(ServerPacksSource.createVanillaPackSource().fullResources()));
        @SuppressWarnings({"unchecked", "rawtypes"})
        Map tags = TagLoader.loadTagsForRegistry(rm, Registries.BLOCK, (TagLoader.ElementLookup) TagLoader.ElementLookup.fromFrozenRegistry(BuiltInRegistries.BLOCK));
        ((MappedRegistry) (Object) BuiltInRegistries.BLOCK).prepareTagReload(new TagLoader.LoadResult(Registries.BLOCK, tags)).apply();
        if (!Blocks.OAK_FENCE.defaultBlockState().is(BlockTags.WOODEN_FENCES)) {
            throw new IllegalStateException("block tags did not bind");
        }
    }

    static long flags(BlockState s, VoxelShape post, Map<Direction, VoxelShape> wallSides) {
        var level = EmptyBlockGetter.INSTANCE;
        long v = 0;
        for (int i = 0; i < 4; i++) {
            if (s.isFaceSturdy(level, BlockPos.ZERO, SIDES[i])) {
                v |= 1L << i;
            }
        }
        Block b = s.getBlock();
        if (Block.isExceptionForConnection(s)) v |= 1L << 4;
        if (s.is(BlockTags.FENCES)) v |= 1L << 5;
        if (s.is(BlockTags.WOODEN_FENCES)) v |= 1L << 6;
        if (b instanceof FenceBlock) v |= 1L << 7;
        if (b instanceof IronBarsBlock) v |= 1L << 8;
        if (s.is(BlockTags.WALLS)) v |= 1L << 9;
        if (b instanceof WallBlock) v |= 1L << 10;
        if (b instanceof FenceGateBlock) v |= 1L << 11;
        if (b instanceof StairBlock) v |= 1L << 12;
        if (b instanceof SnowyBlock) v |= 1L << 13;
        if (s.is(BlockTags.SNOW)) v |= 1L << 14;
        if (s.is(BlockTags.WALL_POST_OVERRIDE)) v |= 1L << 15;
        // As the block above a wall: which of the wall's test shapes its bottom face covers.
        VoxelShape above = s.is(BlockTags.WALL_SIDE_SHAPE_OVERRIDE)
            ? s.getShape(level, BlockPos.ZERO)
            : s.getCollisionShape(level, BlockPos.ZERO);
        VoxelShape face = above.getFaceShape(Direction.DOWN);
        if (covered(face, post)) v |= 1L << 16;
        for (int i = 0; i < 4; i++) {
            if (covered(face, wallSides.get(SIDES[i]))) {
                v |= 1L << (17 + i);
            }
        }
        return v;
    }

    static boolean covered(VoxelShape face, VoxelShape test) {
        return !Shapes.joinIsNotEmpty(test, face, BooleanOp.ONLY_FIRST);
    }

    // writeCases runs vanilla's own shape update on random neighbourhoods.
    static void writeCases(Path path, int n) throws Exception {
        List<BlockState> centres = new ArrayList<>();
        List<BlockState> interesting = new ArrayList<>();
        for (int id = 0; id < n; id++) {
            BlockState s = Block.BLOCK_STATE_REGISTRY.byId(id);
            Block b = s.getBlock();
            boolean shaped = b instanceof FenceBlock || b instanceof IronBarsBlock || b instanceof WallBlock
                || b instanceof FenceGateBlock || b instanceof StairBlock || b instanceof SnowyBlock;
            if (shaped) {
                centres.add(s);
            }
            if (shaped || s.is(BlockTags.SNOW) || s.is(BlockTags.WALLS) || s.is(BlockTags.FENCES)
                || s.is(BlockTags.WALL_POST_OVERRIDE) || s.is(BlockTags.WALL_SIDE_SHAPE_OVERRIDE)
                || Block.isExceptionForConnection(s)) {
                interesting.add(s);
            }
        }
        Random rnd = new Random(77);
        Direction[] order = {Direction.NORTH, Direction.EAST, Direction.SOUTH, Direction.WEST, Direction.DOWN, Direction.UP};
        try (Writer w = new OutputStreamWriter(new GZIPOutputStream(Files.newOutputStream(path)), StandardCharsets.US_ASCII)) {
            for (int c = 0; c < 40000; c++) {
                BlockState centre = centres.get(rnd.nextInt(centres.size()));
                Map<BlockPos, BlockState> around = new HashMap<>();
                StringBuilder line = new StringBuilder().append(Block.getId(centre));
                for (Direction d : order) {
                    BlockState s;
                    int pick = rnd.nextInt(10);
                    if (pick < 2) {
                        s = Blocks.AIR.defaultBlockState();
                    } else if (pick < 7) {
                        s = interesting.get(rnd.nextInt(interesting.size()));
                    } else {
                        s = Block.BLOCK_STATE_REGISTRY.byId(rnd.nextInt(n));
                    }
                    around.put(BlockPos.ZERO.relative(d), s);
                    line.append(' ').append(Block.getId(s));
                }
                BlockState result = Block.updateFromNeighbourShapes(centre, level(around), BlockPos.ZERO);
                line.append(' ').append(Block.getId(result)).append('\n');
                w.write(line.toString());
            }
        }
        System.out.println("40000 cases");
    }

    // level is a world holding only the given blocks; everything else is air.
    static LevelAccessor level(Map<BlockPos, BlockState> blocks) {
        RandomSource random = RandomSource.create(1);
        return (LevelAccessor) Proxy.newProxyInstance(GenShape.class.getClassLoader(), new Class<?>[]{LevelAccessor.class}, (proxy, m, a) -> {
            switch (m.getName()) {
                case "getBlockState":
                    return blocks.getOrDefault((BlockPos) a[0], Blocks.AIR.defaultBlockState());
                case "getFluidState":
                    return blocks.getOrDefault((BlockPos) a[0], Blocks.AIR.defaultBlockState()).getFluidState();
                case "getRandom":
                    return random;
                case "scheduleTick":
                case "getBlockEntity":
                    return null;
                case "hashCode":
                    return 0;
                case "equals":
                    return proxy == a[0];
                case "toString":
                    return "level";
            }
            Class<?> r = m.getReturnType();
            if (r == boolean.class) return false;
            if (r == int.class) return 0;
            if (r == long.class) return 0L;
            if (r == float.class) return 0f;
            if (r == double.class) return 0d;
            throw new UnsupportedOperationException(m.toString());
        });
    }

    static void varint(ByteArrayOutputStream out, long v) {
        while ((v & ~0x7fL) != 0) {
            out.write((int) (v & 0x7f | 0x80));
            v >>>= 7;
        }
        out.write((int) v);
    }
}
