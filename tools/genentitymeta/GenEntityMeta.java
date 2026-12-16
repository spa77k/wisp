// Generates server/entitymeta_gen.go from the vanilla server jars: the protocol index and
// serializer id of every synced entity data item, for each supported version.
//
// Indices are not constants in the class files. SynchedEntityData.defineId asks
// ClassTreeIdRegistry for the next id in that class's superclass chain, in the order the
// static initialiser calls it. Serializer ids are the order of
// EntityDataSerializers.registerSerializer. This tool reads those two orders from the
// bytecode (the jars are not obfuscated).
//
// The jars under refs-dir are the bundler jars (net.minecraft.bundler.Main). The Minecraft
// classes live in the inner jar named by META-INF/versions.list.
//
// Regenerate from the wisp repository root (Java 25 or newer):
//
//	javac --release 25 -d /tmp/genentitymeta tools/genentitymeta/GenEntityMeta.java
//	java -cp /tmp/genentitymeta GenEntityMeta [refs-dir] [out-dir]
//	gofmt -w server/entitymeta_gen.go
//
// refs-dir contains vanilla-26.2, vanilla-26.3 and vanilla-26.4, each with a server.jar.
// It defaults to ../.ref (the directory next to this repository). out-dir defaults to server.

import java.io.IOException;
import java.io.InputStream;
import java.io.UncheckedIOException;
import java.lang.classfile.Attributes;
import java.lang.classfile.ClassFile;
import java.lang.classfile.ClassModel;
import java.lang.classfile.CodeElement;
import java.lang.classfile.CodeModel;
import java.lang.classfile.FieldModel;
import java.lang.classfile.MethodModel;
import java.lang.classfile.attribute.SignatureAttribute;
import java.lang.classfile.constantpool.ClassEntry;
import java.lang.classfile.instruction.ConstantInstruction;
import java.lang.classfile.instruction.FieldInstruction;
import java.lang.classfile.instruction.InvokeInstruction;
import java.lang.constant.ClassDesc;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;

public class GenEntityMeta {
    static final String[] VERSIONS = {"26.2", "26.3", "26.4"};
    static final String DEFINE_OWNER = "net/minecraft/network/syncher/SynchedEntityData";
    static final String SERIALIZERS = "net/minecraft/network/syncher/EntityDataSerializers";
    static final Pattern ENTITY_TYPE = Pattern.compile("Lnet/minecraft/world/entity/EntityType<L([^;]+);>;");

    // Serializer field names the server writes, and the Go constants that hold their ids.
    // The ids are the same on every supported version; the generator refuses to emit the
    // constants when a version disagrees.
    static final String[][] CONSTS = {
        {"metaByte", "BYTE"},
        {"metaVarInt", "INT"},
        {"metaFloat", "FLOAT"},
        {"metaComponent", "COMPONENT"},
        {"metaOptComponent", "OPTIONAL_COMPONENT"},
        {"metaItemStack", "ITEM_STACK"},
        {"metaBoolean", "BOOLEAN"},
        {"metaBlockState", "BLOCK_STATE"},
        {"metaPose", "POSE"},
        {"metaVector3", "VECTOR3"},
    };

    record FieldDef(String name, int index, int type) {}

    record VersionData(
        List<String> serializers,
        Map<String, List<FieldDef>> fields,
        Map<String, String> parent,
        Map<String, String> owner
    ) {}

    public static void main(String[] args) throws IOException {
        Path refs = Path.of(args.length > 0 ? args[0] : "../.ref");
        Path outDir = Path.of(args.length > 1 ? args[1] : "server");
        List<VersionData> versions = new ArrayList<>();
        for (String version : VERSIONS) {
            Path jar = refs.resolve("vanilla-" + version).resolve("server.jar");
            if (!Files.isRegularFile(jar)) {
                throw new IllegalStateException("missing " + jar);
            }
            versions.add(readVersion(jar));
            System.out.println(version + ": " + versions.get(versions.size() - 1).owner.size() + " entity types, "
                + versions.get(versions.size() - 1).serializers.size() + " serializers");
        }
        int[] constIds = constIds(versions);
        String go = emit(versions, constIds);
        Path out = outDir.resolve("entitymeta_gen.go");
        Files.writeString(out, go);
        System.out.println("wrote " + out);
        printWatched(versions);
    }

