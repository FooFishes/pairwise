// Package daemon 运行用户级常驻进程.
//
// 常驻进程按用户唯一, 不属于任何项目: 项目登记在 $PAIR_HOME 中, 作为请求里的数据按需打开.
// 同一套 HTTP 处理逻辑同时监听私有的 Unix Domain Socket (供 CLI 与 MCP, 不做访问校验)
// 与固定 TCP 端口 (供工作台, 校验 Host 与 Origin, 按配置校验会话). RPC 走 Connect,
// 事件流是独立的 SSE 端点 GET /events, 工作台静态资源由 web 包内嵌.
package daemon

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/gofrs/flock"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/gen/pair/v1/pairv1connect"
)

// Service 是常驻进程托管的单个项目的业务实现, 由 core.Workspace 提供.
type Service interface {
	pairv1connect.PairServiceHandler
	// Subscribe 订阅此后追加的事件, cancel 后通道关闭.
	Subscribe() (events <-chan *pairv1.Event, cancel func())
	// EventsSince 返回序号大于 seq 的已持久化事件.
	EventsSince(seq int64) ([]*pairv1.Event, error)
	// Reload 在 .pair/ 文件变化后重建索引, 从不写回文件.
	Reload(ctx context.Context)
	// BranchChanged 在 HEAD 变化后按新分支重建索引.
	BranchChanged(ctx context.Context)
	// SetUIURL 告知项目在工作台中的地址 (不含令牌), 供输出提示使用.
	SetUIURL(url string)
	Close() error
}

// NewService 打开 root 处的工作树, 由 core 包注册, 避免 daemon 反向依赖 core 的具体实现.
type NewService func(ctx context.Context, root string) (Service, error)

