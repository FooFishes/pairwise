package daemon

import (
	"log/slog"
	"os"

	"github.com/gen2brain/beeep"
)

// NoNotifyEnv 非空时不发桌面通知, 供测试使用.
const NoNotifyEnv = "PAIR_NO_NOTIFY"

// Notify 在后台发出桌面通知; 平台不支持或调用失败时只写日志, 不影响调用方.
func Notify(title, body string) {
	if os.Getenv(NoNotifyEnv) != "" {
		return
	}
	go func() {
		beeep.AppName = "Pairwise"
		if err := beeep.Notify(title, body, ""); err != nil {
			slog.Warn("桌面通知失败", "err", err)
		}
	}()
}