    static VersionData readVersion(Path bundler) throws IOException {
        Path inner = extractInner(bundler);
        try (ZipFile zip = new ZipFile(inner.toFile())) {
            Map<String, byte[]> classes = new HashMap<>();
            zip.stream().forEach(e -> {
                if (!e.getName().endsWith(".class")) {
                    return;
                }
                try {
                    classes.put(e.getName().substring(0, e.getName().length() - 6), readEntry(zip, e));
                } catch (IOException ex) {
                    throw new UncheckedIOException(ex);
                }
            });
            ClassFile cf = ClassFile.of();
            List<String> serializers = serializers(cf.parse(classes.get(SERIALIZERS)));
            Map<String, String> supers = new HashMap<>();
            Map<String, List<Call>> calls = new HashMap<>();
            for (var en : classes.entrySet()) {
                if (!contains(en.getValue(), "defineId")) {
                    continue;
                }
                ClassModel model = cf.parse(en.getValue());
                List<Call> found = defineCalls(cf, classes, model);
                if (!found.isEmpty()) {
                    calls.put(binary(model.thisClass()), found);
                }
            }
            for (String cls : new ArrayList<>(calls.keySet())) {
                rememberSupers(cf, classes, supers, cls);
            }
            Map<String, String> ids = entityIds(cf.parse(classes.get("net/minecraft/world/entity/EntityTypeIds")));
            Map<String, String> owners = new TreeMap<>();
            ClassModel types = cf.parse(classes.get("net/minecraft/world/entity/EntityTypes"));
            for (FieldModel field : types.fields()) {
                String sig = field.findAttribute(Attributes.signature())
                    .map(SignatureAttribute::signature)
                    .map(s -> s.stringValue())
                    .orElse("");
                Matcher m = ENTITY_TYPE.matcher(sig);
                if (!m.matches()) {
                    continue;
                }
                String id = ids.get(field.fieldName().stringValue());
                if (id == null) {
                    throw new IllegalStateException("no entity id for EntityTypes." + field.fieldName().stringValue());
                }
                String cls = m.group(1).replace('/', '.');
                owners.put(id, cls);
                rememberSupers(cf, classes, supers, cls);
            }
            Map<String, List<FieldDef>> fields = assign(supers, calls, serializers);
            Map<String, String> parent = parents(supers, fields, owners);
            return new VersionData(serializers, fields, parent, owners);
        } finally {
            Files.deleteIfExists(inner);
        }
    }

    static Path extractInner(Path bundler) throws IOException {
        try (ZipFile zip = new ZipFile(bundler.toFile())) {
            String list = new String(readEntry(zip, zip.getEntry("META-INF/versions.list")), StandardCharsets.UTF_8).trim();
            String[] cols = list.split("\t");
            if (cols.length != 3) {
                throw new IllegalStateException("bad versions.list in " + bundler);
            }
            ZipEntry inner = zip.getEntry("META-INF/versions/" + cols[2]);
            if (inner == null) {
                throw new IllegalStateException("inner jar META-INF/versions/" + cols[2] + " missing");
            }
            Path tmp = Files.createTempFile("vanilla-", ".jar");
            try (InputStream in = zip.getInputStream(inner)) {
                Files.copy(in, tmp, java.nio.file.StandardCopyOption.REPLACE_EXISTING);
            }
            return tmp;
        }
    }

    static byte[] readEntry(ZipFile zip, ZipEntry entry) throws IOException {
        try (InputStream in = zip.getInputStream(entry)) {
            return in.readAllBytes();
        }
    }

