// Package gitx 是对系统 git 命令的薄封装. 不使用 go-git, 保证行为与开发者日常操作一致.
package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Repo 是一个 Git 工作树.
type Repo struct {
	// Root 是工作树根目录的绝对路径.
	Root string
	// GitDir 是当前工作树私有的 Git 目录, 多 Worktree 时为 .git/worktrees/<name>.
	GitDir string
	// CommonDir 是各工作树共享的 Git 目录.
	CommonDir string
}

// Open 从 dir 向上定位所在的工作树. 返回的路径均为解析过符号链接、使用本机分隔符的绝对路径
// (Windows 上 git 输出以 / 分隔).
func Open(ctx context.Context, dir string) (*Repo, error) {
	out, err := run(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("未找到 git 命令。\n修复操作：安装 Git 并确认 `git --version` 可正常运行后重试")
	}
	if err != nil {
		return nil, fmt.Errorf("%s 不在 Git 工作树中。\n修复操作：进入仓库目录后重试；新项目先执行 `git init`", dir)
	}
	f := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	return &Repo{Root: filepath.FromSlash(f[0]), GitDir: filepath.FromSlash(f[1]), CommonDir: filepath.FromSlash(f[2])}, nil
}

// Run 在工作树根目录执行 git, 返回 stdout; 失败时错误信息包含 stderr.
func (r *Repo) Run(ctx context.Context, args ...string) ([]byte, error) {
	return run(ctx, r.Root, args...)
}

// run 在 dir 中执行 git. 固定选项屏蔽用户的分页、颜色、路径转义与签名展示配置, 保证输出可解析;
// 环境变量原样继承, 因为开发者在自己的 pre-commit 中执行 `check --diff` 时, git 通过 GIT_INDEX_FILE 指向本次提交实际使用的暂存区.
func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	full := append([]string{"-C", dir, "--no-pager",
		"-c", "core.quotepath=off", "-c", "color.ui=false", "-c", "log.showSignature=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// Branch 返回当前分支名; 分离头指针时返回 HEAD@<短 SHA>, 尚无提交的分支返回分支名.
func (r *Repo) Branch(ctx context.Context) (string, error) {
	if out, err := r.Run(ctx, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
		return strings.TrimSpace(string(out)), nil
	}
	out, err := r.Run(ctx, "rev-parse", "--short", "HEAD")
	if err != nil {
		return "", err
	}
	return "HEAD@" + strings.TrimSpace(string(out)), nil
}

// HeadPath 返回需要监听以感知分支切换的 HEAD 文件路径.
func (r *Repo) HeadPath() string {
	return filepath.Join(r.GitDir, "HEAD")
}

// ChangedFiles 返回相对工作树根目录的改动路径. cached 为真时比较暂存区与 HEAD
// (尚无提交时为全部暂存文件), 否则比较 baseRef...HEAD. 重命名按删除加新增处理.
func (r *Repo) ChangedFiles(ctx context.Context, cached bool, baseRef string) ([]string, error) {
	args := []string{"diff", "--name-only", "-z", "--no-renames"}
	if cached {
		args = append(args, "--cached")
	} else {
		args = append(args, baseRef+"...HEAD")
	}
	out, err := r.Run(ctx, append(args, "--")...)
	if err != nil {
		return nil, err
	}
	return splitNUL(out), nil
}

// Files 返回 dir 下已跟踪与未跟踪的文件, 不含被 .gitignore 忽略的, 路径相对工作树根目录.
// 合并冲突中的文件在暂存区有多个版本, 会重复出现.
func (r *Repo) Files(ctx context.Context, dir string) ([]string, error) {
	out, err := r.Run(ctx, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", dir)
	if err != nil {
		return nil, err
	}
	return splitNUL(out), nil
}

// Unmerged 返回 dir 下有未解决合并冲突的文件, 路径相对工作树根目录, 不重复.
func (r *Repo) Unmerged(ctx context.Context, dir string) ([]string, error) {
	out, err := r.Run(ctx, "ls-files", "-z", "--unmerged", "--", dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, rec := range splitNUL(out) {
		// 每条记录为「模式 对象 阶段\t路径」, 同一路径每个阶段一条.
		if _, p, ok := strings.Cut(rec, "\t"); ok && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// Ignored 报告 path 是否被 .gitignore 忽略.
func (r *Repo) Ignored(ctx context.Context, path string) bool {
	_, err := r.Run(ctx, "check-ignore", "-q", "--", path)
	return err == nil
}

// MergeFile 在当前目录按行三路合并文件, 结果写回 ours, 冲突处写入 markerSize 个字符的冲突标记; 返回冲突数.
func MergeFile(ctx context.Context, ours, base, theirs string, markerSize int) (int, error) {
	_, err := run(ctx, ".", "merge-file", "--marker-size="+strconv.Itoa(markerSize), "-L", "ours", "-L", "base", "-L", "theirs", ours, base, theirs)
	// 退出码是冲突数 (超过 127 时为 127), 出错时为负数.
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() > 0 && ee.ExitCode() < 128 {
		return ee.ExitCode(), nil
	}
	return 0, err
}

// FileHistory 返回改动过 path 的提交 SHA, 从新到旧, 最多 limit 个. 尚无提交时返回空.
func (r *Repo) FileHistory(ctx context.Context, path string, limit int) ([]string, error) {
	out, err := r.Run(ctx, "rev-list", "--ignore-missing", "-n", strconv.Itoa(limit), "HEAD", "--", path)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// ShowFile 返回 rev 中 path 的内容. 使用 cat-file 读取原始字节, 不经过 textconv 等转换.
func (r *Repo) ShowFile(ctx context.Context, rev, path string) ([]byte, error) {
	return r.Run(ctx, "cat-file", "blob", rev+":"+path)
}

// SetConfig 写入本地仓库配置.
func (r *Repo) SetConfig(ctx context.Context, key, value string) error {
	_, err := r.Run(ctx, "config", "--local", key, value)
	return err
}

// splitNUL 切分以 NUL 结尾的记录.
func splitNUL(b []byte) []string {
	parts := strings.Split(string(b), "\x00")
	return parts[:len(parts)-1]
}