// Info 是 $PAIR_HOME/daemon.json 中记录的运行信息.
type Info struct {
	PID         int    `json:"pid"`
	Socket      string `json:"socket"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
	Version     string `json:"version"`
	StartedAt   int64  `json:"started_at"`
}

// ErrShutdown 是常驻进程关闭时请求上下文的取消原因, 用来与客户端断开区分.
var ErrShutdown = errors.New("常驻进程正在关闭")

// Version 由构建时 -ldflags 注入.
var Version = "dev"

const (
	// HomeEnv 指定常驻进程的用户级目录, 默认为 ~/.pairwise.
	HomeEnv = "PAIR_HOME"
	// PortEnv 指定工作台端口, 0 表示随机端口.
	PortEnv = "PAIR_PORT"
	// DefaultPort 是工作台的默认端口: 地址固定, 工作台才能长期开着或收藏.
	DefaultPort = 7247
)

// Home 返回常驻进程的用户级目录, 其中存放项目登记、工作台会话、运行信息、文件锁与日志.
func Home() (string, error) {
	if dir := os.Getenv(HomeEnv); dir != "" {
		return filepath.Abs(dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("无法确定用户主目录：%w。\n修复操作：执行 `export %s=<目录>` 指定常驻进程的数据目录后重试", err, HomeEnv)
	}
	return filepath.Join(home, ".pairwise"), nil
}

// SocketPath 返回常驻进程的 Unix Socket 路径: 运行目录 ($PAIR_RUNTIME_DIR, 其次 $XDG_RUNTIME_DIR,
// 再次系统临时目录) 下每用户私有目录中的 <home 路径 SHA-256 前 16 位>.sock.
// 私有目录不存在时以 0700 创建, 已存在时必须通过 checkPrivate.
func SocketPath(home string) (string, error) {
	runtime := cmp.Or(os.Getenv("PAIR_RUNTIME_DIR"), os.Getenv("XDG_RUNTIME_DIR"), os.TempDir())
	dir := filepath.Join(runtime, userDir)
	sum := sha256.Sum256([]byte(home))
	sock := filepath.Join(dir, hex.EncodeToString(sum[:8])+".sock")
	// sun_path 还要容纳结尾的空字符.
	if limit := len(syscall.RawSockaddrUnix{}.Path); len(sock) >= limit {
		return "", fmt.Errorf("常驻进程的 Socket 路径 %s 长 %d 字节，含结尾空字符后超出系统上限 %d 字节。\n修复操作：执行 `export PAIR_RUNTIME_DIR=/tmp` 改用更短的运行目录后重试",
			sock, len(sock), limit)
	}
	// 运行目录可以尚不存在; 私有目录位置上已有的任何东西 (文件、符号链接) 都交给 checkPrivate 判断.
	err := os.MkdirAll(runtime, 0o700)
	if err == nil {
		err = os.Mkdir(dir, 0o700)
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("无法创建 Socket 目录 %s：%w。\n修复操作：执行 `export PAIR_RUNTIME_DIR=$HOME/.cache/pair` 改用当前用户可写的运行目录后重试", dir, err)
	}
	if err := checkPrivate(dir); err != nil {
		return "", err
	}
	return sock, nil
}

// InfoPath 返回 daemon.json 的路径.
func InfoPath(home string) string {
	return filepath.Join(home, "daemon.json")
}

// LockPath 返回保证每个 home 只有一个常驻进程的文件锁路径.
func LockPath(home string) string {
	return filepath.Join(home, "daemon.lock")
}

// LogPath 返回后台拉起的常驻进程的日志路径.
func LogPath(home string) string {
	return filepath.Join(home, "daemon.log")
}

// ReadInfo 读取运行信息.
func ReadInfo(home string) (*Info, error) {
	data, err := os.ReadFile(InfoPath(home))
	if err != nil {
		return nil, err
	}
	info := new(Info)
	if err := json.Unmarshal(data, info); err != nil {
		return nil, err
	}
	return info, nil
}

// Fingerprint 返回当前可执行文件的构建指纹(大小与修改时间), 用于发现二进制已更新.
// 进程内首次调用时计算并缓存, 因此常驻进程报告的始终是它启动时的二进制.
func Fingerprint() string {
	return fingerprint()
}

var fingerprint = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", fi.Size(), fi.ModTime().UnixNano())
})

// Run 在前台运行常驻进程, 直到 ctx 结束或收到 Shutdown. 已有实例持有文件锁时立即返回错误.
func Run(ctx context.Context, newService NewService) error {
	fp := Fingerprint()
	home, err := Home()
	if err != nil {
		return err
	}
	// 目录中有工作台会话, 只对当前用户开放.
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	lock := flock.New(LockPath(home))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("常驻进程已在运行")
	}
	// 释放锁放在最后: 锁一旦释放就可能有新实例启动, 此前必须已关闭全部项目.
	defer func() { _ = lock.Unlock() }()
	// 崩溃残留的运行信息指向已失效的 pid 与 socket, 拿到锁后立即清除.
	if err := os.Remove(InfoPath(home)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	sock, err := SocketPath(home)
	if err != nil {
		return err
	}
	// 崩溃残留的 socket 文件会使监听失败.
	if err := os.Remove(sock); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// socket 位于私有目录中, 由目录权限隔离其他用户; UnixListener 关闭时自动删除 socket 文件.
	unixLn, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	defer unixLn.Close()
	cfg, err := LoadConfig(home)
	if err != nil {
		return err
	}
	tcpLn, err := listenTCP(home, cfg.Host)
	if err != nil {
		return err
	}
	acc, err := newAccess(home, cfg, tcpLn)
	if err != nil {
		tcpLn.Close()
		return err
	}
	defer acc.close()

	// baseCtx 在关闭时以 ErrShutdown 取消, 结束 SSE、阻塞等待与各项目的文件监听.
	// 它不继承 ctx 的取消, 使请求能凭取消原因区分常驻进程关闭与客户端断开.
	baseCtx, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	defer cancel(ErrShutdown)
	startedAt := time.Now()
	hub, err := newHub(baseCtx, home, acc, startedAt, newService)
	if err != nil {
		return err
	}
	handler := newHandler(hub, acc)

	info, err := json.Marshal(Info{
		PID:         os.Getpid(),
		Socket:      sock,
		Port:        acc.port,
		Fingerprint: fp,
		Version:     Version,
		StartedAt:   startedAt.Unix(),
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(InfoPath(home), info, 0o644); err != nil {
		return err
	}
	defer os.Remove(InfoPath(home))

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
	}
	served := make(chan error, 2)
	go func() { served <- srv.Serve(unixLn) }()
	go func() { served <- acc.serve(srv) }()

	select {
	case <-ctx.Done():
	case <-hub.done:
	case err = <-served:
	}
	cancel(ErrShutdown)
	shutdownCtx, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelShutdown()
	if srv.Shutdown(shutdownCtx) != nil {
		srv.Close()
	}
	// 请求全部结束后才关闭项目: 文件监听退出, 存储关闭, 工作树锁释放.
	hub.close()
	return err
}

// listenTCP 在 host 上监听工作台端口: $PAIR_PORT, 未设置时为 DefaultPort. 端口被占用时退回随机端口,
// 另一个 home 的常驻进程或其他程序占用端口不应使 CLI 与 MCP 不可用. host 无法监听 (例如不属于本机的地址) 时报错.
func listenTCP(home, host string) (net.Listener, error) {
	port := DefaultPort
	if v := os.Getenv(PortEnv); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 65535 {
			return nil, fmt.Errorf("%s 的取值 %q 不是有效端口。\n修复操作：执行 `export %s=%d` 后重试", PortEnv, v, PortEnv, DefaultPort)
		}
		port = n
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	// 随机端口同样无法监听时, 问题在 host 本身而不是端口被占用.
	if err != nil && port != 0 {
		if ln, rerr := net.Listen("tcp", net.JoinHostPort(host, "0")); rerr == nil {
			slog.Warn("工作台端口不可用，改用随机端口", "host", host, "port", port, "err", err)
			return ln, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("工作台无法监听 %s：%w。\n修复操作：修改 %s 中的 host 为本机可用的地址（如 \"127.0.0.1\"）后执行 `pair serve`", host, err, ConfigPath(home))
	}
	return ln, nil
}

// URLPath 是只在 Unix Socket 上开放的端点, POST 后返回工作台地址; 开启认证时地址附带一次性访问令牌.
const URLPath = "/url"

// EventsPath 是 SSE 事件流端点. 带 ?project=<id> 时订阅单个项目, 支持按序号补发;
// 不带时订阅全部项目与项目登记的实时事件.
const EventsPath = "/events"

// PresetPath 是草图预设 (sketch.css 与 sketch.js) 的路径前缀, 访问规则与工作台接口相同.
const PresetPath = "/preset/"
