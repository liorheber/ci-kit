// Embedded by java.go. Compiled and run only inside the selected runtime.
import com.sun.source.tree.*;
import com.sun.source.util.*;
import java.io.*;
import java.lang.reflect.*;
import java.net.URL;
import java.net.URLClassLoader;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;
import javax.tools.*;
import javax.lang.model.element.ExecutableElement;
import javax.lang.model.element.VariableElement;

class CIKitProbe {
    static final int LIMIT = 16384;

    public static void main(String[] args) throws Exception {
        var out = new PrintStream(System.out, true, StandardCharsets.UTF_8);
        System.setOut(new PrintStream(OutputStream.nullOutputStream()));
        if (args[0].equals("examples")) {
            examples(args[1], Arrays.copyOfRange(args, 2, args.length), out);
            return;
        }
        if (args[0].equals("scan")) {
            scan(Path.of(args[1]), Path.of(args[2]).resolve("classes"), out);
            return;
        }
        // Read the whole batch before loading any repository classes.
        var rows = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8)).lines().toList();
        var classes = Path.of(System.getProperty("java.class.path")).resolve("classes");
        try (var loader = new URLClassLoader(new URL[]{classes.toUri().toURL()}, ClassLoader.getPlatformClassLoader())) {
            Class<?> owner = Class.forName(args[1], false, loader);
            var probe = new CIKitProbe(owner);
            out.print("[");
            for (int i = 0; i < rows.size(); i++) {
                if (i > 0) out.print(",");
                if (!Boolean.parseBoolean(args[2])) probe.receiver = null;
                out.print(probe.call(rows.get(i).split("\t", -1)));
            }
            out.println("]");
        }
    }

    // Use the compiler's source positions and resolved declarations. No build
    // tool, annotation processor, test runner or project class is executed.
    static void scan(Path file, Path classes, PrintStream out) throws Exception {
        Files.createDirectories(classes);
        var compiler = ToolProvider.getSystemJavaCompiler();
        var diagnostics = new DiagnosticCollector<JavaFileObject>();
        try (var fm = compiler.getStandardFileManager(diagnostics, Locale.ROOT, StandardCharsets.UTF_8)) {
            fm.setLocationFromPaths(StandardLocation.CLASS_OUTPUT, List.of(classes));
            fm.setLocationFromPaths(StandardLocation.CLASS_PATH, List.of(classes));
            var task = (JavacTask) compiler.getTask(null, fm, diagnostics, List.of("-proc:none"),
                null, fm.getJavaFileObjectsFromPaths(List.of(file)));
            CompilationUnitTree unit = task.parse().iterator().next();
            Path root = file.getParent();
            if (unit.getPackageName() != null) {
                Path pkg = Path.of(unit.getPackageName().toString().replace('.', '/'));
                if (root.endsWith(pkg)) {
                    for (int i = 0; i < pkg.getNameCount(); i++) root = root.getParent();
                }
            }
            fm.setLocationFromPaths(StandardLocation.SOURCE_PATH, List.of(root));
            task.analyze();
            if (compilationFailed(diagnostics, out)) return;
            var trees = Trees.instance(task);
            var pos = trees.getSourcePositions();
            var methods = new StringJoiner(",", "[", "]");
            String owner = "";
            for (Tree decl : unit.getTypeDecls()) {
                if (!(decl instanceof ClassTree type) ||
                    !file.getFileName().toString().equals(type.getSimpleName() + ".java")) continue;
                owner = (unit.getPackageName() == null ? "" : unit.getPackageName() + ".") + type.getSimpleName();
                for (Tree member : type.getMembers()) {
                    if (!(member instanceof MethodTree method) || method.getReturnType() == null ||
                        method.getBody() == null || !method.getModifiers().getFlags().contains(javax.lang.model.element.Modifier.PUBLIC)) continue;
                    var path = TreePath.getPath(unit, method);
                    var executable = (ExecutableElement) trees.getElement(path);
                    var params = executable.getParameters().stream().map(p -> p.asType().toString()).toList();
                    var seeds = new LinkedHashSet<Object>();
                    new TreePathScanner<Void, Void>() {
                        void seed(Object v) {
                            if (v != null && seeds.size() < 32 && v.toString().length() <= 128) seeds.add(v);
                        }
                        public Void visitLiteral(LiteralTree lit, Void unused) {
                            seed(lit.getValue());
                            return null;
                        }
                        public Void visitIdentifier(IdentifierTree id, Void unused) {
                            if (trees.getElement(getCurrentPath()) instanceof VariableElement v) seed(v.getConstantValue());
                            return null;
                        }
                    }.scan(path, null);
                    var lines = unit.getLineMap();
                    methods.add("{\"name\":" + json(type.getSimpleName() + "." + method.getName()) +
                        ",\"start\":" + lines.getLineNumber(pos.getStartPosition(unit, method)) +
                        ",\"end\":" + lines.getLineNumber(pos.getEndPosition(unit, method) - 1) +
                        ",\"params\":" + json(params.toArray()) + ",\"literals\":" + json(seeds.toArray()) + "}");
                }
            }
            task.generate();
            if (compilationFailed(diagnostics, out)) return;
            out.println("{\"class\":" + json(owner) + ",\"methods\":" + methods + "}");
        }
    }

    // Send fixed categories only, never source, symbol names or compiler messages.
    static boolean compilationFailed(DiagnosticCollector<JavaFileObject> diagnostics, PrintStream out) {
        for (var d : diagnostics.getDiagnostics()) {
            if (d.getKind() != Diagnostic.Kind.ERROR) continue;
            out.println(d.getCode().equals("compiler.err.doesnt.exist") ? "missing_dependency" : "compile_error");
            return true;
        }
        return false;
    }

    // Parse only. Test dependencies are neither loaded nor needed. Accept
    // direct Class.method(...) calls and immediately constructed receivers.
    static void examples(String name, String[] files, PrintStream out) throws Exception {
        var compiler = ToolProvider.getSystemJavaCompiler();
        var calls = new LinkedHashSet<String>();
        try (var fm = compiler.getStandardFileManager(null, Locale.ROOT, StandardCharsets.UTF_8)) {
            var task = (JavacTask) compiler.getTask(null, fm, null, List.of("-proc:none"), null, fm.getJavaFileObjects(files));
            for (var unit : task.parse()) {
                new TreeScanner<Void, Void>() {
                    public Void visitMethodInvocation(MethodInvocationTree call, Void unused) {
                        if (calls.size() >= 96) return null;
                        if (call.getMethodSelect() instanceof MemberSelectTree method) {
                            var recv = method.getExpression();
                            boolean direct = recv instanceof IdentifierTree id && id.getName().contentEquals(name);
                            boolean fresh = recv instanceof NewClassTree ctor && ctor.getArguments().isEmpty() &&
                                ctor.getClassBody() == null && ctor.getIdentifier().toString().equals(name);
                            var args = call.getArguments();
                            if ((direct || fresh) && args.stream().allMatch(a -> a instanceof LiteralTree)) {
                                Object[] values = args.stream().map(a -> ((LiteralTree) a).getValue()).toArray();
                                try {
                                    calls.add("{\"name\":" + json(name + "." + method.getIdentifier()) +
                                        ",\"args\":" + json(values) + "}");
                                } catch (IllegalArgumentException ignored) {
                                    // Out-of-range or unrepresentable literal.
                                }
                            }
                        }
                        return super.visitMethodInvocation(call, unused);
                    }
                }.scan(unit, null);
            }
        }
        out.println("[" + String.join(",", calls) + "]");
    }

    final Class<?> owner;
    Object receiver;
    CIKitProbe(Class<?> owner) { this.owner = owner; }

    static boolean scalar(Class<?> type) {
        return type.isPrimitive() || type == String.class || type == Boolean.class ||
            type == Character.class || type == Byte.class || type == Short.class ||
            type == Integer.class || type == Long.class || type == Float.class || type == Double.class;
    }

    static boolean supported(Class<?> type) {
        return scalar(type) || (type.isArray() && scalar(type.getComponentType()));
    }

    static Object argument(String value, Class<?> type) {
        if (!supported(type)) throw new IllegalArgumentException();
        if (value.equals("null") && !type.isPrimitive()) return null;
        if (type.isArray() && value.startsWith("a")) {
            var items = value.length() == 1 ? new String[0] : value.substring(1).split(",", -1);
            var array = Array.newInstance(type.getComponentType(), items.length);
            for (int i = 0; i < items.length; i++) Array.set(array, i, argument(items[i], type.getComponentType()));
            return array;
        }
        if (value.startsWith("s")) {
            var s = new String(Base64.getDecoder().decode(value.substring(1)), StandardCharsets.UTF_8);
            if (type == String.class) return s;
            if ((type == char.class || type == Character.class) && s.length() == 1) return s.charAt(0);
        }
        if ((type == boolean.class || type == Boolean.class) &&
            (value.equals("true") || value.equals("false"))) return Boolean.valueOf(value);
        if (type == int.class || type == Integer.class) return Integer.valueOf(value);
        if (type == long.class || type == Long.class) return Long.valueOf(value);
        if (type == short.class || type == Short.class) return Short.valueOf(value);
        if (type == byte.class || type == Byte.class) return Byte.valueOf(value);
        if ((type == float.class || type == Float.class) && Float.isFinite(Float.parseFloat(value))) return Float.valueOf(value);
        if ((type == double.class || type == Double.class) && Double.isFinite(Double.parseDouble(value))) return Double.valueOf(value);
        throw new IllegalArgumentException();
    }

    String call(String[] row) {
        final String unsupported = "{\"kind\":\"unsupported\"}";
        try {
            String name = (String) argument(row[0], String.class);
            Method method = null;
            for (Method m : owner.getDeclaredMethods()) {
                if (!java.lang.reflect.Modifier.isPublic(m.getModifiers()) || m.isSynthetic() ||
                    !name.equals(owner.getSimpleName() + "." + m.getName())) continue;
                if (method != null) return unsupported; // never guess between overloads
                method = m;
            }
            if (method == null || !method.trySetAccessible() || method.getParameterCount() != row.length - 1 ||
                !supported(method.getReturnType())) return unsupported;
            var types = method.getParameterTypes();
            var args = new Object[types.length];
            for (int i = 0; i < args.length; i++) args[i] = argument(row[i + 1], types[i]);
            String before = json(args);
            if (!java.lang.reflect.Modifier.isStatic(method.getModifiers()) && receiver == null) {
                var ctor = owner.getDeclaredConstructor();
                if (java.lang.reflect.Modifier.isPrivate(ctor.getModifiers()) || !ctor.trySetAccessible()) return unsupported;
                receiver = ctor.newInstance();
            }
            String kind = "return", value;
            try {
                value = json(method.invoke(receiver, args));
            } catch (InvocationTargetException e) {
                if (e.getCause() instanceof VirtualMachineError) return unsupported;
                kind = "throw";
                value = json(e.getCause().getClass().getName());
            }
            String after = json(args);
            String result = "{\"kind\":\"" + kind + "\",\"value\":" + value +
                (before.equals(after) ? "" : ",\"after\":" + after) + "}";
            return result.getBytes(StandardCharsets.UTF_8).length <= LIMIT ? result : unsupported;
        } catch (ReflectiveOperationException | IllegalArgumentException e) {
            return unsupported;
        }
    }

    // Only scalar values and bounded arrays cross the process boundary.
    static String json(Object value) {
        if (value == null) return "null";
        if (value instanceof Number || value instanceof Boolean) {
            if (value instanceof Number n && !Double.isFinite(n.doubleValue())) throw new IllegalArgumentException();
            return value.toString();
        }
        if (value.getClass().isArray()) {
            var parts = new StringJoiner(",", "[", "]");
            for (int i = 0; i < Array.getLength(value); i++) {
                parts.add(json(Array.get(value, i)));
                if (parts.length() > LIMIT) throw new IllegalArgumentException();
            }
            return parts.toString();
        }
        String s = value.toString();
        if (s.length() > LIMIT || !StandardCharsets.UTF_8.newEncoder().canEncode(s)) throw new IllegalArgumentException();
        var result = new StringBuilder("\"");
        for (char c : s.toCharArray()) {
            if (c == '"' || c == '\\') result.append('\\').append(c);
            else if (c < 32) result.append(String.format("\\u%04x", (int)c));
            else result.append(c);
        }
        return result.append('"').toString();
    }
}
