# Database MCP Studio JDBC bridge

Optional Java 21+ bridge used by the `jdbc` Studio product. It owns one JDBC
connection per process and speaks line-delimited JSON over stdin/stdout
(`open`, `query`, `schema`, `cancel`, `close`).

Build:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File build.ps1
# or: sh build.sh
```

Output: `build/jdbc-bridge.jar`.

All launch and security settings are deployment-admin controlled via env:
`TOOLBOX_JDBC_DRIVER_DIR`, required `TOOLBOX_JDBC_ALLOWED_DRIVERS`, required
`TOOLBOX_JDBC_ALLOWED_URL_PREFIXES`, optional `TOOLBOX_JDBC_ALLOWED_URL_OPTIONS`
and `TOOLBOX_JDBC_PRESETS` / `driverDir/presets.json`. Missing allowlists fail
closed. Requests containing driverJar/driverDir/java/bridgeClasspath overrides
are rejected. See `docs/studio/jdbc-driver-guide.md`.
