package daemon

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pelletier/go-toml/v2"
)

// Config 是 $PAIR_HOME/config.toml 中常驻进程的配置. 常驻进程启动时读取; 工作台修改设置时就地生效并写回,
// 手动编辑后需重启常驻进程.
type Config struct {
	// Host 是工作台的监听地址, 默认 127.0.0.1.
	Host string `toml:"host"`
	// Auth 开启工作台认证: 地址需附带一次性令牌, 换取会话 Cookie 后才能访问. 监听非回环地址时始终开启.
	Auth bool `toml:"auth"`
}

// defaultHost 是工作台的默认监听地址.
const defaultHost = "127.0.0.1"

// ConfigPath 返回常驻进程配置文件的路径.
func ConfigPath(home string) string {
	return filepath.Join(home, "config.toml")
}

// LoadConfig 读取常驻进程配置, 文件不存在时使用默认值.
func LoadConfig(home string) (Config, error) {
	c := Config{Host: defaultHost}
	data, err := os.ReadFile(ConfigPath(home))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		d := toml.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		err = d.Decode(&c)
	}
	if err != nil {
		return c, fmt.Errorf("常驻进程配置 %s 无效：%w。\n修复操作：按 `host = \"127.0.0.1\"` 与 `auth = false` 的格式修正该文件后执行 `pair serve`", ConfigPath(home), err)
	}
	if c.Host == "" {
		c.Host = defaultHost
	}
	return c, nil
}

// Loopback 报告监听地址是否只有本机可达.
func (c Config) Loopback() bool {
	if c.Host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(c.Host)
	return err == nil && addr.IsLoopback()
}

// Authenticated 报告工作台是否需要认证: 显式开启, 或监听的地址其他机器可达.
func (c Config) Authenticated() bool {
	return c.Auth || !c.Loopback()
}

// baseURL 返回端口上工作台的根地址. 监听全部网卡时给出本机地址, 在其他机器上访问时换成本机的局域网地址或主机名.
func (c Config) baseURL(port int) string {
	host := c.Host
	if addr, err := netip.ParseAddr(host); err == nil && addr.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}