    static boolean contains(byte[] data, String utf8) {
        byte[] needle = utf8.getBytes(StandardCharsets.UTF_8);
        outer:
        for (int i = 0; i + needle.length <= data.length; i++) {
            for (int j = 0; j < needle.length; j++) {
                if (data[i + j] != needle[j]) {
                    continue outer;
                }
            }
            return true;
        }
        return false;
    }

    static List<String> serializers(ClassModel model) {
        List<String> out = new ArrayList<>();
        String pending = null;
        for (var ins : instructions(clinit(model))) {
            if (ins instanceof FieldInstruction f && f.opcode() == java.lang.classfile.Opcode.GETSTATIC
                && f.owner().asInternalName().equals(SERIALIZERS)) {
                pending = f.name().stringValue();
                continue;
            }
            if (ins instanceof InvokeInstruction inv && inv.opcode() == java.lang.classfile.Opcode.INVOKESTATIC
                && inv.name().equalsString("registerSerializer")
                && inv.owner().asInternalName().equals(SERIALIZERS)) {
                if (pending == null) {
                    throw new IllegalStateException("registerSerializer without a serializer field");
                }
                out.add(pending);
                pending = null;
                continue;
            }
            pending = null;
        }
        if (out.isEmpty()) {
            throw new IllegalStateException("no serializers registered");
        }
        return out;
    }

    record Call(String target, String serializer, String fieldOwner, String field) {}

    static List<Call> defineCalls(ClassFile cf, Map<String, byte[]> classes, ClassModel model) {
        List<java.lang.classfile.Instruction> insns = expand(cf, classes, model, clinit(model), new HashSet<>());
        List<Call> out = new ArrayList<>();
        String pendingClass = null;
        String pendingSer = null;
        String accClass = null;
        String accSer = null;
        for (var ins : insns) {
            if (ins instanceof ConstantInstruction c && c.constantValue() instanceof ClassDesc cd) {
                if (accClass != null || pendingSer != null) {
                    throw interrupted(model, ins);
                }
                pendingClass = binary(cd);
                continue;
            }
            if (ins instanceof FieldInstruction f && f.opcode() == java.lang.classfile.Opcode.GETSTATIC
                && f.owner().asInternalName().equals(SERIALIZERS)) {
                if (pendingClass == null || accClass != null) {
                    throw interrupted(model, ins);
                }
                pendingSer = f.name().stringValue();
                continue;
            }
            if (isDefineId(ins)) {
                if (pendingClass == null || pendingSer == null) {
                    throw interrupted(model, ins);
                }
                accClass = pendingClass;
                accSer = pendingSer;
                pendingClass = null;
                pendingSer = null;
                continue;
            }
            if (ins instanceof FieldInstruction f && f.opcode() == java.lang.classfile.Opcode.PUTSTATIC && accClass != null) {
                out.add(new Call(accClass, accSer, binary(f.owner()), f.name().stringValue()));
                accClass = null;
                accSer = null;
                continue;
            }
            if (pendingClass != null || pendingSer != null || accClass != null) {
                throw interrupted(model, ins);
            }
        }
        if (accClass != null || pendingClass != null) {
            throw new IllegalStateException(binary(model.thisClass()) + ": defineId sequence did not finish");
        }
        return out;
    }

    static IllegalStateException interrupted(ClassModel model, java.lang.classfile.Instruction ins) {
        return new IllegalStateException(binary(model.thisClass()) + ": unexpected " + ins.opcode() + " inside defineId");
    }

    static boolean isDefineId(java.lang.classfile.Instruction ins) {
        return ins instanceof InvokeInstruction inv
            && inv.opcode() == java.lang.classfile.Opcode.INVOKESTATIC
            && inv.owner().asInternalName().equals(DEFINE_OWNER)
            && inv.name().equalsString("defineId");
    }

