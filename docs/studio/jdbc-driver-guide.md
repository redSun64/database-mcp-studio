# JDBC 厂商驱动接入说明（受控部署版，含 H2 实测链路）

JDBC 是**可选内部适配方式**，不再作为新建数据源入口中的通用卡片。新建连接页只展示具体产品；达梦、人大金仓、IBM DB2 作为“未安装”目录项，只有部署管理员同时提供驱动预设和 JAR 后才自动变为“已安装/可用”。已有 JDBC 连接与工具引用继续保留，但旧启动参数必须先显式迁移。

## 1. 安全模型（P0/P1 修复）

- **源码配置不能覆盖运行时**：`java`、`bridgeClasspath`、`driverDir`、`driverJar` 已从 `sources.jdbc` 配置结构与表单移除；API、草稿测试、YAML 导入、已保存配置与旧发布快照出现这些字段时会被拒绝并提示管理员迁移，且拒绝发生在启动 Java 进程之前。
- **默认拒绝**：未配置驱动白名单、目标白名单或 URL 选项未授权时默认拒绝；Go 侧在启动 JVM 前完成校验，Java 桥接在 `DriverManager`/`Driver.connect` 前再次校验（纵深防御）。
- **按驱动解析并验证**：校验 `driverClass` 授权、`Driver.acceptsURL`、JDBC URL 结构、主机/嵌入目标、H2 分号选项与标准查询参数；不再只检查 URL 前缀。
- **驱动目录**：只加载 `TOOLBOX_JDBC_DRIVER_DIR` 目录内的 `*.jar`；文件名与预设均来自管理员控制文件/环境变量。
- **脱敏**：Go/Java 两侧均对密码、URL userinfo、`password=...` 错误文本脱敏。
- **调用时校验**：运行中的 Studio 在每次调试、发布构建与已发布 MCP 调用时重新校验产品安装/依赖/策略；吊销白名单后无需重新发布即可阻断下一次调用。

## 2. 部署管理员环境变量

| 变量 | 是否必需 | 说明 |
|---|---|---|
| `TOOLBOX_JDBC_JAVA` | 可选 | Java 可执行文件路径；未设置时从 `PATH` 查找 |
| `TOOLBOX_JDBC_BRIDGE_JAR` 或 `TOOLBOX_JDBC_BRIDGE_CLASSPATH` | 可选（默认查找 `jdbc-bridge/build/jdbc-bridge.jar`） | 桥接制品路径；必须存在 |
| `TOOLBOX_JDBC_DRIVER_DIR` | 必需（或使用默认 `jdbc-drivers` 目录） | 允许加载的驱动 JAR 目录 |
| `TOOLBOX_JDBC_ALLOWED_DRIVERS` | **必需** | 逗号分隔的允许驱动类（如 `org.h2.Driver`）；预设中的驱动类会自动并入 |
| `TOOLBOX_JDBC_ALLOWED_URL_PREFIXES` | **必需** | 逗号分隔的目标白名单前缀；未配置时默认拒绝 |
| `TOOLBOX_JDBC_ALLOWED_URL_OPTIONS` | 可选，默认不允许任何 URL 选项 | 逗号分隔允许的 URL 选项键（H2 `;DB_CLOSE_ON_EXIT` 与查询参数键均需列明） |
| `TOOLBOX_JDBC_PRESETS` | 可选 | JSON 预设，格式 `{"db2":{"driverClass":"...","driverJar":"x.jar"}}`，优先级高于目录内文件 |
| `<driverDir>/presets.json` | 可选 | 发行包可携带的预设清单，格式同上 |

`driverJar` 必须是驱动目录内的 `.jar` 文件名，不能包含路径或 `..`。

## 3. 构建桥接与 H2 驱动

```powershell
# Run from the repository root
powershell -NoProfile -ExecutionPolicy Bypass -File jdbc-bridge\build.ps1
New-Item -ItemType Directory -Force jdbc-drivers | Out-Null
Invoke-WebRequest `
  https://repo1.maven.org/maven2/com/h2database/h2/2.3.232/h2-2.3.232.jar `
  -OutFile jdbc-drivers/h2-2.3.232.jar
