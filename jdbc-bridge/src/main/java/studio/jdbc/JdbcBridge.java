package studio.jdbc;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.io.OutputStreamWriter;
import java.io.PrintWriter;
import java.net.URL;
import java.net.URLClassLoader;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.nio.file.DirectoryStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.sql.Connection;
import java.sql.DatabaseMetaData;
import java.sql.Driver;
import java.sql.ParameterMetaData;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.ResultSetMetaData;
import java.sql.SQLException;
import java.sql.Statement;
import java.util.ArrayList;
import java.util.Base64;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Properties;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicLong;
import java.util.regex.Pattern;

/**
 * Minimal line-delimited JSON JDBC bridge.
 *
 * One bridge process owns one JDBC connection. The Go Studio adapter spawns a
 * process per data source session so tenant credentials and connections never
 * share a JVM. Driver jars are only loaded from an allow-listed directory.
 */
public final class JdbcBridge {
    private static final Pattern DRIVER_CLASS = Pattern.compile("^[A-Za-z_$][A-Za-z0-9_$.]*$");
    private static final AtomicLong REQUEST_IDS = new AtomicLong();

    private final Object writeLock = new Object();
    private PrintWriter out;
    private Connection connection;
    private URLClassLoader driverLoader;
    private final AtomicBoolean closing = new AtomicBoolean(false);
    private final ExecutorService executor = Executors.newSingleThreadExecutor(r -> {
        Thread t = new Thread(r, "jdbc-bridge-worker");
        t.setDaemon(true);
        return t;
    });
    private final Map<Long, Statement> activeStatements = new ConcurrentHashMap<>();
    private int maxRows = 10000;
    private volatile String redactSecret = "";

    public static void main(String[] args) throws Exception {
        JdbcBridge bridge = new JdbcBridge();
        bridge.run();
    }

    private void run() throws Exception {
        BufferedReader in = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        out = new PrintWriter(new OutputStreamWriter(System.out, StandardCharsets.UTF_8), true);
        String line;
        while ((line = in.readLine()) != null) {
            if (line.isBlank()) {
                continue;
            }
            Request req;
            try {
                Object parsed = Json.parse(line);
                if (!(parsed instanceof Map)) {
                    writeError(null, "request must be a JSON object");
                    continue;
                }
                @SuppressWarnings("unchecked")
                Map<String, Object> map = (Map<String, Object>) parsed;
                req = new Request(map);
            } catch (Exception e) {
                writeError(null, "invalid JSON request: " + safeMessage(e));
                continue;
            }
            dispatch(req);
            if ("close".equals(req.op)) {
                break;
            }
        }
        shutdown();
    }

    private void dispatch(Request req) {
        switch (req.op) {
            case "open":
                // open is serialized so no query can race connection setup.
                executor.submit(() -> handleOpen(req));
                break;
            case "query":
                executor.submit(() -> handleQuery(req));
                break;
            case "schema":
                executor.submit(() -> handleSchema(req));
                break;
            case "cancel":
                handleCancel(req);
                break;
            case "close":
                handleClose(req);
                break;
            default:
                writeError(req.id, "unknown operation: " + req.op);
        }
    }

