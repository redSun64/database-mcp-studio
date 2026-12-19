package jdbc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// UninstalledMessage is returned by every entry point when a product's driver
// was not shipped in the current distribution package.
const UninstalledMessage = "当前版本未包含该驱动，请等待后续版本提供。"

var driverClassPattern = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$.]*$`)

// Preset describes an administrator-installed JDBC driver preset for a
// specific product (for example Dameng, Kingbase or DB2). DriverJar is a file
// name inside the administrator-controlled driver directory.
type Preset struct {
	DriverClass string `json:"driverClass"`
	DriverJar   string `json:"driverJar"`
}

// Deployment is the administrator-controlled JDBC runtime configuration.
// Source configurations can never override these values.
type Deployment struct {
	Java              string
	BridgeClasspath   string
	DriverDir         string
	AllowedDrivers    []string
	AllowedTargets    []string // URL prefixes; default deny when empty
	AllowedURLOptions []string
	Presets           map[string]Preset
}

func executableDir() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	return "."
}

func resolveDriverDir() (string, error) {
	candidates := []string{}
	if v := strings.TrimSpace(os.Getenv("TOOLBOX_JDBC_DRIVER_DIR")); v != "" {
		candidates = append(candidates, v)
	} else {
		candidates = append(candidates,
			filepath.Join("jdbc-drivers"),
			filepath.Join(executableDir(), "jdbc-drivers"),
		)
	}
	for _, candidate := range candidates {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			return abs, nil
		}
	}
	return "", fmt.Errorf("JDBC 驱动目录不存在（设置 TOOLBOX_JDBC_DRIVER_DIR）")
}

func resolveJava() (string, error) {
	java := strings.TrimSpace(os.Getenv("TOOLBOX_JDBC_JAVA"))
	if java == "" {
		found, err := exec.LookPath("java")
		if err != nil {
			return "", errors.New("未检测到 Java 运行时（可设置 TOOLBOX_JDBC_JAVA 或安装 Java 21+）")
		}
		java = found
	}
	if abs, err := filepath.Abs(java); err == nil {
		if _, statErr := os.Stat(abs); statErr == nil {
			return abs, nil
		}
	}
	if found, err := exec.LookPath(java); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("JDBC Java 运行时不可用: %s", java)
}

func resolveBridgeClasspath() (string, error) {
	classpath := strings.TrimSpace(os.Getenv("TOOLBOX_JDBC_BRIDGE_CLASSPATH"))
	if classpath == "" {
		classpath = strings.TrimSpace(os.Getenv("TOOLBOX_JDBC_BRIDGE_JAR"))
	}
	if classpath == "" {
		candidates := []string{
			filepath.Join("jdbc-bridge", "build", "jdbc-bridge.jar"),
			filepath.Join("jdbc-bridge", "out"),
			filepath.Join(executableDir(), "jdbc-bridge.jar"),
			filepath.Join(executableDir(), "jdbc-bridge", "jdbc-bridge.jar"),
			filepath.Join(executableDir(), "jdbc-bridge", "out"),
		}
		for _, candidate := range candidates {
			if _, err := os.Stat(candidate); err == nil {
				classpath = candidate
				break
			}
		}
	}
	if classpath == "" {
		return "", errors.New("未找到 JDBC 桥接制品（构建 jdbc-bridge 或设置 TOOLBOX_JDBC_BRIDGE_JAR）")
	}
	for _, entry := range filepath.SplitList(classpath) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if _, err := os.Stat(entry); err != nil {
			return "", fmt.Errorf("JDBC 桥接 classpath 不存在: %s", entry)
		}
	}
	return classpath, nil
}

func splitListEnv(name string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key := strings.ToLower(item)
		if !seen[key] {
			seen[key] = true
			out = append(out, item)
		}
	}
	return out
}

// LoadPresets reads administrator presets from driverDir/presets.json and the
// TOOLBOX_JDBC_PRESETS JSON override. It does not start any process.
func LoadPresets(driverDir string) (map[string]Preset, error) {
	merged := map[string]Preset{}
	load := func(raw []byte) error {
		var items map[string]Preset
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
		for id, preset := range items {
			id = strings.ToLower(strings.TrimSpace(id))
			preset.DriverClass = strings.TrimSpace(preset.DriverClass)
			preset.DriverJar = strings.TrimSpace(preset.DriverJar)
			if id == "" {
				return fmt.Errorf("JDBC 预设产品 ID 不能为空")
			}
			if !driverClassPattern.MatchString(preset.DriverClass) {
				return fmt.Errorf("JDBC 预设 %s 的驱动类名无效", id)
			}
			if preset.DriverJar == "" || filepath.Base(preset.DriverJar) != preset.DriverJar ||
				strings.Contains(preset.DriverJar, "..") || !strings.HasSuffix(strings.ToLower(preset.DriverJar), ".jar") {
				return fmt.Errorf("JDBC 预设 %s 的驱动文件名无效（必须是驱动目录内的 .jar 文件）", id)
			}
			merged[id] = preset
		}
		return nil
	}
	if driverDir != "" {
		presetFile := filepath.Join(driverDir, "presets.json")
		if raw, err := os.ReadFile(presetFile); err == nil {
			if err := load(raw); err != nil {
				return nil, fmt.Errorf("解析 %s 失败: %w", presetFile, err)
			}
		}
	}
	if raw := strings.TrimSpace(os.Getenv("TOOLBOX_JDBC_PRESETS")); raw != "" {
		if err := load([]byte(raw)); err != nil {
			return nil, fmt.Errorf("解析 TOOLBOX_JDBC_PRESETS 失败: %w", err)
		}
	}
	addInstalledDrivers(driverDir, merged)
	return merged, nil
}

// ResolveDeployment reads and validates administrator-controlled JDBC
// settings. It never starts a process; invalid or missing security settings
// fail closed.
func ResolveDeployment() (Deployment, error) {
	var d Deployment
	java, err := resolveJava()
	if err != nil {
		return d, err
	}
	classpath, err := resolveBridgeClasspath()
	if err != nil {
		return d, err
	}
	driverDir, err := resolveDriverDir()
	if err != nil {
		return d, err
	}
	presets, err := LoadPresets(driverDir)
	if err != nil {
		return d, err
	}
	allowedDrivers := splitListEnv("TOOLBOX_JDBC_ALLOWED_DRIVERS")
	for _, preset := range presets {
		found := false
		for _, existing := range allowedDrivers {
			if existing == preset.DriverClass {
				found = true
				break
			}
		}
		if !found {
			allowedDrivers = append(allowedDrivers, preset.DriverClass)
		}
	}
	if len(allowedDrivers) == 0 {
		return d, errors.New("未配置允许的 JDBC 驱动白名单（TOOLBOX_JDBC_ALLOWED_DRIVERS）")
	}
	allowedTargets := splitListEnv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES")
	if len(allowedTargets) == 0 {
		return d, errors.New("未配置允许的 JDBC 连接目标白名单（TOOLBOX_JDBC_ALLOWED_URL_PREFIXES）")
	}
	// Optional extra target allowlist entries are matched against derived
	// driver targets; both configured lists must be satisfied when present.
	d = Deployment{
		Java:              java,
		BridgeClasspath:   classpath,
		DriverDir:         driverDir,
		AllowedDrivers:    allowedDrivers,
		AllowedTargets:    allowedTargets,
		AllowedURLOptions: splitListEnv("TOOLBOX_JDBC_ALLOWED_URL_OPTIONS"),
		Presets:           presets,
	}
	return d, nil
}

// ValidateForConnection validates driver, URL target prefix, parsed structure
// and URL options before any JVM process is started.
func (d Deployment) ValidateForConnection(driverClass, jdbcURL string) error {
	driverClass = strings.TrimSpace(driverClass)
	jdbcURL = strings.TrimSpace(jdbcURL)
	if !driverClassPattern.MatchString(driverClass) {
		return errors.New("JDBC 驱动类名无效")
	}
	allowedDriver := false
	for _, item := range d.AllowedDrivers {
		if item == driverClass {
			allowedDriver = true
			break
		}
	}
	if !allowedDriver {
		return fmt.Errorf("JDBC 驱动类 %q 未经部署管理员授权", driverClass)
	}
	if !strings.HasPrefix(strings.ToLower(jdbcURL), "jdbc:") {
		return errors.New("JDBC URL 必须以 jdbc: 开头")
	}
	if len(jdbcURL) > 4096 {
		return errors.New("JDBC URL 过长")
	}
	for _, r := range jdbcURL {
		if r < 0x20 || r == 0x7f {
			return errors.New("JDBC URL 不允许包含控制字符")
		}
	}
	if err := d.validateURLTarget(jdbcURL); err != nil {
		return err
	}
	if err := d.validateURLOptions(jdbcURL); err != nil {
		return err
	}
	if len(d.Presets) > 0 {
		// preset driver classes are authorized by deployment presets.
	}
	return nil
}

func (d Deployment) validateURLTarget(jdbcURL string) error {
	// Compare complete targets without options. A bare authority grants
	// access to databases on that exact host and port.
	base := jdbcURL
	if i := strings.IndexAny(base, ";?"); i >= 0 {
		base = base[:i]
	}
	network := ""
	if _, rest, ok := strings.Cut(base, "://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		if host == "" || strings.ContainsAny(host, "@,#") {
			return errors.New("invalid JDBC authority")
		}
		network = base[:len(base)-len(rest)+len(host)]
	}
	matched := false
	for _, prefix := range d.AllowedTargets {
		if prefix == "" {
			continue
		}
		embedded := prefix == "jdbc:h2:mem:" || prefix == "jdbc:h2:file:"
		if base == prefix || (embedded && strings.HasPrefix(base, prefix)) ||
			(network != "" && (prefix == network || prefix == network+"/")) {
			matched = true
			break
		}
	}
	if !matched {
		return errors.New("JDBC 连接目标不在部署管理员允许的白名单内")
	}
	// Parse beyond the prefix check: require a well-formed jdbc:<driver>:... URL.
	body := jdbcURL[len("jdbc:"):]
	colon := strings.IndexByte(body, ':')
	if colon <= 0 {
		return errors.New("JDBC URL 缺少驱动子协议")
	}
	subprotocol := strings.ToLower(strings.TrimSpace(body[:colon]))
	if subprotocol == "" || strings.ContainsAny(subprotocol, " /\\") {
		return errors.New("JDBC URL 驱动子协议无效")
	}
	rest := body[colon+1:]
	if rest == "" {
		return errors.New("JDBC URL 缺少连接目标")
	}
	if strings.HasPrefix(rest, "//") {
		authority := rest[2:]
		if end := strings.IndexAny(authority, "/?;"); end >= 0 {
			authority = authority[:end]
		}
		if authority == "" {
			return errors.New("JDBC URL 缺少主机地址")
		}
		u, err := url.Parse("tcp://" + authority)
		if err != nil || u.Hostname() == "" {
			return errors.New("JDBC URL 主机地址无效")
		}
		if strings.ContainsAny(u.Hostname(), " \t\r\n/\\") {
			return errors.New("JDBC URL 主机地址无效")
		}
		return nil
	}
	// Embedded/file/memory targets: require non-empty path and no traversal.
	target := rest
	if idx := strings.IndexAny(target, ";?"); idx >= 0 {
		target = target[:idx]
	}
	if strings.TrimSpace(target) == "" {
		return errors.New("JDBC URL 缺少连接目标")
	}
	if strings.Contains(target, "..") && (strings.Contains(target, "/../") || strings.Contains(target, "\\..\\") || strings.HasSuffix(target, "/..")) {
		return errors.New("JDBC URL 目标路径无效")
	}
	return nil
}

func (d Deployment) validateURLOptions(jdbcURL string) error {
	allowed := map[string]bool{}
	for _, item := range d.AllowedURLOptions {
		allowed[strings.ToLower(strings.TrimSpace(item))] = true
	}
	var optionKeys []string
	// Query string options.
	if q := strings.IndexByte(jdbcURL, '?'); q >= 0 {
		query := jdbcURL[q+1:]
		for _, pair := range strings.Split(query, "&") {
			if pair == "" {
				continue
			}
			key := pair
			if eq := strings.IndexByte(key, '='); eq >= 0 {
				key = key[:eq]
			}
			if decoded, err := url.QueryUnescape(key); err == nil {
				key = decoded
			}
			optionKeys = append(optionKeys, strings.TrimSpace(key))
		}
	}
	// H2-style semicolon options after the database/path portion.
	withoutQuery := jdbcURL
	if q := strings.IndexByte(withoutQuery, '?'); q >= 0 {
		withoutQuery = withoutQuery[:q]
	}
	for _, segment := range strings.Split(withoutQuery, ";")[1:] {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		key := segment
		if eq := strings.IndexByte(key, '='); eq >= 0 {
			key = key[:eq]
		}
		optionKeys = append(optionKeys, strings.TrimSpace(key))
	}
	for _, key := range optionKeys {
		if key == "" {
			return errors.New("JDBC URL 包含无效选项")
		}
		if !allowed[strings.ToLower(key)] {
			return fmt.Errorf("JDBC URL 选项 %q 未经部署管理员授权", key)
		}
	}
	return nil
}

// PresetStatus reports installation and runtime readiness for a preset-backed
// product. installed means the preset manifest + driver jar were delivered;
// available means the JVM, bridge and allowlists are also ready.
func PresetStatus(productID string) (installed bool, available bool, reason string) {
	driverDir, dirErr := resolveDriverDir()
	if dirErr != nil {
		return false, false, UninstalledMessage
	}
	presets, err := LoadPresets(driverDir)
	if err != nil {
		return false, false, UninstalledMessage
	}
	preset, ok := presets[strings.ToLower(strings.TrimSpace(productID))]
	if !ok {
		return false, false, UninstalledMessage
	}
	jarPath := filepath.Join(driverDir, preset.DriverJar)
	info, err := os.Stat(jarPath)
	if err != nil || info.IsDir() {
		return false, false, UninstalledMessage
	}
	d, err := ResolveDeployment()
	if err != nil {
		return true, false, err.Error()
	}
	// The preset driver is authorized by manifest; its jar must be in driver dir.
	_ = d
	return true, true, ""
}

// DeploymentStatus reports whether the generic JDBC adapter can run under the
// current administrator configuration.
func DeploymentStatus() (bool, string) {
	if _, err := ResolveDeployment(); err != nil {
		return false, err.Error()
	}
	return true, ""
}

// PresetsAvailable returns installed preset product IDs (manifest + jar).
func PresetsAvailable() []string {
	driverDir, err := resolveDriverDir()
	if err != nil {
		return nil
	}
	presets, err := LoadPresets(driverDir)
	if err != nil {
		return nil
	}
	var out []string
	for id, preset := range presets {
		if info, statErr := os.Stat(filepath.Join(driverDir, preset.DriverJar)); statErr == nil && !info.IsDir() {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// DriverClassForPreset returns the administrator-preset driver class for a
// product. User configuration can never supply or override it.
func DriverClassForPreset(productID string) (string, error) {
	driverDir, err := resolveDriverDir()
	if err != nil {
		return "", err
	}
	presets, err := LoadPresets(driverDir)
	if err != nil {
		return "", err
	}
	preset, ok := presets[strings.ToLower(strings.TrimSpace(productID))]
	if !ok {
		return "", errors.New(UninstalledMessage)
	}
	if info, statErr := os.Stat(filepath.Join(driverDir, preset.DriverJar)); statErr != nil || info.IsDir() {
		return "", errors.New(UninstalledMessage)
	}
	return preset.DriverClass, nil
}