```

H2 实测环境变量示例：

```powershell
$env:TOOLBOX_JDBC_JAVA = (Get-Command java).Source
$env:TOOLBOX_JDBC_BRIDGE_JAR = "$PWD/jdbc-bridge/build/jdbc-bridge.jar"
$env:TOOLBOX_JDBC_DRIVER_DIR = "$PWD/jdbc-drivers"
$env:TOOLBOX_JDBC_ALLOWED_DRIVERS = "org.h2.Driver"
$env:TOOLBOX_JDBC_ALLOWED_URL_PREFIXES = "jdbc:h2:mem:,jdbc:h2:file:"
$env:TOOLBOX_JDBC_ALLOWED_URL_OPTIONS = "DB_CLOSE_ON_EXIT"
```

## 4. 旧版 JDBC 连接（保留与迁移）

- 已存在的安全 JDBC 源（配置仅包含 `url`、`driverClass`、`user`、`password`、`maxRows`、`readOnly`、`loginTimeoutSeconds`、`queryTimeout`）继续可用，旧工具与端点引用保留。
- 旧配置包含 `java`/`bridgeClasspath`/`driverDir`/`driverJar` 时：记录保留；列表标记 `migrationRequired`/`migrationReason`；测试、保存、导入、发布一律拒绝并提示管理员迁移。
- 管理员迁移方式：在 Studio 编辑旧连接，点击「迁移旧配置」移除旧启动参数并确认保存（API 字段 `migrateLegacyJdbc: true`），或通过管理员接口提交不含旧字段的新配置并显式确认。系统不会静默删除旧字段或静默使用部署配置执行。
- 缺少 Java/白名单/驱动目录时：记录保留并显示不可用原因；测试/发布/调用被拒绝。

## 5. 管理员预设与未安装产品

默认发行包不包含达梦、人大金仓、IBM DB2 的厂商驱动，目录中显示“未安装”，后端拒绝创建/测试/导入/发布/调用并返回：

> 当前版本未包含该驱动，请等待后续版本提供。

发行包或部署管理员同时提供以下内容后，无需修改前端会自动启用：

1. 将授权驱动 JAR 放入 `TOOLBOX_JDBC_DRIVER_DIR`（或发行包目录）；
2. 在 `<driverDir>/presets.json` 或 `TOOLBOX_JDBC_PRESETS` 配置产品预设：
   ```json
   {
     "dameng": { "driverClass": "dm.jdbc.driver.DmDriver", "driverJar": "DmJdbcDriver18.jar" },
     "kingbase": { "driverClass": "com.kingbase8.Driver", "driverJar": "kingbase8.jar" },
     "db2": { "driverClass": "com.ibm.db2.jcc.DB2Driver", "driverJar": "db2jcc.jar" }
   }
   ```
3. 将对应 `jdbc:<driver>://host:port/...` 目标前缀加入 `TOOLBOX_JDBC_ALLOWED_URL_PREFIXES`，并配置 `TOOLBOX_JDBC_ALLOWED_DRIVERS` / 选项白名单。

预设产品只暴露 `host`、`port`、`database`、`user`、`password`、`queryTimeout` 等连接字段，驱动类与 JAR 完全由管理员控制；URL 由产品适配器按固定模板构造。**达梦、人大金仓、DB2 当前均未对真实数据库实测**，目录中默认保持未安装，不宣称已支持。

## 6. 保留的通用 JDBC 产品

- `jdbc` 产品标记 `legacy=true, selectable=false`，不出现在新建连接选择器中；仅用于存量安全连接的编辑/运行/工具引用。
- 新建 `jdbc` 源（API、YAML 导入）会被后端拒绝；原有安全配置可直接测试、发布和 MCP 调用。

## 7. 容器部署

默认 `Dockerfile.studio` 不含 Java，原生产品全部可用，JDBC 产品不可用并给出原因。启用 JDBC 可选镜像：

```powershell
docker build -f Dockerfile.studio-jdbc -t toolbox-studio-jdbc .
docker run --rm -p 8080:8080 `
  -v ${PWD}/jdbc-drivers:/app/jdbc-drivers `
  -e TOOLBOX_JDBC_ALLOWED_DRIVERS=org.h2.Driver `
  -e TOOLBOX_JDBC_ALLOWED_URL_PREFIXES="jdbc:h2:mem:,jdbc:h2:file:" `
  -e TOOLBOX_JDBC_ALLOWED_URL_OPTIONS=DB_CLOSE_ON_EXIT `
  toolbox-studio-jdbc
```
