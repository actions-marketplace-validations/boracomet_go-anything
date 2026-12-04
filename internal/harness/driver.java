package goanything;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.OutputStream;
import java.io.PrintStream;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.lang.reflect.Type;
import java.net.URL;
import java.net.URLClassLoader;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * go-anything's Java driver: calls the unit's static methods by reflection, on the original's
 * classes or on the wrapper classes over the Go library, and writes what each call did, one JSON
 * line per call, to file descriptor 3 (docs/wire.md, "The drivers"). It is rust-anything's
 * RustAnythingDriver with the comparison moved to Go. Each side's classes are loaded in a class
 * loader of their own, so `bench` holds the original and the port, which have the same class
 * names, in one process.
 *
 *   java -cp <support> goanything.GoAnythingDriver original|port <inputs.json> <targets.json> <original classpath> <port classpath|-> [min_ms]
 *   java -cp <support> goanything.GoAnythingDriver bench ...
 */
public final class GoAnythingDriver {
    private GoAnythingDriver() {}

    private static OutputStream out;

    private static void emit(Map<String, Object> line) throws Exception {
        out.write((GoAnythingJson.write(line) + "\n").getBytes(StandardCharsets.UTF_8));
        out.flush();
    }

    private static ClassLoader loader(String classpath) throws Exception {
        // On an Android device the classes are dexed into the driver's own jar: ART cannot load
        // class files from a URLClassLoader.
        if (classpath.equals("@self")) {
            return GoAnythingDriver.class.getClassLoader();
        }
        List<URL> urls = new ArrayList<>();
        for (String entry : classpath.split(File.pathSeparator)) {
            if (entry.isEmpty()) {
                continue;
            }
            if (entry.endsWith("*")) {
                File dir = new File(entry.substring(0, entry.length() - 1));
                File[] jars = dir.listFiles((d, n) -> n.endsWith(".jar") || n.endsWith(".JAR"));
                if (jars != null) {
                    Arrays.sort(jars);
                    for (File jar : jars) {
                        urls.add(jar.toURI().toURL());
                    }
                }
                continue;
            }
            urls.add(new File(entry).toURI().toURL());
        }
        return new URLClassLoader(urls.toArray(new URL[0]), GoAnythingDriver.class.getClassLoader());
    }

    @SuppressWarnings("unchecked")
    private static Map<String, Method> methods(ClassLoader loader, Map<String, Object> targets) {
        Map<String, Method> found = new LinkedHashMap<>();
        for (Map.Entry<String, Object> e : targets.entrySet()) {
            List<Object> t = (List<Object>) e.getValue();
            try {
                Class<?> c = Class.forName((String) t.get(0), false, loader);
                for (Method m : c.getMethods()) {
                    if (m.getName().equals(t.get(1)) && Modifier.isStatic(m.getModifiers())) {
                        found.put(e.getKey(), m);
                    }
                }
            } catch (ClassNotFoundException | LinkageError ex) {
                // missing: reported per case
            }
        }
        return found;
    }

    /** The case's arguments as the method's parameter types, or null when they do not convert. */
    @SuppressWarnings("unchecked")
    private static Object[] arguments(Method m, Map<String, Object> c) {
        List<Object> args = c.get("args") instanceof List ? (List<Object>) c.get("args") : new ArrayList<>();
        Type[] types = m.getGenericParameterTypes();
        Object[] values = new Object[types.length];
        try {
            for (int i = 0; i < types.length; i++) {
                values[i] = GoAnythingJson.convert(i < args.size() ? args.get(i) : null, types[i]);
            }
        } catch (GoAnythingJson.Mismatch e) {
            return null;
        }
        return values;
    }

    private static Map<String, Object> call(Method m, Map<String, Object> c) {
        Map<String, Object> result = new LinkedHashMap<>();
        if (m == null) {
            result.put("missing", true);
            return result;
        }
        Object[] values = arguments(m, c);
        if (values == null) {
            result.put("error", "TypeError: the arguments do not convert to the parameter types of `" + m.getName() + "`");
            result.put("error_type", "TypeError");
            return result;
        }
        // What the call does besides returning: the arguments after it and what it prints.
        String before = GoAnythingJson.write(Arrays.asList(values));
        PrintStream saved = System.out;
        ByteArrayOutputStream buffer = new ByteArrayOutputStream();
        System.setOut(new PrintStream(buffer, true, StandardCharsets.UTF_8));
        Thread.currentThread().setContextClassLoader(m.getDeclaringClass().getClassLoader());
        try {
            Object value = m.invoke(null, values);
            result.put("ok", GoAnythingJson.parse(GoAnythingJson.write(value)));
        } catch (InvocationTargetException e) {
            Throwable cause = e.getCause();
            result.put("error", String.valueOf(cause.getMessage()));
            result.put("error_type", cause.getClass().getSimpleName());
        } catch (ReflectiveOperationException | IllegalArgumentException e) {
            result.put("error", e.toString());
            result.put("error_type", "ReflectiveOperationException");
        } finally {
            System.out.flush();
            System.setOut(saved);
        }
        String after = GoAnythingJson.write(Arrays.asList(values));
        Object now = GoAnythingJson.parse(after);
        if (!after.equals(before)) {
            result.put("args_after", now);
        }
        String printed = new String(buffer.toByteArray(), StandardCharsets.UTF_8).replace(System.lineSeparator(), "\n");
        if (!printed.isEmpty()) {
            result.put("stdout", printed);
        }
        Map<String, Object> state = new LinkedHashMap<>();
        state.put("args_after", now);
        result.put("now", state);
        return result;
    }

