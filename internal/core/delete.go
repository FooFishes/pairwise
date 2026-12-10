package core

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/repo"
)

// Delete 删除文档文件与它的全部草图文件. 全部校验在删除之前完成, 任一篇不满足条件时一篇也不删:
// 基准哈希必须等于当前内容, 没有等待中的请求涉及这些文档, 其他文档不再引用它们.
// 针对这些文档、还没有送出的意见保留, 意见带有写下时的原文, 仍可送出.
func (w *Workspace) Delete(ctx context.Context, req *pairv1.DeleteRequest) (*pairv1.DeleteResponse, error) {
	if len(req.Targets) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "未指定要删除的文档。\n修复操作：执行 `pair delete <id> --base <hash>`，base 取自 `pair show <id>`")
	}
	w.wmu.Lock()
	defer w.wmu.Unlock()
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	set := map[string]*repo.Entry{}
	var entries []*repo.Entry
	for _, t := range req.Targets {
		e := ix.Doc(t.Id)
		if e == nil {
			return nil, connect.NewError(connect.CodeNotFound,
				fmt.Sprintf("未找到模块或流程「%s」。\n修复操作：执行 `pair list` 查看已有的模块与流程 ID", t.Id))
		}
		if set[t.Id] != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("文档「%s」重复指定。\n修复操作：每篇文档只写一次", t.Id))
		}
		b, err := bundle(ix, e)
		if err != nil {
			return nil, err
		}
		// 基准哈希与 pair show 输出的相同: 文档与草图快照的哈希.
		if t.Base != doc.FileHash(b) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf(
				"无法删除：%s 的 --base 与当前内容不一致，文档在读取之后被改动过，或 --base 有误。\n"+
					"修复操作：执行 `pair show %[1]s` 读取最新内容，确认仍要删除后携带输出末尾的 base 重新执行 `pair delete`", t.Id))
		}
		set[t.Id] = e
		entries = append(entries, e)
	}
	if err := w.deleteBlockers(ix, set); err != nil {
		return nil, err
	}
	notes, err := w.store.Notes()
	if err != nil {
		return nil, err
	}

	resp := &pairv1.DeleteResponse{}
	for _, e := range entries {
		sketches, err := w.removeDoc(e)
		if err != nil {
			return nil, err
		}
		d := &pairv1.DeletedDoc{Id: e.ID, Path: e.Rel, Sketches: sketches}
		for _, n := range notes {
			if n.State == pairv1.NoteState_NOTE_STATE_QUEUED && n.Place.GetDoc() == e.ID {
				d.QueuedNotes++
			}
		}
		resp.Docs = append(resp.Docs, d)
		if e.Doc != nil && !req.Workbench {
			c := &pairv1.Change{DocId: e.ID, Kind: pairv1.DocKind(e.Kind), DocTitle: e.Doc.Title, Target: e.ID,
				Session: req.Session, Deleted: true, Parts: changeParts(e.Doc, nil, ix.Sketches(e.ID, e.Doc), nil)}
			if _, err := w.store.AddChange(c); err != nil {
				slog.Warn("记录改动失败", "doc", e.ID, "err", err)
			}
		}
	}
	_, err = w.reload()
	return resp, err
}

// deleteBlockers 检查删除前必须先处理的情况: 涉及这些文档的等待中请求, 以及其他文档对它们的引用.
func (w *Workspace) deleteBlockers(ix *repo.Index, set map[string]*repo.Entry) error {
	rs, err := w.store.Requests(false)
	if err != nil {
		return err
	}
	var waits []string
	for _, r := range rs {
		var targets []string
		if r.Ask != nil {
			targets = r.Ask.Targets
			if d, err := doc.Parse([]byte(r.Ask.Body), 0); err == nil {
				for _, ref := range d.Refs {
					targets = append(targets, ref.Target.String())
				}
			}
		}
		if r.Review != nil {
			targets = r.Review.Targets
		}
		if slices.ContainsFunc(targets, func(t string) bool { id, _, _ := strings.Cut(t, "#"); return set[id] != nil }) {
			waits = append(waits, fmt.Sprintf("- %s「%s」", r.Id, r.Title))
		}
	}
	if len(waits) > 0 {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf(
			"无法删除：以下等待中的请求涉及这些文档：\n%s\n修复操作：等开发者在工作台回应或取消这些请求后，重新执行 `pair delete`", strings.Join(waits, "\n")))
	}
	var refs []string
	for _, e := range ix.Entries {
		if set[e.ID] != nil || e.Doc == nil {
			continue
		}
		for _, r := range e.Doc.Refs {
			if set[r.Target.Doc] != nil {
				refs = append(refs, fmt.Sprintf("- %s:%d 引用了 @%s", e.Rel, r.Line, r.Target))
			}
		}
	}
	if len(refs) > 0 {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf(
			"无法删除：其他文档还引用这些文档：\n%s\n修复操作：用 `pair update` 改掉这些引用后重新执行 `pair delete`；引用方也要删除时，把它们写进同一条 `pair delete`", strings.Join(refs, "\n")))
	}
	return nil
}

// removeDoc 删除文档文件、总览草图与 artifacts/<id>/ 目录, 返回删除的草图文件的相对路径.
// 目录中没有被引用的草图文件也一并删除.
func (w *Workspace) removeDoc(e *repo.Entry) ([]string, error) {
	if err := os.Remove(e.Path); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var files []string
	overview := w.sketchFile(e.ID, "")
	if _, err := os.Stat(overview); err == nil {
		files = append(files, overview)
	}
	dir := filepath.Join(w.repo.PairDir, repo.ArtifactsDir, e.ID)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var rels []string
	for _, f := range files {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		rels = append(rels, w.repo.Rel(f))
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	return rels, nil
}