    // Static helpers that themselves call defineId are inlined. Vanilla writes the calls in
    // <clinit>, but a helper would still run while the class initialises.
    static List<java.lang.classfile.Instruction> expand(ClassFile cf, Map<String, byte[]> classes, ClassModel model, MethodModel method, Set<String> stack) {
        String key = binary(model.thisClass()) + "." + method.methodName().stringValue() + method.methodType().stringValue();
        if (!stack.add(key)) {
            throw new IllegalStateException("recursive defineId helper " + key);
        }
        List<java.lang.classfile.Instruction> out = new ArrayList<>();
        CodeModel code = method.code().orElseThrow(() -> new IllegalStateException(key + " has no code"));
        for (CodeElement el : code) {
            if (!(el instanceof java.lang.classfile.Instruction ins)) {
                continue;
            }
            if (ins instanceof InvokeInstruction inv && inv.opcode() == java.lang.classfile.Opcode.INVOKESTATIC && !isDefineId(ins)) {
                MethodModel helper = helperWithDefineId(cf, classes, inv);
                if (helper != null) {
                    ClassModel owner = cf.parse(classes.get(inv.owner().asInternalName()));
                    out.addAll(expand(cf, classes, owner, helper, stack));
                    continue;
                }
            }
            out.add(ins);
        }
        stack.remove(key);
        return out;
    }

    static MethodModel helperWithDefineId(ClassFile cf, Map<String, byte[]> classes, InvokeInstruction inv) {
        return helperWithDefineId(cf, classes, inv, new HashSet<>());
    }

    static MethodModel helperWithDefineId(ClassFile cf, Map<String, byte[]> classes, InvokeInstruction inv, Set<String> visiting) {
        String key = inv.owner().asInternalName() + "." + inv.name().stringValue() + inv.type().stringValue();
        if (!visiting.add(key)) {
            return null;
        }
        byte[] bytes = classes.get(inv.owner().asInternalName());
        if (bytes == null || !contains(bytes, "defineId")) {
            return null;
        }
        ClassModel owner = cf.parse(bytes);
        for (MethodModel m : owner.methods()) {
            if (!m.methodName().equalsString(inv.name().stringValue()) || !m.methodType().equalsString(inv.type().stringValue())) {
                continue;
            }
            if (m.code().isEmpty()) {
                return null;
            }
            for (CodeElement el : m.code().get()) {
                if (el instanceof java.lang.classfile.Instruction ins && isDefineId(ins)) {
                    return m;
                }
                if (el instanceof InvokeInstruction nested && nested.opcode() == java.lang.classfile.Opcode.INVOKESTATIC
                    && !isDefineId(nested) && helperWithDefineId(cf, classes, nested, visiting) != null) {
                    return m;
                }
            }
            return null;
        }
        return null;
    }

    static MethodModel clinit(ClassModel model) {
        for (MethodModel m : model.methods()) {
            if (m.methodName().equalsString("<clinit>")) {
                return m;
            }
        }
        throw new IllegalStateException(binary(model.thisClass()) + " has no <clinit>");
    }

    static List<java.lang.classfile.Instruction> instructions(MethodModel method) {
        List<java.lang.classfile.Instruction> out = new ArrayList<>();
        for (CodeElement el : method.code().orElseThrow()) {
            if (el instanceof java.lang.classfile.Instruction ins) {
                out.add(ins);
            }
        }
        return out;
    }

    static void rememberSupers(ClassFile cf, Map<String, byte[]> classes, Map<String, String> supers, String binary) {
        String cur = binary;
        while (cur != null && !cur.equals("java.lang.Object") && !supers.containsKey(cur)) {
            String internal = cur.replace('.', '/');
            byte[] bytes = classes.get(internal);
            if (bytes == null) {
                throw new IllegalStateException("missing class " + cur);
            }
            ClassModel model = cf.parse(bytes);
            String parent = model.superclass().map(GenEntityMeta::binary).orElse("java.lang.Object");
            supers.put(cur, parent);
            cur = parent;
        }
    }

