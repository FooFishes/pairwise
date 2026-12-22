package core

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/merge"
	"github.com/FooFishes/pairwise/internal/repo"
)

// sketchKeyRe 匹配草图位置: 区块为 sec, 小节为 sec/sub; 总览为空, 另行处理.
var sketchKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)?$`)

// bundle 返回文档当前内容与它引用的草图组成的快照, 用于基准哈希. 无法解析的文档只有原文.
func bundle(ix *repo.Index, e *repo.Entry) ([]byte, error) {
	if e.Doc == nil {
		return os.ReadFile(e.Path)
	}
	return doc.Bundle(e.Doc.Raw, ix.Sketches(e.ID, e.Doc)), nil
}

// putBase 把文档当前内容与草图存入基准快照, 返回基准哈希.
func (w *Workspace) putBase(ix *repo.Index, e *repo.Entry) (string, error) {
	b, err := bundle(ix, e)
	if err != nil {
		return "", err
	}
	return w.store.PutBase(b)
}

// sketchFile 返回草图文件的绝对路径.
func (w *Workspace) sketchFile(id, key string) string {
	return filepath.Join(w.repo.PairDir, filepath.FromSlash(doc.SketchPath(id, key)))
}

// sketchInput 是一次写入中交回的草图.
type sketchInput struct {
	// given 是交回的草图源码, 键为草图位置, 总览为空.
	given map[string][]byte
}

// newSketchInput 校验交回的草图: 位置的写法、是否属于目标区块.
func newSketchInput(t doc.Target, sketches map[string]string, overview *string) (sketchInput, error) {
	in := sketchInput{given: map[string][]byte{}}
	for k, v := range sketches {
		if !sketchKeyRe.MatchString(k) {
			return in, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf(
				"草图位置「%s」无效。\n修复操作：区块的草图写成 `--sketch <区块 ID>=<文件>`，小节的草图写成 `--sketch <区块 ID>/<小节 ID>=<文件>`", k))
		}
		if sec, _, _ := strings.Cut(k, "/"); t.Section != "" && sec != t.Section {
			return in, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf(
				"草图位置「%s」不属于目标区块「%s」。\n修复操作：只交回 %[2]s 及其小节的草图，或改用整篇文档 `pair update %s --sketch %[1]s=<文件>`", k, t, t.Doc))
		}
		in.given[k] = []byte(v)
	}
	if overview != nil {
		if t.Section != "" {
			return in, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf(
				"总览草图属于前言区，不能随区块「%s」交回。\n修复操作：改用 `pair update %s --overview <文件>`", t, t.Doc))
		}
		in.given[""] = []byte(*overview)
	}
	return in, nil
}

// inScope 报告草图位置是否在本次输入涉及的范围内: 整篇文档的输入涉及全部单元, 区块输入只涉及这个区块及其小节.
func inScope(t doc.Target, key string) bool {
	sec, _, _ := strings.Cut(key, "/")
	return t.Section == "" || key != "" && sec == t.Section
}

// refKeys 返回文档中草图引用的位置.
func refKeys(d *doc.Document) []string {
	var out []string
	for _, r := range d.Sketches() {
		out = append(out, r.Key)
	}
	return out
}

// theirsSketches 按输入构造 theirs 一侧的草图: 范围内去掉引用的草图视为删除, 交回的草图覆盖 base 的版本,
// 其余沿用 base. 交回的草图所在单元没有引用时拒绝.
func theirsSketches(t doc.Target, theirs *doc.Document, base map[string][]byte, in sketchInput) (map[string][]byte, error) {
	refs := refKeys(theirs)
	out := map[string][]byte{}
	for k, v := range base {
		if !inScope(t, k) || slices.Contains(refs, k) {
			out[k] = v
		}
	}
	for _, k := range slices.Sorted(maps.Keys(in.given)) {
		if !slices.Contains(refs, k) {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf(
				"交回了%s的草图，但%[1]s里没有草图引用。\n修复操作：在%[1]s的说明之后加入引用 ```` ```sketch <标题> ```` 与结束行 ```` ``` ````，与草图一起重新交回%s",
				sketchPlace(k), anchorHint(k)))
		}
		out[k] = in.given[k]
	}
	return out, nil
}

// sketchPlace 返回草图位置的中文说法.
func sketchPlace(key string) string {
	sec, sub, ok := strings.Cut(key, "/")
	switch {
	case key == "":
		return "前言区"
	case ok:
		return fmt.Sprintf("小节「%s/%s」", sec, sub)
	}
	return fmt.Sprintf("区块「%s」", key)
}

// anchorHint 在小节的草图上提醒小节需要锚点.
func anchorHint(key string) string {
	if _, sub, ok := strings.Cut(key, "/"); ok {
		return fmt.Sprintf("；小节标题需要写锚点 `### <标题> {#%s}`", sub)
	}
	return ""
}

// sketchFlag 返回交回某个位置草图的命令行写法.
func sketchFlag(t doc.Target, key string) string {
	switch {
	case key == "":
		return "--overview <文件>"
	case t.Section == key:
		return "--sketch <文件>"
	}
	return "--sketch " + key + "=<文件>"
}

