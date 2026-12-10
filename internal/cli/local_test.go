package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FooFishes/pairwise/internal/repo"
)

// newRepo 在临时目录中初始化仓库并切换到其根目录, 写入 files 并隔离用户与系统级 git 配置.
func newRepo(t *testing.T, files map[string]string) (root string, git func(args ...string) string) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		// 关闭提交后在后台运行的 git maintenance, 它会与临时目录的清理竞争.
		"GIT_CONFIG_COUNT":    "1",
		"GIT_CONFIG_KEY_0":    "maintenance.auto",
		"GIT_CONFIG_VALUE_0":  "false",
		"GIT_AUTHOR_NAME":     "t",
		"GIT_AUTHOR_EMAIL":    "t@example.com",
		"GIT_COMMITTER_NAME":  "t",
		"GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		t.Setenv(k, v)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git = func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q", "-b", "main")
	writeFiles(t, root, files)
	t.Chdir(root)
	return root, git
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pair 在进程内执行一次命令, 返回退出码与 stdout、stderr.
func pair(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), nil, args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

// TestInitIdempotent 覆盖重复执行 init: 已有配置不覆盖, 规则不重复追加, 不安装任何 Git 钩子.
func TestInitIdempotent(t *testing.T) {
	root, git := newRepo(t, nil)
	code, out, errOut := pair(t, "init")
	if code != 0 {
		t.Fatalf("init 退出码 %d: %s", code, errOut)
	}
	for _, want := range []string{"已创建 .pair/config.toml", "轻迁移指引", "先建骨架", "--baseline"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, out)
		}
	}
	for _, d := range []string{"modules", "flows"} {
		if fi, err := os.Stat(filepath.Join(root, ".pair", d)); err != nil || !fi.IsDir() {
			t.Errorf(".pair/%s 不是目录: %v", d, err)
		}
	}
	if got := strings.TrimSpace(git("config", "merge.pair.driver")); got != "pair merge-driver %O %A %B" {
		t.Errorf("merge.pair.driver = %q", got)
	}
	if hooks, _ := filepath.Glob(filepath.Join(root, ".git/hooks/*[^e]")); len(hooks) != 0 {
		t.Errorf("安装了 Git 钩子: %v", hooks)
	}

	cfg := filepath.Join(root, ".pair/config.toml")
	writeFiles(t, root, map[string]string{".pair/config.toml": "ask_wait_timeout_secs = 30\n"})
	if code, out, errOut = pair(t, "init"); code != 0 {
		t.Fatalf("再次 init 退出码 %d: %s", code, errOut)
	}
	if !strings.Contains(out, "已保留现有 .pair/config.toml") {
		t.Errorf("再次 init 输出:\n%s", out)
	}
	if got := readFile(t, cfg); got != "ask_wait_timeout_secs = 30\n" {
		t.Errorf("config.toml 被覆盖: %q", got)
	}
	if got := readFile(t, filepath.Join(root, ".pair/.gitattributes")); got != repo.MergeAttr+"\n"+repo.SketchAttr+"\n" {
		t.Errorf(".gitattributes = %q", got)
	}
}

const mergeBase = `---
id: discover
scope: ["src/**"]
---

## 舞台 {#stage}
转盘

## 列表 {#list}
按距离排序
`

func TestMergeDriver(t *testing.T) {
	tests := []struct {
		name         string
		ours, theirs string
		code         int
		want         []string
	}{
		{
			name:   "不同区块自动合并",
			ours:   strings.Replace(mergeBase, "转盘", "转盘动画", 1),
			theirs: strings.Replace(mergeBase, "按距离排序", "按评分排序", 1),
			want:   []string{"转盘动画", "按评分排序"},
		},
		{
			name:   "同一区块冲突",
			ours:   strings.Replace(mergeBase, "按距离排序", "按销量排序", 1),
			theirs: strings.Replace(mergeBase, "按距离排序", "按评分排序", 1),
			code:   1,
			want:   []string{"<<<<<<< ours", "按销量排序", "=======", "按评分排序", ">>>>>>> theirs", "转盘"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := make([]string, 3)
			for i, s := range []string{mergeBase, tt.ours, tt.theirs} {
				paths[i] = filepath.Join(dir, []string{"base", "ours", "theirs"}[i])
				if err := os.WriteFile(paths[i], []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			code, _, errOut := pair(t, append([]string{"merge-driver"}, paths...)...)
			if code != tt.code {
				t.Fatalf("退出码 %d, 期望 %d: %s", code, tt.code, errOut)
			}
			got := readFile(t, paths[1])
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("合并结果缺少 %q:\n%s", w, got)
				}
			}
		})
	}
}

// TestCheckDiffMissing 覆盖 check --diff: 暂存区中命中 scope 的源码有改动而模块文档未改时报错并给出修复命令.
func TestCheckDiffMissing(t *testing.T) {
	root, git := newRepo(t, map[string]string{".pair/modules/discover.md": mergeBase})
	git("add", ".")
	git("commit", "-q", "-m", "init")
	writeFiles(t, root, map[string]string{"src/a.go": "package a\n"})
	git("add", "src/a.go")
	code, out, errOut := pair(t, "check", "--diff")
	if code != 1 {
		t.Fatalf("退出码 %d, 期望 1: %s%s", code, out, errOut)
	}
	for _, want := range []string{"doc-not-updated", "模块「discover」", "src/a.go", "pair show discover", "`pair check --diff`"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, out)
		}
	}
}

// TestExitCodes 覆盖不经常驻进程就能判定的退出码: 用法错误 2, 其余 0 或 1.
func TestExitCodes(t *testing.T) {
	tests := []struct {
		args []string
		code int
	}{
		{[]string{"--version"}, 0},
		{[]string{"nope"}, 2},
		{[]string{"list", "bogus"}, 2},
		{[]string{"serve", "--open", "--stop"}, 2},
		{[]string{"check", "main"}, 2},
		{[]string{"ask", "x"}, 2},
		{[]string{"review"}, 2},
		{[]string{"wait"}, 2},
		{[]string{"update", "x", "--kind", "page"}, 2},
		{[]string{"watch"}, 2},
		// 宿主把退出码 2 视为阻塞, hook 的参数问题只以 1 结束.
		{[]string{"hook"}, 1},
		{[]string{"hook", "bogus", "--bogus"}, 1},
	}
	for _, tt := range tests {
		if code, out, errOut := pair(t, tt.args...); code != tt.code {
			t.Errorf("pair %v 退出码 %d, 期望 %d\n%s%s", tt.args, code, tt.code, out, errOut)
		}
	}
}

// TestHookWorktree 覆盖 hook 的失败处理: 未初始化的工作树静默放行, 已初始化时无法解析的输入以 1 结束.
func TestHookWorktree(t *testing.T) {
	root, _ := newRepo(t, nil)
	if code, out, errOut := pair(t, "hook", "before-tool"); code != 0 || out+errOut != "" {
		t.Errorf("未初始化: 退出码 %d\n%s%s", code, out, errOut)
	}
	writeFiles(t, root, map[string]string{".pair/config.toml": ""})
	if code, _, errOut := pair(t, "hook", "before-tool"); code != 1 || !strings.Contains(errOut, "宿主 Hook 输入不是有效的 JSON") {
		t.Errorf("无法解析的输入: 退出码 %d\n%s", code, errOut)
	}
}
