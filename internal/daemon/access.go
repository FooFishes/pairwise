package daemon

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// access 是工作台的访问设置与 TCP 监听. 工作台修改设置时就地替换监听与校验规则, 不重启常驻进程,
// 等待中的请求与已打开的项目不受影响. 端口在常驻进程生命周期内不变: 会话 Cookie 名与 daemon.json 都依赖它.
type access struct {
	home string
	port int
	// auth 始终加载, 关闭认证再开启时已有的会话继续有效.
	auth *auth

	// mu 串行化设置的修改并保护 ln.
	mu  sync.Mutex
	ln  net.Listener
	cfg atomic.Pointer[Config]
}

func newAccess(home string, cfg Config, ln net.Listener) (*access, error) {
	port := ln.Addr().(*net.TCPAddr).Port
	a := &access{
		home: home,
		port: port,
		auth: &auth{
			cookie: fmt.Sprintf("pair_session_%d", port),
			path:   filepath.Join(home, "sessions.json"),
			tokens: map[string]time.Time{},
		},
		ln: ln,
	}
	if err := a.auth.load(); err != nil {
		return nil, err
	}
	a.cfg.Store(&cfg)
	return a, nil
}

// config 返回当前生效的设置.
func (a *access) config() Config { return *a.cfg.Load() }

// base 返回当前的工作台根地址.
func (a *access) base() string { return a.config().baseURL(a.port) }

// serve 在当前监听上提供服务. 监听因修改设置被替换时转到新的监听, 其他原因结束时返回.
func (a *access) serve(srv *http.Server) error {
	a.mu.Lock()
	ln := a.ln
	a.mu.Unlock()
	for {
		err := srv.Serve(ln)
		// 替换监听期间持有 mu, 这里取到的已是替换后的结果.
		a.mu.Lock()
		next := a.ln
		a.mu.Unlock()
		if next == ln {
			return err
		}
		ln = next
	}
}

func (a *access) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = a.ln.Close()
}

// update 应用并保存新的设置. 监听地址变化时在同一端口上重新监听, 失败时恢复原监听且不改动配置文件.
func (a *access) update(cfg Config) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.config()
	if cfg.Host != old.Host {
		if err := a.rebind(cfg.Host, old.Host); err != nil {
			return err
		}
	}
	if err := writeConfig(a.home, cfg); err != nil {
		if cfg.Host != old.Host {
			_ = a.rebind(old.Host, cfg.Host)
		}
		return err
	}
	a.cfg.Store(&cfg)
	return nil
}

// rebind 把监听从 from 换到 host, 调用方持有 mu. 先关闭再监听: 同一端口上的通配地址与具体地址在部分系统上不能共存.
// 已建立的连接不随监听关闭, 由 guard 按新规则校验之后的请求.
func (a *access) rebind(host, from string) error {
	_ = a.ln.Close()
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(a.port)))
	if err == nil {
		a.ln = ln
		return nil
	}
	back, berr := net.Listen("tcp", net.JoinHostPort(from, strconv.Itoa(a.port)))
	if berr != nil {
		// 原地址也无法恢复时工作台不再可达, serve 随之返回, 常驻进程退出并在下次使用时重新拉起.
		slog.Error("恢复工作台监听失败", "host", from, "err", berr)
		return fmt.Errorf("无法在 %s 上监听工作台，恢复原监听也失败：%w", host, errors.Join(err, berr))
	}
	a.ln = back
	return fmt.Errorf("无法在 %s 上监听工作台端口 %d：%w。\n修复操作：填写本机网卡上的地址，或填写 0.0.0.0 监听全部网卡", host, a.port, err)
}

// loginURL 返回工作台地址; 需要认证时附带一次性令牌.
func (a *access) loginURL() (string, bool) {
	u, authenticated := a.base()+"/", a.config().Authenticated()
	if authenticated {
		u += "?token=" + a.auth.issue()
	}
	return u, authenticated
}

// urls 返回其他设备访问工作台可用的地址. 只监听回环地址时为空; 监听全部网卡时列出各网卡的地址.
func (a *access) urls() []string {
	cfg := a.config()
	if cfg.Loopback() {
		return nil
	}
	addr, err := netip.ParseAddr(cfg.Host)
	if err != nil || !addr.IsUnspecified() {
		return []string{a.base()}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var urls []string
	for _, ifc := range ifaces {
		// 点对点网卡多为 VPN 或代理的隧道, 其他设备无法经它访问.
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		ifaddrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, ia := range ifaddrs {
			n, ok := ia.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP)
			ip = ip.Unmap()
			// 0.0.0.0 只接受 IPv4; 链路本地地址需要带网卡名, 不适合直接打开.
			if !ok || ip.IsLinkLocalUnicast() || addr.Is4() && !ip.Is4() {
				continue
			}
			urls = append(urls, "http://"+net.JoinHostPort(ip.String(), strconv.Itoa(a.port)))
		}
	}
	return urls
}

// reachable 报告浏览器经 host (请求的 Host 头) 能否继续访问改为按 cfg 监听的工作台: 监听全部网卡, 或浏览器用的正是新地址.
// 回环地址之间也不互通, 例如 localhost 可能解析到 ::1, 而新监听只在 127.0.0.1 上.
func (a *access) reachable(host string, cfg Config) bool {
	name, _, err := net.SplitHostPort(host)
	if err != nil {
		return false
	}
	if addr, err := netip.ParseAddr(cfg.Host); err == nil && addr.IsUnspecified() {
		return true
	}
	return name == cfg.Host
}

// writeConfig 保存常驻进程配置. 临时文件写完后重命名, 中途失败不留下半个文件.
func writeConfig(home string, cfg Config) error {
	data, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(home, ".config-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), ConfigPath(home))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
