package repo

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FooFishes/pairwise/internal/doc"
)

// MergeAttr 与 SketchAttr 是 .pair/.gitattributes 中为文档与草图注册合并驱动的规则.
const (
	MergeAttr  = "*.md merge=pair"
	SketchAttr = "artifacts/** merge=pair-sketch"
)

// Init 在 dir 所在的工作树中初始化 .pair/: 创建模块与流程目录、默认的 config.toml 与 .gitattributes,
// 并注册 Git 合并驱动. 可重复执行, 已有的 config.toml 保留; configCreated 报告这次是否新建了它.
func Init(ctx context.Context, dir string) (r *Repo, configCreated bool, err error) {
	r, err = Open(ctx, dir)
	if err != nil && !errors.Is(err, ErrNotInitialized) {
		return nil, false, err
	}
	for _, k := range []doc.Kind{doc.KindModule, doc.KindFlow} {
		if err := os.MkdirAll(filepath.Join(r.PairDir, k.Dir()), 0o755); err != nil {
			return nil, false, err
		}
	}
	if configCreated, err = writeNew(filepath.Join(r.PairDir, "config.toml"), DefaultConfigTOML()); err != nil {
		return nil, false, err
	}
	for _, line := range []string{MergeAttr, SketchAttr} {
		if err := ensureLine(filepath.Join(r.PairDir, ".gitattributes"), line); err != nil {
			return nil, false, err
		}
	}
	for _, kv := range [][2]string{
		{"merge.pair.name", "Pairwise 结构化三路合并"},
		{"merge.pair.driver", "pair merge-driver %O %A %B"},
		// 交叉合并时 git 先合并多个合并基得到虚拟 base; 带冲突标记的虚拟 base 无法按结构解析, 内层合并改用 --virtual.
		{"merge.pair-virtual.name", "Pairwise 结构化三路合并（交叉合并基）"},
		{"merge.pair-virtual.driver", "pair merge-driver --virtual --marker-size %L %O %A %B"},
		{"merge.pair.recursive", "pair-virtual"},
		// 草图不自动合并: 两个分支都改了同一张草图时驱动保留 HEAD 的版本并报告冲突.
		{"merge.pair-sketch.name", "Pairwise 草图合并"},
		{"merge.pair-sketch.driver", "pair merge-driver --sketch %O %A %B %P"},
	} {
		if err := r.Git.SetConfig(ctx, kv[0], kv[1]); err != nil {
			return nil, false, err
		}
	}
	if r.Config, err = LoadConfig(filepath.Join(r.PairDir, "config.toml")); err != nil {
		return nil, false, err
	}
	return r, configCreated, nil
}

// writeNew 在文件不存在时写入, 报告是否新建.
func writeNew(path string, data []byte) (bool, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return false, err
	}
	return true, f.Close()
}

// ensureLine 确保文件中有内容恰为 line 的一行, 文件不存在时创建.
func ensureLine(path, line string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if slices.Contains(strings.Split(string(b), "\n"), line) {
		return nil
	}
	if len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
		b = append(b, '\n')
	}
	return os.WriteFile(path, append(b, line+"\n"...), 0o644)
}