// finalSketches 返回合并后应留在磁盘上的草图: 只保留结果中仍被引用的草图, 范围内的引用必须有草图.
func finalSketches(t doc.Target, result *doc.Document, merged map[string][]byte, created bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	var missing []string
	for _, k := range refKeys(result) {
		if v, ok := merged[k]; ok {
			out[k] = v
		} else if inScope(t, k) {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		var flags []string
		for _, k := range missing {
			flags = append(flags, sketchFlag(t, k))
		}
		if !created {
			flags = append(flags, "--base <hash>")
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf(
			"无法更新：%s有草图引用，但草图文件不存在。\n修复操作：在同一次写入中交回草图 `pair update %s %s`，或去掉引用",
			strings.Join(mapSlice(missing, sketchPlace), "、"), t, strings.Join(flags, " ")))
	}
	return out, nil
}

func mapSlice(ks []string, f func(string) string) []string {
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = f(k)
	}
	return out
}

// writeSketches 把草图写到磁盘: 内容不同的写入, ours 中有而 result 中没有的删除. 返回草图的差异.
func (w *Workspace) writeSketches(id string, ours, result map[string][]byte) (string, error) {
	var diffs []string
	keys := slices.Sorted(maps.Keys(result))
	for _, k := range keys {
		if old, ok := ours[k]; ok && bytes.Equal(old, result[k]) {
			continue
		}
		path := w.sketchFile(id, k)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := repo.WriteFileAtomic(path, result[k]); err != nil {
			return "", err
		}
		rel := w.repo.Rel(path)
		diffs = append(diffs, merge.Diff("a/"+rel, "b/"+rel, ours[k], result[k]))
	}
	for _, k := range slices.Sorted(maps.Keys(ours)) {
		if _, ok := result[k]; ok {
			continue
		}
		path := w.sketchFile(id, k)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		// 目录空了时一并删除, 不空时 Remove 失败, 忽略.
		for dir := filepath.Dir(path); dir != filepath.Join(w.repo.PairDir, repo.ArtifactsDir) && strings.HasPrefix(dir, w.repo.PairDir); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
		rel := w.repo.Rel(path)
		diffs = append(diffs, merge.Diff("a/"+rel, "b/"+rel, ours[k], nil))
	}
	return strings.Join(diffs, ""), nil
}

// historyBundle 读取某个版本的文档与它引用的草图组成的快照.
func (w *Workspace) historyBundle(ctx context.Context, e *repo.Entry, rev string, raw []byte) []byte {
	d, err := doc.Parse(raw, e.Kind)
	if err != nil {
		return raw
	}
	sk := map[string][]byte{}
	for _, k := range refKeys(d) {
		if b, err := w.repo.Git.ShowFile(ctx, rev, repo.Dir+"/"+doc.SketchPath(e.ID, k)); err == nil {
			sk[k] = b
		}
	}
	return doc.Bundle(raw, sk)
}

// EditSketch 改写草图中的一段文字: 只写草图文件, 文档的文字与 Frontmatter 不变, 区块的状态也不变 (D17).
// 文字以序号与旧文字定位, 草图已变化时拒绝. 有未解决的合并冲突的草图不能改写.
func (w *Workspace) EditSketch(ctx context.Context, req *pairv1.EditSketchRequest) (*pairv1.EditSketchResponse, error) {
	t, err := doc.ParseTarget(req.Target)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	key := t.Section
	if t.Item != "" {
		key += "/" + t.Item
	}
	w.wmu.Lock()
	defer w.wmu.Unlock()
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	e, err := findDoc(ix, t.Doc)
	if err != nil {
		return nil, err
	}
	rel := doc.SketchPath(e.ID, key)
	src, ok := ix.Sketches(e.ID, e.Doc)[key]
	switch {
	case !slices.ContainsFunc(e.Doc.Sketches(), func(r doc.SketchRef) bool { return r.Key == key }) || !ok:
		return nil, connect.NewError(connect.CodeNotFound, fmt.Sprintf("「%s」处没有草图。\n修复操作：重新载入文档", req.Target))
	case ix.Unmerged[rel] || doc.HasMarkers(src):
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf(
			"草图 %s/%s 有未解决的合并冲突，不能在工作台改写。\n修复操作：先解决冲突（`git checkout --ours` 或 `--theirs` 后 `git add`），再重新载入文档", repo.Dir, rel))
	}
	out, err := doc.SetSketchText(src, int(req.Index), req.OldText, req.Text)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, fmt.Sprintf("无法改写：%v。\n修复操作：重新载入文档后重试", err))
	}
	previous, err := w.putBase(ix, e)
	if err != nil {
		return nil, err
	}
	if err := repo.WriteFileAtomic(w.sketchFile(e.ID, key), out); err != nil {
		return nil, err
	}
	sk := ix.Sketches(e.ID, e.Doc)
	sk[key] = out
	base, err := w.store.PutBase(doc.Bundle(e.Doc.Raw, sk))
	if err != nil {
		return nil, err
	}
	_, err = w.reload()
	return &pairv1.EditSketchResponse{DocId: e.ID, Base: base, Previous: previous}, err
}