    /** Times whole passes over each function's recorded arguments until minMs passed: ns per call. */
    private static Map<String, double[]> time(Map<String, Method> methods, List<Map<String, Object>> cases, long minMs) {
        Map<String, List<Object[]>> groups = new LinkedHashMap<>();
        for (Map<String, Object> c : cases) {
            Method m = methods.get(String.valueOf(c.get("fn")));
            if (m == null) {
                continue;
            }
            Object[] values = arguments(m, c);
            if (values != null) {
                groups.computeIfAbsent(String.valueOf(c.get("fn")), k -> new ArrayList<>()).add(values);
            }
        }
        PrintStream saved = System.out;
        System.setOut(new PrintStream(OutputStream.nullOutputStream()));
        Map<String, double[]> result = new LinkedHashMap<>();
        try {
            for (Map.Entry<String, List<Object[]>> g : groups.entrySet()) {
                Method m = methods.get(g.getKey());
                Thread.currentThread().setContextClassLoader(m.getDeclaringClass().getClassLoader());
                List<Object[]> prepared = g.getValue();
                Runnable pass = () -> {
                    for (Object[] values : prepared) {
                        try {
                            m.invoke(null, values.clone());
                        } catch (ReflectiveOperationException | RuntimeException e) {
                            // errors count as calls
                        }
                    }
                };
                // Warm up the JIT before timing.
                long warm = System.nanoTime();
                while (System.nanoTime() - warm < minMs * 1_000_000L / 2) {
                    pass.run();
                }
                long passes = 0;
                long start = System.nanoTime();
                while (true) {
                    pass.run();
                    passes++;
                    long elapsed = System.nanoTime() - start;
                    if (elapsed / 1_000_000 >= minMs) {
                        result.put(g.getKey(), new double[] {prepared.size(), (double) elapsed / (passes * prepared.size())});
                        break;
                    }
                }
            }
        } finally {
            System.setOut(saved);
        }
        return result;
    }

    @SuppressWarnings("unchecked")
    public static void main(String[] argv) throws Exception {
        String mode = argv[0];
        Map<String, Object> inputs = (Map<String, Object>) GoAnythingJson.parse(
            new String(Files.readAllBytes(Paths.get(argv[1])), StandardCharsets.UTF_8));
        Map<String, Object> targets = (Map<String, Object>) GoAnythingJson.parse(
            new String(Files.readAllBytes(Paths.get(argv[2])), StandardCharsets.UTF_8));
        List<Map<String, Object>> cases = new ArrayList<>();
        for (Object c : (List<Object>) inputs.get("cases")) {
            cases.add((Map<String, Object>) c);
        }
        out = new FileOutputStream("/dev/fd/3");
        if (mode.equals("bench")) {
            long minMs = Long.parseLong(argv[5]);
            Map<String, double[]> original = time(methods(loader(argv[3]), targets), cases, minMs);
            Map<String, double[]> port = time(methods(loader(argv[4]), targets), cases, minMs);
            List<Object> rows = new ArrayList<>();
            for (Map.Entry<String, double[]> o : original.entrySet()) {
                double[] p = port.get(o.getKey());
                if (p == null) {
                    continue;
                }
                Map<String, Object> row = new LinkedHashMap<>();
                row.put("fn", o.getKey());
                row.put("cases", (long) o.getValue()[0]);
                row.put("original_ns", o.getValue()[1]);
                row.put("go_ns", p[1]);
                row.put("speedup", o.getValue()[1] / p[1]);
                rows.add(row);
            }
            Map<String, Object> line = new LinkedHashMap<>();
            line.put("rows", rows);
            emit(line);
            return;
        }
        Map<String, Method> methods = methods(loader(mode.equals("port") ? argv[4] : argv[3]), targets);
        for (int i = 0; i < cases.size(); i++) {
            Map<String, Object> c = cases.get(i);
            Map<String, Object> start = new LinkedHashMap<>();
            start.put("start", i);
            emit(start);
            Map<String, Object> result = new LinkedHashMap<>();
            result.put("i", i);
            result.putAll(call(methods.get(String.valueOf(c.get("fn"))), c));
            emit(result);
        }
    }
}