    static Map<String, String> entityIds(ClassModel model) {
        Map<String, String> out = new HashMap<>();
        String pending = null;
        for (var ins : instructions(clinit(model))) {
            if (ins instanceof ConstantInstruction c && c.constantValue() instanceof String s) {
                pending = s;
                continue;
            }
            if (ins instanceof FieldInstruction f && f.opcode() == java.lang.classfile.Opcode.PUTSTATIC && pending != null) {
                out.put(f.name().stringValue(), pending);
                pending = null;
                continue;
            }
            if (!(ins instanceof InvokeInstruction)) {
                pending = null;
            }
        }
        return out;
    }

    static int define(Map<String, Integer> last, Map<String, String> supers, String cls) {
        int prev = lastId(last, supers, cls);
        int id = prev < 0 ? 0 : prev + 1;
        last.put(cls, id);
        return id;
    }

    static int lastId(Map<String, Integer> last, Map<String, String> supers, String cls) {
        Integer own = last.get(cls);
        if (own != null) {
            return own;
        }
        String p = supers.get(cls);
        while (p != null && !p.equals("java.lang.Object")) {
            Integer id = last.get(p);
            if (id != null) {
                return id;
            }
            p = supers.get(p);
        }
        return -1;
    }

    static void addTopo(String cls, Map<String, String> supers, Map<String, List<Call>> calls, Set<String> seen, List<String> order) {
        if (!seen.add(cls)) {
            return;
        }
        String parent = supers.get(cls);
        while (parent != null && !parent.equals("java.lang.Object")) {
            if (calls.containsKey(parent)) {
                addTopo(parent, supers, calls, seen, order);
                break;
            }
            parent = supers.get(parent);
        }
        order.add(cls);
    }

    // Filled in readVersion after serializers are known. assignIds above is replaced by this.
    static Map<String, List<FieldDef>> assign(Map<String, String> supers, Map<String, List<Call>> calls, List<String> serializers) {
        Map<String, Integer> ser = new HashMap<>();
        for (int i = 0; i < serializers.size(); i++) {
            ser.put(serializers.get(i), i);
        }
        Map<String, Integer> last = new HashMap<>();
        List<String> order = new ArrayList<>();
        Set<String> seen = new HashSet<>();
        for (String cls : new TreeSet<>(calls.keySet())) {
            addTopo(cls, supers, calls, seen, order);
        }
        Map<String, List<FieldDef>> fields = new HashMap<>();
        for (String cls : order) {
            for (Call call : calls.get(cls)) {
                Integer type = ser.get(call.serializer);
                if (type == null) {
                    throw new IllegalStateException("unknown serializer " + call.serializer + " for " + call.field);
                }
                int id = define(last, supers, call.target);
                fields.computeIfAbsent(call.fieldOwner, k -> new ArrayList<>())
                    .add(new FieldDef(call.field, id, type));
            }
        }
        for (var en : fields.entrySet()) {
            Set<Integer> ids = new HashSet<>();
            for (FieldDef f : en.getValue()) {
                if (!ids.add(f.index)) {
                    throw new IllegalStateException(en.getKey() + " assigned index " + f.index + " twice");
                }
            }
        }
        return fields;
    }

    static Map<String, String> parents(Map<String, String> supers, Map<String, List<FieldDef>> fields, Map<String, String> owners) {
        Set<String> emit = new TreeSet<>(fields.keySet());
        emit.addAll(owners.values());
        Map<String, String> parent = new TreeMap<>();
        for (String cls : emit) {
            parent.put(cls, parentWithFields(supers, fields, cls));
        }
        // Every entity type's flattened indices are 0..n-1. A hole means the hierarchy walk
        // disgreed with ClassTreeIdRegistry.
        for (var en : owners.entrySet()) {
            Set<Integer> got = new TreeSet<>();
            String cls = en.getValue();
            while (cls != null && !cls.isEmpty()) {
                for (FieldDef f : fields.getOrDefault(cls, List.of())) {
                    got.add(f.index);
                }
                cls = parent.getOrDefault(cls, "");
            }
            for (int i = 0; i < got.size(); i++) {
                if (!got.contains(i)) {
                    throw new IllegalStateException(en.getKey() + " is missing metadata index " + i);
                }
            }
        }
        return parent;
    }

