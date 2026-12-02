package core

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/hook"
	"github.com/FooFishes/pairwise/internal/merge"
	"github.com/FooFishes/pairwise/internal/repo"
)

// Hook 处理宿主的 before-tool: 拒绝编辑工具直接写入 .pair/, 其余情况不输出, 交给宿主默认的权限流程.
func (w *Workspace) Hook(ctx context.Context, req *pairv1.HookRequest) (*pairv1.HookResponse, error) {
	if req.Event != hook.BeforeTool {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Sprintf("未知的 Hook 事件 %q.\n修复操作: 改为 %s", req.Event, hook.BeforeTool))
	}
	in, err := hook.Parse(req.Payload)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	rel := w.worktreePath(in)
	if !strings.HasPrefix(rel, repo.Dir+"/") {
		return &pairv1.HookResponse{}, nil
	}
	ix, _, err := w.sync(ctx)
	if err != nil {
		return nil, err
	}
	out, err := hook.Deny(pairEditReason(ix, rel))
	return &pairv1.HookResponse{Output: out}, err
}

// pairEditReason 返回拒绝直接编辑 .pair/ 下文件的原因, 给出 MCP update 工具与等价的 pair 命令.
func pairEditReason(ix *repo.Index, rel string) string {
	msg := fmt.Sprintf("不要直接编辑 %s: .pair/ 由 Pairwise 读写, 以便三路合并并维护确认状态.\n修复操作: ", rel)
	dir, name := path.Split(strings.TrimPrefix(rel, repo.Dir+"/"))
	id, md := strings.CutSuffix(name, ".md")
	i := slices.IndexFunc(docKinds, func(k doc.Kind) bool { return k.Dir()+"/" == dir })
	switch {
	case !md || i < 0:
		return msg + "该文件没有对应的写入工具, 请在回复中说明需要的改动, 由开发者修改"
	case ix.Doc(id) == nil:
		return msg + fmt.Sprintf("调用 MCP 工具 `update` (target=%s, kind=%s) 新建, 或执行 `pair update %[1]s --kind %[2]s <<'EOF'` (或 `--file <doc.md>`)", id, docKinds[i])
	case ix.Doc(id).Doc == nil || merge.Mergeable(ix.Doc(id).Doc) != nil:
		return msg + fmt.Sprintf("该文件无法按区块合并 (如含未解决的合并冲突), 先调用 MCP 工具 `show` (或执行 `pair show %s`) 查看当前内容与 base, "+
			"再以修正后的完整文档 (含 Frontmatter) 调用 `update`, 或执行 `pair update %[1]s --base <hash> <<'EOF'` 覆盖", id)
	}
	return msg + fmt.Sprintf("先调用 MCP 工具 `show` (或执行 `pair show %s`) 读取内容与 base, 再调用 `update` 提交单个区块 `%[1]s#<sec>` 或完整文档, "+
		"或执行 `pair update %[1]s#<sec> --base <hash> <<'EOF'`", id)
}

var docKinds = []doc.Kind{doc.KindModule, doc.KindFlow}

// worktreePath 把编辑工具的目标路径转换为相对工作树根目录的路径, 不在工作树内时返回空字符串.
// 相对路径相对宿主调用 Hook 时的工作目录.
func (w *Workspace) worktreePath(in *hook.Input) string {
	p := in.EditPath()
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(in.Cwd, p)
	}
	rel := w.relPath(p)
	if rel == "" || rel == ".." || strings.HasPrefix(rel, "../") {
		return ""
	}
	return rel
}
