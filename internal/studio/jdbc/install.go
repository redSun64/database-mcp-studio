package jdbc

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type artifact struct {
	group, name, version, class, digest string
}

var drivers = map[string]artifact{
	"dameng":   {"com/dameng", "DmJdbcDriver18", "8.1.3.140", "dm.jdbc.driver.DmDriver", "9af4ff4d6ed15948507f528a18ab9b7196b3600d9169ad7998c19869031a3c6f"},
	"kingbase": {"cn/com/kingbase", "kingbase8", "9.0.1.jre7", "com.kingbase8.Driver", "fea8c73c69b593910c11675e3bc76e8b120678c00e33966650d7e130cf748199"},
	"db2":      {"com/ibm/db2", "jcc", "11.5.9.0", "com.ibm.db2.jcc.DB2Driver", "3d7ddbfe04b63cc349fe6cc7f5aaf92cf21a1a11dd57225298aa716f9f4ecda4"},
}

func (a artifact) filename() string { return a.name + "-" + a.version + ".jar" }

func InstallVersion(id string) string { return drivers[id].version }

// Explicit administrator mappings always take precedence over managed drivers.
func addInstalledDrivers(dir string, presets map[string]Preset) {
	if dir == "" {
		return
	}
	for id, a := range drivers {
		if _, exists := presets[id]; exists {
			continue
		}
		if info, err := os.Lstat(filepath.Join(dir, a.filename())); err == nil && info.Mode().IsRegular() {
			presets[id] = Preset{DriverClass: a.class, DriverJar: a.filename()}
		}
	}
}

var installLock sync.Mutex

func Install(ctx context.Context, id string) error {
	a, ok := drivers[id]
	if !ok {
		return errors.New("该产品没有可安装的驱动")
	}
	if !installLock.TryLock() {
		return errors.New("正在安装驱动，请稍后重试")
	}
	defer installLock.Unlock()
	dir, err := resolveDriverDir()
	if err != nil {
		return err
	}
	presets, err := LoadPresets(dir)
	if err != nil {
		return err
	}
	if preset, exists := presets[id]; exists {
		if preset.DriverJar != a.filename() || preset.DriverClass != a.class {
			return errors.New("该驱动由部署管理员管理")
		}
		if installed, _, _ := PresetStatus(id); installed {
			return nil
		}
	}
	url := "https://repo.maven.apache.org/maven2/" + a.group + "/" + a.name + "/" + a.version + "/" + a.filename()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("无法访问 Maven Central，请检查服务器网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败，Maven Central HTTP %d", resp.StatusCode)
	}
	return a.publish(dir, resp.Body)
}

func (a artifact) publish(dir string, body io.Reader) error {
	tmp, err := os.CreateTemp(dir, ".driver-*")
	if err != nil {
		return fmt.Errorf("驱动目录不可写: %w", err)
	}
	defer os.Remove(tmp.Name())
	hash := sha256.New()
	const limit = 64 << 20
	size, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(body, limit+1))
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if size > limit || fmt.Sprintf("%x", hash.Sum(nil)) != a.digest {
		return errors.New("驱动文件校验失败")
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, a.filename()))
}
