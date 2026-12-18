# JDBC 驱动目录

将允许加载的 JDBC 厂商驱动 JAR 放在此目录（或通过 `TOOLBOX_JDBC_DRIVER_DIR` 指定其他目录）。

- 驱动 JAR 不提交到仓库（见 `.gitignore`）。
- H2 下载地址：
  `https://repo1.maven.org/maven2/com/h2database/h2/2.3.232/h2-2.3.232.jar`
- 仅允许加载本目录下的 `.jar` 文件；需在部署环境配置 `TOOLBOX_JDBC_ALLOWED_DRIVERS`、`TOOLBOX_JDBC_ALLOWED_URL_PREFIXES`（必需，默认拒绝）与可选的 `TOOLBOX_JDBC_ALLOWED_URL_OPTIONS`。
- 具体产品的管理员预设可放在本目录 `presets.json` 或 `TOOLBOX_JDBC_PRESETS`（例如 `{"db2":{"driverClass":"...","driverJar":"..."}}`）；默认发行包不包含达梦、人大金仓、DB2 驱动。
- 达梦、人大金仓等厂商驱动接入方式相同，但需自行获取授权驱动并完成实库验证。