    static String parentWithFields(Map<String, String> supers, Map<String, List<FieldDef>> fields, String cls) {
        String p = supers.get(cls);
        while (p != null && !p.equals("java.lang.Object")) {
            if (fields.containsKey(p)) {
                return p;
            }
            p = supers.get(p);
        }
        return "";
    }

    static String binary(ClassEntry entry) {
        return entry.asInternalName().replace('/', '.');
    }

    static String binary(ClassDesc desc) {
        String d = desc.descriptorString();
        if (!d.startsWith("L") || !d.endsWith(";")) {
            throw new IllegalStateException("not a class: " + d);
        }
        return d.substring(1, d.length() - 1).replace('/', '.');
    }

    static int[] constIds(List<VersionData> versions) {
        int[] ids = new int[CONSTS.length];
        for (int c = 0; c < CONSTS.length; c++) {
            int id = versions.get(0).serializers.indexOf(CONSTS[c][1]);
            if (id < 0) {
                throw new IllegalStateException("serializer " + CONSTS[c][1] + " is not registered");
            }
            for (VersionData v : versions) {
                if (v.serializers.indexOf(CONSTS[c][1]) != id) {
                    throw new IllegalStateException(CONSTS[c][1] + " id differs between versions");
                }
            }
            ids[c] = id;
        }
        return ids;
    }

    static String emit(List<VersionData> versions, int[] constIds) {
        // assign() is the real id pass. readVersion currently calls the throwing assignIds.
        // Re-read is not possible here. readVersion must call assign. This method only formats.
        StringBuilder b = new StringBuilder();
        b.append("// Code generated by tools/genentitymeta/GenEntityMeta.java from the vanilla server jars. DO NOT EDIT.\n\n");
        b.append("package server\n\n");
        b.append("import \"strconv\"\n\n");
        b.append("// Metadata value types (vanilla EntityDataSerializers, registerSerializer order).\n");
        b.append("// The same ids are registered on every supported version.\n");
        b.append("const (\n");
        for (int i = 0; i < CONSTS.length; i++) {
            b.append("\t").append(CONSTS[i][0]).append(" int32 = ").append(constIds[i]).append("\n");
        }
        b.append(")\n\n");
        b.append("// entityMetaItem is one synced data item: its protocol index and serializer id.\n");
        b.append("type entityMetaItem struct {\n\tindex byte\n\ttyp   int32\n}\n\n");
        b.append("// entityMetaClass is the data items one entity class defines. parent is the nearest\n");
        b.append("// superclass that defines items of its own; the rest of the chain is walked from there.\n");
        b.append("type entityMetaClass struct {\n\tparent string\n\tfields map[string]entityMetaItem\n}\n\n");
        b.append("// metaSerializers lists EntityDataSerializers field names in protocol id order.\n");
        b.append("var metaSerializers = [3][]string{\n");
        for (int i = 0; i < versions.size(); i++) {
            b.append("\t// ").append(VERSIONS[i]).append("\n\t{");
            List<String> sers = versions.get(i).serializers;
            for (int j = 0; j < sers.size(); j++) {
                if (j % 4 == 0) {
                    b.append("\n\t\t");
                }
                b.append("\"").append(sers.get(j)).append("\", ");
            }
            b.append("\n\t},\n");
        }
        b.append("}\n\n");
        b.append("// entityMetaClasses[version][binary class name].\n");
        b.append("var entityMetaClasses = [3]map[string]entityMetaClass{\n");
        for (int i = 0; i < versions.size(); i++) {
            b.append("\t// ").append(VERSIONS[i]).append("\n\t{\n");
            VersionData v = versions.get(i);
            for (var en : v.parent.entrySet()) {
                b.append("\t\t\"").append(en.getKey()).append("\": {\n");
                b.append("\t\t\tparent: \"").append(en.getValue()).append("\",\n");
                List<FieldDef> fs = v.fields.get(en.getKey());
                if (fs != null && !fs.isEmpty()) {
                    b.append("\t\t\tfields: map[string]entityMetaItem{\n");
                    fs.stream().sorted((a, c) -> a.index != c.index ? Integer.compare(a.index, c.index) : a.name.compareTo(c.name))
                        .forEach(f -> b.append("\t\t\t\t\"").append(f.name).append("\": {index: ")
                            .append(f.index).append(", typ: ").append(f.type).append("},\n"));
                    b.append("\t\t\t},\n");
                }
                b.append("\t\t},\n");
            }
            b.append("\t},\n");
        }
        b.append("}\n\n");
        b.append("// entityMetaOwner[version][entity id] is the binary name of that entity type's class.\n");
        b.append("var entityMetaOwner = [3]map[string]string{\n");
        for (int i = 0; i < versions.size(); i++) {
            b.append("\t// ").append(VERSIONS[i]).append("\n\t{\n");
            for (var en : versions.get(i).owner.entrySet()) {
                b.append("\t\t\"").append(en.getKey()).append("\": \"").append(en.getValue()).append("\",\n");
            }
            b.append("\t},\n");
        }
        b.append("}\n\n");
        b.append("func init() {\n");
        b.append("\twant := []struct {\n\t\tid   int32\n\t\tname string\n\t}{\n");
        for (int i = 0; i < CONSTS.length; i++) {
            b.append("\t\t{").append(CONSTS[i][0]).append(", \"").append(CONSTS[i][1]).append("\"},\n");
        }
        b.append("\t}\n");
        b.append("\tfor i, names := range metaSerializers {\n");
        b.append("\t\tfor _, w := range want {\n");
        b.append("\t\t\tif int(w.id) >= len(names) || names[w.id] != w.name {\n");
        b.append("\t\t\t\tpanic(\"entity metadata serializer id changed in version index \" + strconv.Itoa(i))\n");
        b.append("\t\t\t}\n\t\t}\n\t}\n}\n");
        return b.toString();
    }

