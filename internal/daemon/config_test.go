package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name     string
		file     string // 空表示不创建配置文件
		wantErr  bool
		wantAuth bool
		wantBase string
	}{
		{"无配置文件", "", false, false, "http://127.0.0.1:7247"},
		{"显式开启认证", "auth = true\n", false, true, "http://127.0.0.1:7247"},
		{"localhost 不强制认证", "host = \"localhost\"\n", false, false, "http://localhost:7247"},
		{"IPv6 回环", "host = \"::1\"\n", false, false, "http://[::1]:7247"},
		{"全部网卡强制认证", "host = \"0.0.0.0\"\n", false, true, "http://127.0.0.1:7247"},
		{"主机名强制认证", "host = \"pair.lan\"\nauth = false\n", false, true, "http://pair.lan:7247"},
		{"未知字段", "port = 1\n", true, false, ""},
		{"语法错误", "auth = \n", true, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			if tt.file != "" {
				if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(tt.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := LoadConfig(home)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, 期望出错 %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if cfg.Authenticated() != tt.wantAuth || cfg.baseURL(DefaultPort) != tt.wantBase {
				t.Errorf("认证 = %v, 地址 = %s; 期望 %v, %s", cfg.Authenticated(), cfg.baseURL(DefaultPort), tt.wantAuth, tt.wantBase)
			}
		})
	}
}
