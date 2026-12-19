# JDBC 驱动目录

使用 Dockerfile.studio-jdbc 构建带 Java 和桥接程序的镜像。将命名卷挂载到 `/data`，元数据库位于 `/data/toolbox-studio.db`，驱动位于 `/data/drivers`。绑定宿主机目录时须预先创建 drivers 子目录并允许 UID 10001 写入。升级旧部署时继续用 --studio-db-dsn 和 TOOLBOX_JDBC_DRIVER_DIR 指向原有挂载路径，保留原主密钥。

管理员在「数据源 → 新建连接 → 可安装」选择产品并确认。服务从 Maven Central 下载指定版本，校验 SHA-256 后原子写入，实例内所有工作空间共享。原生适配器随程序预装。离线部署可预放 DmJdbcDriver18-8.1.3.140.jar、kingbase8-9.0.1.jre7.jar 或 jcc-11.5.9.0.jar，文件名须完全一致。手动指定的预设优先。

部署时设置 TOOLBOX_JDBC_ALLOWED_URL_PREFIXES，例如 `jdbc:db2://db2.internal:50000/`，多个目标用逗号分隔。未配置时可以安装，但连接受限。轻量镜像需要另行提供 Java 和桥接程序。


将允许加载的 JDBC 厂商驱动 JAR 放在此目录（或通过 `TOOLBOX_JDBC_DRIVER_DIR` 指定其他目录）。

- 驱动 JAR 不提交到仓库（见 `.gitignore`）。
- H2 下载地址：
  `https://repo1.maven.org/maven2/com/h2database/h2/2.3.232/h2-2.3.232.jar`
- 仅允许加载本目录下的 `.jar` 文件；预置驱动类自动授权，通用 JDBC 需配置 `TOOLBOX_JDBC_ALLOWED_DRIVERS`。所有连接均需配置 `TOOLBOX_JDBC_ALLOWED_URL_PREFIXES`（必需，默认拒绝）与可选的 `TOOLBOX_JDBC_ALLOWED_URL_OPTIONS`。
- 具体产品的管理员预设可放在本目录 `presets.json` 或 `TOOLBOX_JDBC_PRESETS`（例如 `{"db2":{"driverClass":"...","driverJar":"..."}}`）；可覆盖默认驱动映射。
