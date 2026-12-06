// A stand-in for the Spring app of ../src/main/java, on the JDK's own HTTP server: it answers what
// NoteController answers, so the tests need a JDK and no Maven. It is not Spring.
import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

public class Original {
    static final Pattern ONE = Pattern.compile("^/api/notes/(\\d+)$");
    static final Pattern TITLE = Pattern.compile("\"title\"\\s*:\\s*\"([^\"]*)\"");

    public static void main(String[] args) throws IOException {
        String port = System.getenv().getOrDefault("PORT", "8080");
        for (String a : args) {
            if (a.startsWith("--server.port=")) {
                port = a.substring("--server.port=".length());
            }
        }
        HttpServer server = HttpServer.create(new InetSocketAddress("127.0.0.1", Integer.parseInt(port)), 0);
        server.createContext("/", Original::handle);
        server.start();
    }

    static void send(HttpExchange ex, int status, String type, String body) throws IOException {
        byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
        if (type != null) {
            ex.getResponseHeaders().set("Content-Type", type);
        }
        ex.sendResponseHeaders(status, bytes.length == 0 ? -1 : bytes.length);
        if (bytes.length > 0) {
            ex.getResponseBody().write(bytes);
        }
        ex.close();
    }

    static void handle(HttpExchange ex) throws IOException {
        String method = ex.getRequestMethod();
        String path = ex.getRequestURI().getPath();
        String json = "application/json";
        if (method.equals("GET") && path.equals("/health")) {
            send(ex, 200, "text/plain;charset=UTF-8", "ok");
            return;
        }
        if (method.equals("GET") && path.equals("/api/notes")) {
            send(ex, 200, json, "[{\"id\":1,\"title\":\"first\"},{\"id\":2,\"title\":\"second\"}]");
            return;
        }
        Matcher m = ONE.matcher(path);
        if (method.equals("GET") && m.matches()) {
            switch (m.group(1)) {
                case "1" -> send(ex, 200, json, "{\"id\":1,\"title\":\"first\"}");
                case "2" -> send(ex, 200, json, "{\"id\":2,\"title\":\"second\"}");
                default -> send(ex, 404, null, "");
            }
            return;
        }
        if (method.equals("POST") && path.equals("/api/notes")) {
            String body = new String(ex.getRequestBody().readAllBytes(), StandardCharsets.UTF_8);
            Matcher t = TITLE.matcher(body);
            String title = t.find() ? t.group(1) : "";
            send(ex, 201, json, "{\"id\":3,\"title\":\"" + title + "\"}");
            return;
        }
        send(ex, 404, null, "");
    }
}
