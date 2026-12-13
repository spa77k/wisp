// GenLight writes server/blocklight.bin from a vanilla server jar: for every block state id, in
// order, the light it gives off and how much it dims light passing through it. The file is a list
// of runs: a varint run length, then one byte (emission << 4 | dampening).
//
// Usage, in the directory the 26.4 server jar (the bundler) was unpacked to:
//
//	java -cp "META-INF/versions/26.4/server-26.4.jar:$(find META-INF/libraries -name '*.jar' | tr '\n' :)" <repo>/tools/genlight/GenLight.java <repo>/server/blocklight.bin
import java.io.ByteArrayOutputStream;
import java.nio.file.Files;
import java.nio.file.Path;

import net.minecraft.SharedConstants;
import net.minecraft.server.Bootstrap;
import net.minecraft.world.level.block.Block;

public class GenLight {
    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        int n = Block.BLOCK_STATE_REGISTRY.size();
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        int run = 0, last = -1;
        for (int id = 0; id < n; id++) {
            var s = Block.BLOCK_STATE_REGISTRY.byId(id);
            int v = s.getLightEmission() << 4 | s.getLightDampening();
            if (v != last && run > 0) {
                write(out, run, last);
                run = 0;
            }
            last = v;
            run++;
        }
        write(out, run, last);
        Files.write(Path.of(args[0]), out.toByteArray());
        System.out.println(n + " states, " + out.size() + " bytes");
    }

    static void write(ByteArrayOutputStream out, int run, int v) {
        while ((run & ~0x7f) != 0) {
            out.write(run & 0x7f | 0x80);
            run >>>= 7;
        }
        out.write(run);
        out.write(v);
    }
}