    private void handleOpen(Request req) {
        try {
            closeConnection();
            // Launch/runtime settings are deployment-managed only. Reject old
            // or injected launch parameters even if a client sends them.
            for (String forbidden : List.of("driverJar", "driverDir", "java", "bridgeClasspath")) {
                if (req.raw.containsKey(forbidden)) {
                    throw new IllegalArgumentException("JDBC launch parameters are managed by deployment administrators and cannot be overridden");
                }
            }
            String driverDirEnv = System.getenv().getOrDefault("TOOLBOX_JDBC_DRIVER_DIR", "").trim();
            if (driverDirEnv.isEmpty()) {
                throw new IllegalArgumentException("TOOLBOX_JDBC_DRIVER_DIR is not configured");
            }
            Path driverDir = Paths.get(driverDirEnv).toAbsolutePath().normalize();
            if (!Files.isDirectory(driverDir)) {
                throw new IllegalArgumentException("JDBC driver directory is unavailable");
            }
            List<String> allowedDrivers = parseCsv(System.getenv("TOOLBOX_JDBC_ALLOWED_DRIVERS"));
            if (allowedDrivers.isEmpty()) {
                throw new IllegalArgumentException("TOOLBOX_JDBC_ALLOWED_DRIVERS is not configured");
            }
            List<String> allowedPrefixes = parseCsv(System.getenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES"));
            if (allowedPrefixes.isEmpty()) {
                throw new IllegalArgumentException("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES is not configured");
            }
            List<String> allowedOptions = parseCsv(System.getenv("TOOLBOX_JDBC_ALLOWED_URL_OPTIONS"));

            redactSecret = req.string("password", "");
            String driverClass = req.string("driverClass", "").trim();
            if (driverClass.isEmpty() || !DRIVER_CLASS.matcher(driverClass).matches()) {
                throw new IllegalArgumentException("invalid JDBC driver class name");
            }
            if (!allowedDrivers.contains(driverClass)) {
                throw new IllegalArgumentException("JDBC driver is not authorized by TOOLBOX_JDBC_ALLOWED_DRIVERS");
            }
            String jdbcUrl = req.string("url", "").trim();
            validateJdbcUrl(jdbcUrl, allowedPrefixes, allowedOptions);

            Driver driver = loadDriver(driverDir, driverClass);
            if (!driver.acceptsURL(jdbcUrl)) {
                throw new IllegalArgumentException("JDBC driver does not accept the configured URL");
            }
            int configuredMaxRows = req.integer("maxRows", 10000);
            if (configuredMaxRows > 0 && configuredMaxRows <= 100000) {
                maxRows = configuredMaxRows;
            }
            Properties props = new Properties();
            String user = req.string("user", "");
            String password = req.string("password", "");
            if (!user.isEmpty()) {
                props.setProperty("user", user);
            }
            if (!password.isEmpty()) {
                props.setProperty("password", password);
            }
            connection = driver.connect(jdbcUrl, props);
            if (connection == null) {
                throw new SQLException("JDBC driver rejected the connection URL");
            }
            connection.setAutoCommit(true);
            if (req.bool("readOnly", false)) {
                try {
                    connection.setReadOnly(true);
                } catch (SQLException ignored) {
                    // Some drivers do not implement setReadOnly; caller policy
                    // still guards statements and the database account is authoritative.
                }
            }
            writeOk(req.id, null);
        } catch (Throwable t) {
            writeError(req.id, "unable to open JDBC connection: " + safeMessage(t));
        }
    }

    private static List<String> parseCsv(String raw) {
        List<String> out = new ArrayList<>();
        if (raw == null) {
            return out;
        }
        for (String part : raw.split(",")) {
            String item = part.trim();
            if (!item.isEmpty()) {
                out.add(item);
            }
        }
        return out;
    }

    private Driver loadDriver(Path driverDir, String driverClass) throws Exception {
        List<URL> jars = new ArrayList<>();
        try (DirectoryStream<Path> stream = Files.newDirectoryStream(driverDir, "*.jar")) {
            for (Path jar : stream) {
                if (Files.isRegularFile(jar)) {
                    jars.add(jar.toUri().toURL());
                }
            }
        }
        if (jars.isEmpty()) {
            throw new IllegalArgumentException("no JDBC driver jars found in the allow-listed driver directory");
        }
        if (driverLoader != null) {
            try {
                driverLoader.close();
            } catch (Exception ignored) {
            }
        }
        driverLoader = new URLClassLoader(jars.toArray(new URL[0]), JdbcBridge.class.getClassLoader());
        Class<?> cls = Class.forName(driverClass, true, driverLoader);
        Object instance = cls.getDeclaredConstructor().newInstance();
        if (!(instance instanceof Driver)) {
            throw new IllegalArgumentException("configured driver class does not implement java.sql.Driver");
        }
        return (Driver) instance;
    }

    private static void validateJdbcUrl(String jdbcUrl, List<String> allowedPrefixes, List<String> allowedOptions) {
        if (jdbcUrl.isEmpty() || !jdbcUrl.toLowerCase().startsWith("jdbc:")) {
            throw new IllegalArgumentException("JDBC URL must start with jdbc:");
        }
        if (jdbcUrl.length() > 4096) {
            throw new IllegalArgumentException("JDBC URL is too long");
        }
        for (int i = 0; i < jdbcUrl.length(); i++) {
            char c = jdbcUrl.charAt(i);
            if (c < 0x20 || c == 0x7f) {
                throw new IllegalArgumentException("JDBC URL contains control characters");
            }
        }
        // Keep target boundaries in sync with Deployment.validateURLTarget.
        String base = jdbcUrl.split("[;?]", 2)[0];
        String network = null;
        int scheme = base.indexOf("://");
        if (scheme >= 0) {
            int slash = base.indexOf('/', scheme + 3);
            network = slash < 0 ? base : base.substring(0, slash);
            String host = network.substring(scheme + 3);
            if (host.isEmpty() || host.contains("@") || host.contains(",") || host.contains("#")) {
                throw new IllegalArgumentException("JDBC URL host is invalid");
            }
        }
        boolean prefixOk = false;
        for (String prefix : allowedPrefixes) {
            boolean embedded = prefix.equals("jdbc:h2:mem:") || prefix.equals("jdbc:h2:file:");
            if (base.equals(prefix) || (embedded && base.startsWith(prefix))
                    || (network != null && (prefix.equals(network) || prefix.equals(network + "/")))) {
                prefixOk = true;
                break;
            }
        }
        if (!prefixOk) {
            throw new IllegalArgumentException("JDBC URL target is not authorized by TOOLBOX_JDBC_ALLOWED_URL_PREFIXES");
        }
        String body = jdbcUrl.substring(5);
        int colon = body.indexOf(':');
        if (colon <= 0) {
            throw new IllegalArgumentException("JDBC URL is missing a driver sub-protocol");
        }
        String subprotocol = body.substring(0, colon).trim();
        if (subprotocol.isEmpty() || subprotocol.contains(" ") || subprotocol.contains("/") || subprotocol.contains("\\")) {
            throw new IllegalArgumentException("JDBC URL driver sub-protocol is invalid");
        }
        String rest = body.substring(colon + 1);
        if (rest.isEmpty()) {
            throw new IllegalArgumentException("JDBC URL is missing a target");
        }
        if (rest.startsWith("//")) {
            String authority = rest.substring(2);
            int end = authority.length();
            for (char stop : new char[]{'/', '?', ';'}) {
                int idx = authority.indexOf(stop);
                if (idx >= 0 && idx < end) {
                    end = idx;
                }
            }
            authority = authority.substring(0, end);
            if (authority.isEmpty()) {
                throw new IllegalArgumentException("JDBC URL is missing a host");
            }
            try {
                URI uri = new URI("tcp://" + authority);
                if (uri.getHost() == null || uri.getHost().isBlank()) {
                    throw new IllegalArgumentException("JDBC URL host is invalid");
                }
            } catch (Exception e) {
                throw new IllegalArgumentException("JDBC URL host is invalid");
            }
        }
        java.util.Set<String> allowedOptionSet = new java.util.HashSet<>();
        for (String item : allowedOptions) {
            allowedOptionSet.add(item.toLowerCase());
        }
        List<String> optionKeys = new ArrayList<>();
        int q = jdbcUrl.indexOf('?');
        if (q >= 0) {
            for (String pair : jdbcUrl.substring(q + 1).split("&", -1)) {
                if (pair.isEmpty()) {
                    continue;
                }
                int eq = pair.indexOf('=');
                String key = eq >= 0 ? pair.substring(0, eq) : pair;
                optionKeys.add(key.trim());
            }
        }
        String withoutQuery = q >= 0 ? jdbcUrl.substring(0, q) : jdbcUrl;
        String[] parts = withoutQuery.split(";", -1);
        for (int i = 1; i < parts.length; i++) {
            String segment = parts[i].trim();
            if (segment.isEmpty()) {
                continue;
            }
            int eq = segment.indexOf('=');
            String key = eq >= 0 ? segment.substring(0, eq) : segment;
            optionKeys.add(key.trim());
        }
        for (String key : optionKeys) {
            if (key.isEmpty() || !allowedOptionSet.contains(key.toLowerCase())) {
                throw new IllegalArgumentException("JDBC URL option is not authorized by TOOLBOX_JDBC_ALLOWED_URL_OPTIONS: " + key);
            }
        }
    }

    private void handleQuery(Request req) {
        Statement stmt = null;
        long id = req.id == null ? nextId() : req.id;
        try {
            if (connection == null) {
                throw new SQLException("JDBC connection is not open");
            }
            String sql = req.string("sql", "");
            if (sql.isBlank()) {
                throw new IllegalArgumentException("sql must not be empty");
            }
            List<Object> params = req.list("params");
            int timeoutSeconds = req.integer("timeoutSeconds", 15);
            PreparedStatement ps = connection.prepareStatement(sql);
            stmt = ps;
            if (timeoutSeconds > 0 && timeoutSeconds <= 3600) {
                ps.setQueryTimeout(timeoutSeconds);
            }
            ps.setMaxRows(maxRows);
            bind(ps, params);
            activeStatements.put(id, ps);
            boolean hasResult = ps.execute();
            Map<String, Object> result = new LinkedHashMap<>();
            if (hasResult) {
                try (ResultSet rs = ps.getResultSet()) {
                    ResultSetMetaData meta = rs.getMetaData();
                    int count = meta.getColumnCount();
                    List<String> columns = new ArrayList<>(count);
                    for (int i = 1; i <= count; i++) {
                        columns.add(meta.getColumnLabel(i));
                    }
                    List<List<Object>> rows = new ArrayList<>();
                    while (rs.next() && rows.size() < maxRows) {
                        List<Object> row = new ArrayList<>(count);
                        for (int i = 1; i <= count; i++) {
                            row.add(jsonValue(rs.getObject(i)));
                        }
                        rows.add(row);
                    }
                    result.put("columns", columns);
                    result.put("rows", rows);
                    result.put("updateCount", 0);
                }
            } else {
                result.put("columns", List.of());
                result.put("rows", List.of());
                result.put("updateCount", Math.max(0, ps.getLargeUpdateCount()));
            }
            writeOk(id, result);
        } catch (Throwable t) {
            String msg = safeMessage(t);
            if (!(t instanceof SQLException) && stmt != null) {
                msg = "query failed: " + msg;
            }
            writeError(id, msg);
        } finally {
            activeStatements.remove(id);
            if (stmt != null) {
                try {
                    stmt.close();
                } catch (SQLException ignored) {
                }
            }
        }
    }

    private void bind(PreparedStatement ps, List<Object> params) throws SQLException {
        ParameterMetaData meta = null;
        try {
            meta = ps.getParameterMetaData();
        } catch (SQLException ignored) {
            // Some drivers do not support parameter metadata.
        }
        for (int i = 0; i < params.size(); i++) {
            Object value = params.get(i);
            int index = i + 1;
            if (value == null) {
                int sqlType = java.sql.Types.VARCHAR;
                if (meta != null && index <= meta.getParameterCount()) {
                    try {
                        sqlType = meta.getParameterType(index);
                    } catch (SQLException ignored) {
                    }
                }
                try {
                    ps.setNull(index, sqlType);
                } catch (SQLException e) {
                    ps.setObject(index, null);
                }
            } else if (value instanceof Long) {
                long l = (Long) value;
                if (l >= Integer.MIN_VALUE && l <= Integer.MAX_VALUE) {
                    ps.setInt(index, (int) l);
                } else {
                    ps.setLong(index, l);
                }
            } else if (value instanceof Number) {
                ps.setDouble(index, ((Number) value).doubleValue());
            } else if (value instanceof Boolean) {
                ps.setBoolean(index, (Boolean) value);
            } else {
                ps.setString(index, value.toString());
            }
        }
    }

    private void handleSchema(Request req) {
        long id = req.id == null ? REQUEST_IDS.incrementAndGet() : req.id;
        try {
            if (connection == null) {
                throw new SQLException("JDBC connection is not open");
            }
            DatabaseMetaData meta = connection.getMetaData();
            List<Object> tables = new ArrayList<>();
            try (ResultSet rs = meta.getTables(null, null, "%", new String[]{"TABLE", "VIEW"})) {
                int limit = 0;
                while (rs.next() && limit < 200) {
                    String schema = rs.getString("TABLE_SCHEM");
                    if (isSystemSchema(schema)) {
                        continue;
                    }
                    String name = rs.getString("TABLE_NAME");
                    String type = rs.getString("TABLE_TYPE");
                    limit++;
                    String fullName = (schema == null || schema.isBlank()) ? name : schema + "." + name;
                    Map<String, Object> table = new LinkedHashMap<>();
                    table.put("name", fullName);
                    table.put("type", "VIEW".equalsIgnoreCase(type) ? "view" : "table");
                    List<Object> columns = new ArrayList<>();
                    try (ResultSet cols = meta.getColumns(null, schema, name, "%")) {
                        while (cols.next()) {
                            Map<String, Object> col = new LinkedHashMap<>();
                            col.put("name", cols.getString("COLUMN_NAME"));
                            col.put("type", cols.getString("TYPE_NAME"));
                            col.put("nullable", cols.getInt("NULLABLE") != DatabaseMetaData.columnNoNulls);
                            col.put("primary", false);
                            columns.add(col);
                        }
                    }
                    table.put("columns", columns);
                    tables.add(table);
                }
            }
            // Mark primary key columns.
            for (Object item : tables) {
                @SuppressWarnings("unchecked")
                Map<String, Object> table = (Map<String, Object>) item;
                String full = (String) table.get("name");
                String schema = null;
                String name = full;
                int dot = full.indexOf('.');
                if (dot > 0) {
                    schema = full.substring(0, dot);
                    name = full.substring(dot + 1);
                }
                @SuppressWarnings("unchecked")
                List<Object> columns = (List<Object>) table.get("columns");
                List<String> pks = new ArrayList<>();
                try (ResultSet keys = meta.getPrimaryKeys(null, schema, name)) {
                    while (keys.next()) {
                        pks.add(keys.getString("COLUMN_NAME"));
                    }
                } catch (SQLException ignored) {
                }
                for (Object colObj : columns) {
                    @SuppressWarnings("unchecked")
                    Map<String, Object> col = (Map<String, Object>) colObj;
                    if (pks.contains(col.get("name"))) {
                        col.put("primary", true);
                    }
                }
            }
            Map<String, Object> result = new LinkedHashMap<>();
            result.put("tables", tables);
            writeOk(id, result);
        } catch (Throwable t) {
            writeError(id, "unable to read JDBC schema: " + safeMessage(t));
        }
    }

    private static boolean isSystemSchema(String schema) {
        if (schema == null) {
            return false;
        }
        String s = schema.toUpperCase();
        return s.equals("INFORMATION_SCHEMA") || s.equals("PG_CATALOG") || s.equals("SYS")
                || s.equals("SYSTEM") || s.equals("MYSQL") || s.equals("PERFORMANCE_SCHEMA")
                || s.equals("PG_TOAST") || s.equals("SQLITE_SCHEMA") || s.startsWith("SYSTEM_")
                || s.startsWith("DB2") || s.equals("SQLJ");
    }

    private void handleCancel(Request req) {
        Long target = req.longValue("targetId", null);
        if (target == null) {
            return;
        }
        Statement stmt = activeStatements.get(target);
        if (stmt != null) {
            try {
                stmt.cancel();
            } catch (SQLException ignored) {
            }
        }
        writeOk(req.id, null);
    }

    private void handleClose(Request req) {
        closing.set(true);
        executor.shutdown();
        try {
            executor.awaitTermination(2, TimeUnit.SECONDS);
        } catch (InterruptedException ignored) {
            Thread.currentThread().interrupt();
        }
        closeConnection();
        // Acknowledge only after the JDBC connection is closed so callers can
        // safely terminate the JVM without losing pending driver flushes.
        writeOk(req.id, null);
    }

    private void shutdown() {
        closeConnection();
        executor.shutdownNow();
        synchronized (writeLock) {
            out.flush();
        }
    }

    private void closeConnection() {
        if (connection != null) {
            try {
                connection.close();
            } catch (SQLException ignored) {
            }
            connection = null;
        }
    }

    private static Object jsonValue(Object value) throws SQLException {
        if (value == null) {
            return null;
        }
        if (value instanceof Boolean || value instanceof Number || value instanceof String) {
            return value;
        }
        if (value instanceof byte[]) {
            return Base64.getEncoder().encodeToString((byte[]) value);
        }
        if (value instanceof java.sql.Clob) {
            java.sql.Clob clob = (java.sql.Clob) value;
            long len = Math.min(clob.length(), 1_000_000L);
            return clob.getSubString(1, (int) len);
        }
        return value.toString();
    }

    private String safeMessage(Throwable t) {
        String msg = t.getMessage();
        if (msg == null || msg.isBlank()) {
            msg = t.getClass().getSimpleName();
        }
        msg = redactText(msg);
        return msg.length() > 2000 ? msg.substring(0, 2000) : msg;
    }

    private String redactText(String msg) {
        if (msg == null || msg.isEmpty()) {
            return msg;
        }
        String out = msg;
        for (String secret : new String[]{redactSecret, System.getenv("TOOLBOX_JDBC_REDACT_PASSWORD")}) {
            if (secret != null && !secret.isEmpty()) {
                out = out.replace(secret, "********");
            }
        }
        // Redact credentials embedded in connection URLs and key=value errors.
        out = out.replaceAll("://[^/@\\s]+@", "://********@");
        out = out.replaceAll("(?i)(password|passwd|pwd)\\s*[=:]\\s*[^\\s,;]+", "$1=********");
        return out;
    }

    private static long nextId() {
        return REQUEST_IDS.incrementAndGet();
    }

    private void writeOk(Long id, Map<String, Object> result) {
        Map<String, Object> resp = new LinkedHashMap<>();
        if (id != null) {
            resp.put("id", id);
        }
        resp.put("ok", true);
        if (result != null) {
            resp.putAll(result);
        }
        writeLine(resp);
    }

    private void writeError(Long id, String error) {
        Map<String, Object> resp = new LinkedHashMap<>();
        if (id != null) {
            resp.put("id", id);
        }
        resp.put("ok", false);
        resp.put("error", error);
        writeLine(resp);
    }

    private void writeLine(Map<String, Object> value) {
        String encoded = Json.stringify(value);
        synchronized (writeLock) {
            out.println(encoded);
            out.flush();
        }
    }

    private static final class Request {
        final Long id;
        final String op;
        final Map<String, Object> raw;

        @SuppressWarnings("unchecked")
        Request(Map<String, Object> raw) {
            this.raw = raw;
            Object idVal = raw.get("id");
            this.id = idVal instanceof Number ? ((Number) idVal).longValue() : null;
            Object opVal = raw.get("op");
            this.op = opVal instanceof String ? (String) opVal : "";
        }

        String string(String key, String fallback) {
            Object v = raw.get(key);
            return v instanceof String ? (String) v : fallback;
        }

        int integer(String key, int fallback) {
            Object v = raw.get(key);
            return v instanceof Number ? ((Number) v).intValue() : fallback;
        }

        boolean bool(String key, boolean fallback) {
            Object v = raw.get(key);
            return v instanceof Boolean ? (Boolean) v : fallback;
        }

        Long longValue(String key, Long fallback) {
            Object v = raw.get(key);
            return v instanceof Number ? ((Number) v).longValue() : fallback;
        }

        @SuppressWarnings("unchecked")
        List<Object> list(String key) {
            Object v = raw.get(key);
            if (v instanceof List) {
                return (List<Object>) v;
            }
            return List.of();
        }
    }

    /** DriverManager refuses unregistered classloader drivers; shim registers it. */
    private static final class DriverShim implements Driver {
        private final Driver delegate;

        DriverShim(Driver delegate) {
            this.delegate = delegate;
        }

        @Override
        public Connection connect(String url, Properties info) throws SQLException {
            return delegate.connect(url, info);
        }

        @Override
        public boolean acceptsURL(String url) throws SQLException {
            return delegate.acceptsURL(url);
        }

        @Override
        public java.sql.DriverPropertyInfo[] getPropertyInfo(String url, Properties info) throws SQLException {
            return delegate.getPropertyInfo(url, info);
        }

        @Override
        public int getMajorVersion() {
            return delegate.getMajorVersion();
        }

        @Override
        public int getMinorVersion() {
            return delegate.getMinorVersion();
        }

        @Override
        public boolean jdbcCompliant() {
            return delegate.jdbcCompliant();
        }

        @Override
        public java.util.logging.Logger getParentLogger() throws java.sql.SQLFeatureNotSupportedException {
            return delegate.getParentLogger();
        }
    }

    /** Small dependency-free JSON parser/writer for the bridge protocol. */
    static final class Json {
        private final String src;
        private int pos;

        private Json(String src) {
            this.src = src;
        }

        static Object parse(String text) {
            Json p = new Json(text);
            Object v = p.value();
            p.ws();
            if (p.pos != text.length()) {
                throw new IllegalArgumentException("trailing data at position " + p.pos);
            }
            return v;
        }

        private Object value() {
            ws();
            if (pos >= src.length()) {
                throw new IllegalArgumentException("unexpected end of JSON");
            }
            char c = src.charAt(pos);
            switch (c) {
                case '{':
                    return object();
                case '[':
                    return array();
                case '"':
                    return string();
                case 't':
                    expect("true");
                    return Boolean.TRUE;
                case 'f':
                    expect("false");
                    return Boolean.FALSE;
                case 'n':
                    expect("null");
                    return null;
                default:
                    if (c == '-' || (c >= '0' && c <= '9')) {
                        return number();
                    }
                    throw new IllegalArgumentException("unexpected character '" + c + "' at " + pos);
            }
        }

        private Map<String, Object> object() {
            pos++;
            Map<String, Object> map = new LinkedHashMap<>();
            ws();
            if (peek('}')) {
                pos++;
                return map;
            }
            while (true) {
                ws();
                if (!peek('"')) {
                    throw new IllegalArgumentException("expected object key at " + pos);
                }
                String key = string();
                ws();
                if (!peek(':')) {
                    throw new IllegalArgumentException("expected ':' at " + pos);
                }
                pos++;
                map.put(key, value());
                ws();
                if (peek(',')) {
                    pos++;
                    continue;
                }
                if (peek('}')) {
                    pos++;
                    return map;
                }
                throw new IllegalArgumentException("expected ',' or '}' at " + pos);
            }
        }

        private List<Object> array() {
            pos++;
            List<Object> list = new ArrayList<>();
            ws();
            if (peek(']')) {
                pos++;
                return list;
            }
            while (true) {
                list.add(value());
                ws();
                if (peek(',')) {
                    pos++;
                    continue;
                }
                if (peek(']')) {
                    pos++;
                    return list;
                }
                throw new IllegalArgumentException("expected ',' or ']' at " + pos);
            }
        }

        private String string() {
            pos++; // opening quote
            StringBuilder sb = new StringBuilder();
            while (pos < src.length()) {
                char c = src.charAt(pos++);
                if (c == '"') {
                    return sb.toString();
                }
                if (c != '\\') {
                    sb.append(c);
                    continue;
                }
                if (pos >= src.length()) {
                    throw new IllegalArgumentException("unterminated escape");
                }
                char e = src.charAt(pos++);
                switch (e) {
                    case '"': sb.append('"'); break;
                    case '\\': sb.append('\\'); break;
                    case '/': sb.append('/'); break;
                    case 'b': sb.append('\b'); break;
                    case 'f': sb.append('\f'); break;
                    case 'n': sb.append('\n'); break;
                    case 'r': sb.append('\r'); break;
                    case 't': sb.append('\t'); break;
                    case 'u':
                        if (pos + 4 > src.length()) {
                            throw new IllegalArgumentException("invalid unicode escape");
                        }
                        sb.append((char) Integer.parseInt(src.substring(pos, pos + 4), 16));
                        pos += 4;
                        break;
                    default:
                        throw new IllegalArgumentException("invalid escape \\" + e);
                }
            }
            throw new IllegalArgumentException("unterminated string");
        }

        private Object number() {
            int start = pos;
            if (src.charAt(pos) == '-') {
                pos++;
            }
            while (pos < src.length() && Character.isDigit(src.charAt(pos))) {
                pos++;
            }
            boolean decimal = false;
            if (pos < src.length() && src.charAt(pos) == '.') {
                decimal = true;
                pos++;
                while (pos < src.length() && Character.isDigit(src.charAt(pos))) {
                    pos++;
                }
            }
            if (pos < src.length() && (src.charAt(pos) == 'e' || src.charAt(pos) == 'E')) {
                decimal = true;
                pos++;
                if (pos < src.length() && (src.charAt(pos) == '+' || src.charAt(pos) == '-')) {
                    pos++;
                }
                while (pos < src.length() && Character.isDigit(src.charAt(pos))) {
                    pos++;
                }
            }
            String raw = src.substring(start, pos);
            if (decimal) {
                return Double.parseDouble(raw);
            }
            long l = Long.parseLong(raw);
            if (l >= Integer.MIN_VALUE && l <= Integer.MAX_VALUE) {
                return (int) l;
            }
            return l;
        }

        private void ws() {
            while (pos < src.length() && Character.isWhitespace(src.charAt(pos))) {
                pos++;
            }
        }

        private boolean peek(char c) {
            return pos < src.length() && src.charAt(pos) == c;
        }

        private void expect(String word) {
            if (!src.startsWith(word, pos)) {
                throw new IllegalArgumentException("expected " + word + " at " + pos);
            }
            pos += word.length();
        }

        static String stringify(Object value) {
            StringBuilder sb = new StringBuilder();
            write(sb, value);
            return sb.toString();
        }

        private static void write(StringBuilder sb, Object value) {
            if (value == null) {
                sb.append("null");
            } else if (value instanceof Boolean || value instanceof Number) {
                sb.append(value);
            } else if (value instanceof String) {
                quote(sb, (String) value);
            } else if (value instanceof Map) {
                sb.append('{');
                boolean first = true;
                for (Map.Entry<?, ?> entry : ((Map<?, ?>) value).entrySet()) {
                    if (!first) {
                        sb.append(',');
                    }
                    first = false;
                    quote(sb, String.valueOf(entry.getKey()));
                    sb.append(':');
                    write(sb, entry.getValue());
                }
                sb.append('}');
            } else if (value instanceof Iterable) {
                sb.append('[');
                boolean first = true;
                for (Object entry : (Iterable<?>) value) {
                    if (!first) {
                        sb.append(',');
                    }
                    first = false;
                    write(sb, entry);
                }
                sb.append(']');
            } else {
                quote(sb, value.toString());
            }
        }

        private static void quote(StringBuilder sb, String value) {
            sb.append('"');
            for (int i = 0; i < value.length(); i++) {
                char c = value.charAt(i);
                switch (c) {
                    case '"': sb.append("\\\""); break;
                    case '\\': sb.append("\\\\"); break;
                    case '\b': sb.append("\\b"); break;
                    case '\f': sb.append("\\f"); break;
                    case '\n': sb.append("\\n"); break;
                    case '\r': sb.append("\\r"); break;
                    case '\t': sb.append("\\t"); break;
                    default:
                        if (c < 0x20) {
                            sb.append(String.format("\\u%04x", (int) c));
                        } else {
                            sb.append(c);
                        }
                }
            }
            sb.append('"');
        }
    }
}