    static final String[][] WATCHED = {
        {"player", "DATA_SHARED_FLAGS_ID"},
        {"player", "DATA_CUSTOM_NAME"},
        {"player", "DATA_POSE"},
        {"player", "DATA_LIVING_ENTITY_FLAGS"},
        {"player", "SLEEPING_POS_ID"},
        {"player", "DATA_PLAYER_MODE_CUSTOMISATION"},
        {"armor_stand", "DATA_CLIENT_FLAGS"},
        {"item", "DATA_ITEM"},
        {"tnt", "DATA_FUSE_ID"},
        {"tnt", "DATA_BLOCK_STATE_ID"},
        {"firework_rocket", "DATA_ID_FIREWORKS_ITEM"},
        {"interaction", "DATA_WIDTH_ID"},
        {"interaction", "DATA_HEIGHT_ID"},
        {"block_display", "DATA_BLOCK_STATE_ID"},
        {"block_display", "DATA_SCALE_ID"},
        {"item_display", "DATA_ITEM_STACK_ID"},
        {"text_display", "DATA_TEXT_ID"},
        {"fireball", "DATA_SHARED_FLAGS_ID"},
    };

    static void printWatched(List<VersionData> versions) {
        for (String[] w : WATCHED) {
            StringBuilder line = new StringBuilder(w[0]).append(" ").append(w[1]);
            for (int i = 0; i < versions.size(); i++) {
                FieldDef f = lookup(versions.get(i), w[0], w[1]);
                line.append("  ").append(VERSIONS[i]).append("=");
                if (f == null) {
                    line.append("MISSING");
                } else {
                    line.append(f.index).append("/").append(versions.get(i).serializers.get(f.type));
                }
            }
            System.out.println(line);
        }
    }

    static FieldDef lookup(VersionData v, String entity, String field) {
        String cls = v.owner.get(entity);
        while (cls != null && !cls.isEmpty()) {
            for (FieldDef f : v.fields.getOrDefault(cls, List.of())) {
                if (f.name.equals(field)) {
                    return f;
                }
            }
            cls = v.parent.get(cls);
        }
        return null;
    }
}
