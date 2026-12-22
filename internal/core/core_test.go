package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/doc"
)

const discover = `---
id: discover
scope:
  - "lib/discover/**"
---

# 发现页

导语.

## 舞台 {#stage}

舞台正文.

## 分类栏 {#tabs}

分类正文.

## 列表 {#list}

列表正文.
`

var ctx = context.Background()

// newWorkspace 在已提交 discover 模块的真实 Git 仓库中打开工作区, 并隔离用户与系统级 git 配置.
func newWorkspace(t *testing.T) *Workspace {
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
		"PAIR_NO_NOTIFY":      "1",
	} {
		t.Setenv(k, v)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".pair", "modules", "discover.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(discover), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-q", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	svc, err := New(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	w := svc.(*Workspace)
	t.Cleanup(func() { w.Close() })
	return w
}

// must 在出错时 panic, 测试随之失败并带调用栈.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func (w *Workspace) read(t *testing.T, kind doc.Kind, id string) *doc.Document {
	t.Helper()
	raw := must(os.ReadFile(w.repo.Path(kind, id)))
	return must(doc.Parse(raw, kind))
}

func (w *Workspace) showBase(t *testing.T, target string) string {
	t.Helper()
	return must(w.Show(ctx, &pairv1.ShowRequest{Target: target})).Base
}

func section(d *doc.Document, id string) string {
	return string(d.Text(d.Section(id).Span))
}

// pendingHeads 返回区块内待核对条目的首行, 按文档顺序.
func pendingHeads(d *doc.Document, id string) []string {
	var out []string
	for _, p := range d.Pending(d.Section(id)) {
		out = append(out, strings.SplitN(p.Text, "\n", 2)[0])
	}
	return out
}

func TestUpdateSectionKeepsBytes(t *testing.T) {
	w := newWorkspace(t)
	before := w.read(t, doc.KindModule, "discover")
	resp := must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#list", Base: w.showBase(t, "discover#list"), Content: "\n新的列表正文.\n"}))
	after := w.read(t, doc.KindModule, "discover")
	if !resp.Changed || resp.Base != doc.FileHash(after.Raw) {
		t.Fatalf("resp = %v", resp)
	}
	if string(after.Raw[:after.FrontEnd]) != string(before.Raw[:before.FrontEnd]) {
		t.Errorf("Frontmatter 字节被改动:\n%s", after.Raw[:after.FrontEnd])
	}
	for _, id := range []string{"stage", "tabs"} {
		if section(after, id) != section(before, id) {
			t.Errorf("未改动区块 %s 字节变化: %q", id, section(after, id))
		}
	}
	if got := section(after, "list"); got != "## 列表 {#list}\n\n新的列表正文.\n" {
		t.Errorf("list = %q", got)
	}
	if strings.Count(resp.Diff, "\n-") != 1 || !strings.Contains(resp.Diff, "-列表正文.") {
		t.Errorf("diff 应只删除被替换的行:\n%s", resp.Diff)
	}
}

func TestUpdateWithoutBase(t *testing.T) {
	w := newWorkspace(t)
	_, err := w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Content: "x\n"})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v", err)
	}
	msg := err.(*connect.Error).Message()
	for _, want := range []string{"无法更新：模块 `discover` 已存在", "`--base`", "\n修复操作：", "`pair show discover`", "`pair update discover#tabs --base <hash> <<'EOF'`"} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误信息缺少 %q:\n%s", want, msg)
		}
	}
	if string(w.read(t, doc.KindModule, "discover").Raw) != discover {
		t.Error("被拒绝的更新写入了文件")
	}
}

func TestUpdateControlledFields(t *testing.T) {
	w := newWorkspace(t)
	must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#stage"}))
	cur := w.read(t, doc.KindModule, "discover")
	stageHash := cur.Meta("stage").ConfirmedHash
	// 输入伪造 confirmed_hash 与 pending.
	cur.Front.SetMeta("stage", &doc.SectionMeta{ConfirmedHash: "000000000000"})
	cur.Front.SetMeta("list", &doc.SectionMeta{ConfirmedHash: "111111111111"})
	cur.Front.SetMeta("tabs", &doc.SectionMeta{Pending: []string{cur.Section("tabs").Points[0].Hash}})
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover", Base: w.showBase(t, "discover"), Content: string(render(cur))}))

	got := w.read(t, doc.KindModule, "discover")
	if h := got.Meta("stage").ConfirmedHash; h != stageHash {
		t.Errorf("confirmed_hash = %q, want %q", h, stageHash)
	}
	if got.Meta("list") != nil || got.Meta("tabs") != nil {
		t.Errorf("伪造的受控字段被写入:\n%s", got.Raw[:got.FrontEnd])
	}
}

// Agent 在已确认区块里补充的条目自动记为待核对: 区块保持已确认, 确认原文不含这些条目;
// 改动或删去已确认的文字则区块转为待核对. 未确认过的区块不标记.
func TestUpdateMarksPending(t *testing.T) {
	w := newWorkspace(t)
	conf := must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#tabs"}))
	confirmed := w.read(t, doc.KindModule, "discover").Meta("tabs").ConfirmedHash
	added := "分类正文.\n\n- 推荐排序每 {30} 秒刷新\n  - 失败时退避 {2} 次\n- 切换分类保留滚动位置\n"
	resp := must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Base: conf.Base, Content: added}))
	d := w.read(t, doc.KindModule, "discover")
	if d.Status(d.Section("tabs")) != doc.StatusConfirmed || d.Meta("tabs").ConfirmedHash != confirmed ||
		!slices.Equal(pendingHeads(d, "tabs"), []string{"推荐排序每 {30} 秒刷新", "切换分类保留滚动位置"}) {
		t.Fatalf("补充条目后:\n%s", d.Raw)
	}
	// stage 与 list 从未确认, 计入待核对区块; tabs 只计待核对条目.
	if st := must(w.Status(ctx, &pairv1.StatusRequest{})); st.PointCount != 2 || st.PendingCount != 2 {
		t.Errorf("status = %v", st)
	}
	// 再次提交同样的内容并在待核对条目下追加细则: 整个条目仍待核对, 不因重写而变成已确认.
	more := strings.Replace(added, "  - 失败时退避 {2} 次\n", "  - 失败时退避 {2} 次\n  - 退避间隔 {5} 秒\n", 1)
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Base: resp.Base, Content: more}))
	d = w.read(t, doc.KindModule, "discover")
	if d.Status(d.Section("tabs")) != doc.StatusConfirmed || len(d.Meta("tabs").Pending) != 2 || len(d.Pending(d.Section("tabs"))) != 2 {
		t.Fatalf("追加细则后:\n%s", d.Raw)
	}
	// 确认区块: 条目并入确认原文, pending 清空.
	conf = must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#tabs"}))
	d = w.read(t, doc.KindModule, "discover")
	if m := d.Meta("tabs"); len(m.Pending) != 0 || m.ConfirmedHash != d.Section("tabs").Full {
		t.Fatalf("确认后 tabs = %+v", m)
	}
	// 改动已确认的文字: 区块转为待核对, 被改的条目同时记为待核对.
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Base: conf.Base, Content: strings.Replace(more, "{30} 秒", "{60} 秒", 1)}))
	d = w.read(t, doc.KindModule, "discover")
	if d.Status(d.Section("tabs")) != doc.StatusPending || !slices.Equal(pendingHeads(d, "tabs"), []string{"推荐排序每 {60} 秒刷新"}) {
		t.Errorf("改动已确认文字后:\n%s", d.Raw)
	}
	// 未确认过的区块没有可对照的确认内容, 不标记条目.
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#list", Base: w.showBase(t, "discover"), Content: "列表正文.\n\n- 每页 {20} 条\n"}))
	if d = w.read(t, doc.KindModule, "discover"); d.Meta("list") != nil {
		t.Errorf("list = %+v", d.Meta("list"))
	}
}

// 工作台对单个条目的操作: 改值与接受只把对应条目并入确认内容, 其余条目继续待核对; 条目已变化时拒绝.
func TestEditPoint(t *testing.T) {
	w := newWorkspace(t)
	conf := must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#tabs"}))
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Base: conf.Base,
		Content: "分类正文.\n\n- 推荐排序每 {30} 秒刷新\n  - 失败时退避 {2} 次\n- 切换分类保留滚动位置\n- 多余的条目\n"}))
	edit := func(point string, op pairv1.PointOp, old, value string) (*doc.Document, error) {
		_, err := w.EditPoint(ctx, &pairv1.EditPointRequest{Target: "discover#tabs", Point: point, Op: op, OldValue: old, Value: value})
		return w.read(t, doc.KindModule, "discover"), err
	}
	d := w.read(t, doc.KindModule, "discover")
	before := string(d.Raw)
	item := d.Pending(d.Section("tabs"))[0]
	child := item.Children[0]

	for name, c := range map[string]struct {
		point, old, value string
		code              connect.Code
	}{
		"条目已变化":  {"000000000000", "2", "3", connect.CodeAborted},
		"旧值不符":   {child.Hash, "9", "3", connect.CodeInvalidArgument},
		"新值含花括号": {child.Hash, "2", "{3}", connect.CodeInvalidArgument},
	} {
		if got, err := edit(c.point, pairv1.PointOp_POINT_OP_SET_VALUE, c.old, c.value); connect.CodeOf(err) != c.code || string(got.Raw) != before {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := edit(child.Hash, pairv1.PointOp_POINT_OP_ACCEPT, "", ""); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("接受非待核对条目 err = %v", err)
	}

	// 改细则里的值: 包含它的待核对条目随之接受, 确认原文刷新为含该条目的内容.
	d = must(edit(child.Hash, pairv1.PointOp_POINT_OP_SET_VALUE, "2", "3"))
	if !strings.Contains(section(d, "tabs"), "  - 失败时退避 {3} 次\n") || d.Status(d.Section("tabs")) != doc.StatusConfirmed ||
		!slices.Equal(pendingHeads(d, "tabs"), []string{"切换分类保留滚动位置", "多余的条目"}) {
		t.Fatalf("改值后:\n%s", d.Raw)
	}
	if diff := must(w.SectionDiff(ctx, &pairv1.SectionDiffRequest{Target: "discover#tabs"})); !strings.Contains(diff.Confirmed, "{3} 次") || strings.Contains(diff.Confirmed, "切换分类") {
		t.Errorf("确认原文 = %q", diff.Confirmed)
	}
	// 更新其他区块不影响本区块的待核对条目.
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#list", Base: w.showBase(t, "discover"), Content: "新的列表正文.\n"}))
	if d = w.read(t, doc.KindModule, "discover"); d.Status(d.Section("tabs")) != doc.StatusConfirmed || len(d.Pending(d.Section("tabs"))) != 2 {
		t.Fatalf("更新其他区块后:\n%s", d.Raw)
	}
	// 移除一个待核对条目, 接受另一个: 区块始终已确认, 最终 pending 清空.
	pending := d.Pending(d.Section("tabs"))
	d = must(edit(pending[1].Hash, pairv1.PointOp_POINT_OP_REMOVE, "", ""))
	if strings.Contains(section(d, "tabs"), "多余的条目") || !strings.HasSuffix(section(d, "tabs"), "- 切换分类保留滚动位置\n\n") {
		t.Fatalf("移除后:\n%q", section(d, "tabs"))
	}
	d = must(edit(pending[0].Hash, pairv1.PointOp_POINT_OP_ACCEPT, "", ""))
	if m := d.Meta("tabs"); len(m.Pending) != 0 || m.ConfirmedHash != d.Section("tabs").Full {
		t.Fatalf("接受后 tabs = %+v", m)
	}

	// 区块因已确认文字被改而待核对时, 接受条目不会让区块变为已确认.
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Base: w.showBase(t, "discover"),
		Content: "分类正文.\n\n- 推荐排序每 {30} 秒刷新\n  - 失败时退避 {3} 次\n- 新增条目\n"}))
	d = w.read(t, doc.KindModule, "discover")
	if !slices.Equal(pendingHeads(d, "tabs"), []string{"新增条目"}) || d.Status(d.Section("tabs")) != doc.StatusPending {
		t.Fatalf("删去已确认条目后:\n%s", d.Raw)
	}
	d = must(edit(d.Pending(d.Section("tabs"))[0].Hash, pairv1.PointOp_POINT_OP_ACCEPT, "", ""))
	if d.Status(d.Section("tabs")) != doc.StatusPending || len(d.Meta("tabs").Pending) != 0 {
		t.Errorf("待核对区块接受条目后:\n%s", d.Raw)
	}
}

// --baseline 只为本次新增的区块写入 confirmed_hash: 新建文档即全部区块, 向骨架追加时即新出现的区块.
func TestUpdateBaseline(t *testing.T) {
	w := newWorkspace(t)
	skeleton := "---\nid: shop\nscope: [\"lib/shop/**\"]\n---\n\n# 选店\n"
	created := must(w.Update(ctx, &pairv1.UpdateRequest{Target: "shop", Content: skeleton + "\n## 入口 {#entry}\n\n入口正文.\n", Baseline: true}))
	d := w.read(t, doc.KindModule, "shop")
	if !created.Created || d.Status(d.Section("entry")) != doc.StatusConfirmed {
		t.Fatalf("新建 = %v\n%s", created, d.Raw)
	}
	// 同时改动已有区块并追加新区块: 只有新区块入库为已确认.
	in := strings.Replace(string(d.Raw), "入口正文.", "入口正文, 补充.", 1) + "\n## 列表 {#list}\n\n列表正文.\n"
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "shop", Base: created.Base, Content: in, Baseline: true}))
	d = w.read(t, doc.KindModule, "shop")
	if d.Status(d.Section("list")) != doc.StatusConfirmed || d.Status(d.Section("entry")) != doc.StatusPending {
		t.Errorf("追加后:\n%s", d.Raw)
	}
	if got := must(w.store.GetConfirmed(d.Meta("list").ConfirmedHash)); string(got) != "## 列表 {#list}\n\n列表正文." {
		t.Errorf("确认原文 = %q", got)
	}
	// 不带 --baseline 追加的区块为待核对.
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "shop#more", Base: w.showBase(t, "shop"), Content: "## 更多 {#more}\n\n更多.\n"}))
	if d = w.read(t, doc.KindModule, "shop"); d.Meta("more") != nil {
		t.Errorf("普通更新写入了 confirmed_hash: %+v", d.Meta("more"))
	}
}

// 工作台就地编辑与 Agent 的更新三路合并, 本次改动到的区块写入新的 confirmed_hash 并清空待核对条目.
func TestEdit(t *testing.T) {
	w := newWorkspace(t)
	conf := must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#tabs"}))
	base := must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Base: conf.Base, Content: "分类正文.\n\n- Agent 补充的条目\n"})).Base
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#stage", Base: base, Content: "Agent 改的舞台.\n"}))
	resp := must(w.Edit(ctx, &pairv1.EditRequest{Target: "discover#tabs", Base: base, Content: "人改的分类正文.\n\n- Agent 补充的条目\n"}))
	d := w.read(t, doc.KindModule, "discover")
	if resp.Base != doc.FileHash(d.Raw) || !strings.Contains(section(d, "stage"), "Agent 改的舞台.") {
		t.Fatalf("合并后:\n%s", d.Raw)
	}
	if m := d.Meta("tabs"); m.ConfirmedHash != d.Section("tabs").Full || len(m.Pending) != 0 ||
		d.Status(d.Section("stage")) != doc.StatusPending || d.Meta("list") != nil {
		t.Errorf("编辑后:\n%s", d.Raw)
	}
	// 同一区块两侧都改时拒绝, 不覆盖他人写入.
	if _, err := w.Edit(ctx, &pairv1.EditRequest{Target: "discover#stage", Base: base, Content: "人改的舞台.\n"}); connect.CodeOf(err) != connect.CodeAborted {
		t.Errorf("冲突编辑 err = %v", err)
	}
	if _, err := w.Edit(ctx, &pairv1.EditRequest{Target: "gone", Base: base, Content: "x"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("编辑不存在的文档 err = %v", err)
	}
}

// 工作台「保存并确认」: 编辑的目标区块即使正文不变也确认并缓存确认原文, 其余区块不受影响.
func TestEditConfirms(t *testing.T) {
	w := newWorkspace(t)
	before := w.read(t, doc.KindModule, "discover")
	must(w.Edit(ctx, &pairv1.EditRequest{Target: "discover#list", Base: w.showBase(t, "discover"), Content: "## 列表 {#list}\n\n列表正文.\n"}))
	d := w.read(t, doc.KindModule, "discover")
	for _, s := range d.Sections {
		if want := s.ID == "list"; (d.Status(s) == doc.StatusConfirmed) != want {
			t.Errorf("%s 已确认 = %v, 期望 %v:\n%s", s.ID, !want, want, d.Raw)
		}
		if section(d, s.ID) != section(before, s.ID) {
			t.Errorf("%s 正文被改动:\n%s", s.ID, section(d, s.ID))
		}
	}
	if diff := must(w.SectionDiff(ctx, &pairv1.SectionDiffRequest{Target: "discover#list"})); !diff.Available {
		t.Error("list 的确认原文未缓存")
	}
}

func TestConfirmThenChanged(t *testing.T) {
	w := newWorkspace(t)
	before := w.read(t, doc.KindModule, "discover")
	conf := must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#tabs"}))
	after := w.read(t, doc.KindModule, "discover")
	if string(after.Raw[after.FrontEnd:]) != string(before.Raw[before.FrontEnd:]) || conf.Base != doc.FileHash(after.Raw) {
		t.Fatal("Confirm 改动了正文字节")
	}
	if m := after.Meta("tabs"); m.ConfirmedHash != after.Section("tabs").Full || len(m.Pending) != 0 {
		t.Fatalf("tabs = %+v", m)
	}
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#tabs", Base: conf.Base, Content: "分类正文, 修正错别字.\n"}))

	d := must(w.GetDoc(ctx, &pairv1.GetDocRequest{Id: "discover"})).Doc
	tabs := d.Sections[slices.IndexFunc(d.Sections, func(s *pairv1.Section) bool { return s.Id == "tabs" })]
	if tabs.Status != pairv1.SectionStatus_SECTION_STATUS_PENDING || tabs.ConfirmedHash != after.Meta("tabs").ConfirmedHash {
		t.Errorf("tabs = %v", tabs)
	}
	diff := must(w.SectionDiff(ctx, &pairv1.SectionDiffRequest{Target: "discover#tabs"}))
	if !diff.Available || diff.Confirmed != "## 分类栏 {#tabs}\n\n分类正文." || !strings.Contains(diff.Current, "修正错别字") {
		t.Errorf("diff = %v", diff)
	}
}

// 合并冲突留下的冲突标记使文档无法解析: scope 仍按可读的 Frontmatter 反查, 只能以完整文档覆盖, 覆盖时沿用确认状态.
func TestUpdateConflictedDoc(t *testing.T) {
	stage := "## 舞台 {#stage}\n\n舞台正文.\n"
	tests := []struct {
		name     string
		conflict func(front, body string) string
	}{
		{"正文冲突", func(front, body string) string {
			return front + strings.Replace(body, stage, "<<<<<<< ours\n"+stage+"甲.\n=======\n"+stage+"乙.\n>>>>>>> theirs\n", 1)
		}},
		{"Frontmatter 冲突", func(front, body string) string {
			inner := strings.TrimSuffix(strings.TrimPrefix(front, "---\n"), "---\n")
			theirs := strings.Replace(inner, "lib/discover/**", "lib/recommend/**", 1)
			return "---\n<<<<<<< ours\n" + inner + "=======\n" + theirs + ">>>>>>> theirs\n---\n" + body
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorkspace(t)
			must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover#stage"}))
			d := w.read(t, doc.KindModule, "discover")
			confirmed := d.Meta("stage").ConfirmedHash
			raw := tt.conflict(string(d.Raw[:d.FrontEnd]), string(d.Raw[d.FrontEnd:]))
			path := w.repo.Path(doc.KindModule, "discover")
			if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
				t.Fatal(err)
			}

			if r := must(w.Lookup(ctx, &pairv1.LookupRequest{Paths: []string{"lib/discover/a.ts"}})).Results[0]; len(r.Docs) != 1 {
				t.Errorf("冲突期间 scope 反查未命中: %v", r)
			}
			show := must(w.Show(ctx, &pairv1.ShowRequest{Target: "discover"}))
			if show.Base != doc.FileHash([]byte(raw)) || !slices.ContainsFunc(show.Doc.Diagnostics, func(g *pairv1.Diagnostic) bool {
				return g.Code == "parse-error" && strings.Contains(g.Message, "未解决的合并冲突")
			}) {
				t.Errorf("show = %v", show.Doc.Diagnostics)
			}
			_, err := w.Update(ctx, &pairv1.UpdateRequest{Target: "discover#stage", Base: show.Base, Content: "舞台甲乙.\n"})
			if err == nil || !strings.Contains(err.Error(), "只能以完整文档覆盖") || !strings.Contains(err.Error(), "修复操作") {
				t.Errorf("按区块更新冲突文档: %v", err)
			}

			// 漏写 Frontmatter 的输入会丢掉 scope, 拒绝写入.
			body := strings.Replace(string(d.Raw[d.FrontEnd:]), "舞台正文.", "舞台甲乙.", 1)
			if _, err := w.Update(ctx, &pairv1.UpdateRequest{Target: "discover", Base: show.Base, Content: body}); err == nil || !strings.Contains(err.Error(), "缺少 Frontmatter") {
				t.Errorf("不带 Frontmatter 的覆盖: %v", err)
			}

			// 原样提交 Frontmatter 时其字节不变, 确认状态保留.
			front := string(d.Raw[:d.FrontEnd])
			must(w.Update(ctx, &pairv1.UpdateRequest{Target: "discover", Base: show.Base, Content: front + body}))
			got := w.read(t, doc.KindModule, "discover")
			if string(got.Raw[:got.FrontEnd]) != front || got.Meta("stage").ConfirmedHash != confirmed || !strings.Contains(section(got, "stage"), "舞台甲乙.") {
				t.Errorf("覆盖后:\n%s", got.Raw)
			}
		})
	}
}

// 搜索匹配开发者看到的文字: 不受花括号、编号与反引号影响, 每个区块只给出第一处.
func TestSearch(t *testing.T) {
	w := newWorkspace(t)
	must(w.Update(ctx, &pairv1.UpdateRequest{Target: "orders", Content: `---
id: orders
scope: ["src/orders/**"]
---

# 订单

买家处理付款之后的事。

## 取消订单 {#cancel}

- (1) 付款后 {30} 分钟内可以 ` + "`Cancel`" + `。
  - 超过 30 分钟时不能取消。

## 退款 {#refund}

退款原路退回。
`}))
	for query, want := range map[string]string{
		"30 分钟":     "cancel:付款后 30 分钟内可以 Cancel。",
		"cancel 付款": "cancel:付款后 30 分钟内可以 Cancel。",
		"退款":        "refund:",
		"买家":        ":买家处理付款之后的事。",
		"sec-none":  "",
		" ":         "",
	} {
		var got []string
		for _, h := range must(w.Search(ctx, &pairv1.SearchRequest{Query: query})).Hits {
			if h.DocId == "orders" {
				got = append(got, h.SectionId+":"+h.Text)
			}
		}
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("%q: got %q, want %q", query, s, want)
		}
	}
}

// lookup 的参数是目录时按其中未被忽略的文件反查, 结果取并集; 被 .gitignore 忽略的目录不命中.
func TestLookupDirectory(t *testing.T) {
	w := newWorkspace(t)
	for _, p := range []string{"lib/discover/a.ts", "lib/discover/b.ts", "lib/other/c.ts", "lib/discover/out/d.ts"} {
		p = filepath.Join(w.repo.Root(), p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(w.repo.Root(), ".gitignore"), []byte("lib/discover/out/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 刚新建的空目录展开不出文件, 按目录自身匹配.
	if err := os.MkdirAll(filepath.Join(w.repo.Root(), "lib/discover/widgets"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := must(w.Lookup(ctx, &pairv1.LookupRequest{Paths: []string{"lib", ".", "lib/other", "lib/discover/out", "lib/new/e.ts", "lib/discover/widgets"}})).Results
	var got [][]string
	for _, r := range res {
		var ids []string
		for _, d := range r.Docs {
			ids = append(ids, d.Id)
		}
		got = append(got, ids)
	}
	if want := [][]string{{"discover"}, {"discover"}, nil, nil, nil, {"discover"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("lookup = %v, want %v", got, want)
	}

	// 文件全被 ignore_globs 忽略的目录报告为已忽略, 与逐个文件反查一致.
	for p, content := range map[string]string{"lib/discover/spec/a_test.ts": "", ".pair/config.toml": "ignore_globs = [\"**/*_test.ts\"]\n"} {
		if err := os.MkdirAll(filepath.Join(w.repo.Root(), filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.repo.Root(), p), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if r := must(w.Lookup(ctx, &pairv1.LookupRequest{Paths: []string{"lib/discover/spec"}})).Results[0]; !r.Ignored || len(r.Docs) != 0 {
		t.Errorf("lookup lib/discover/spec = %v", r)
	}
}

// 撤销把文档恢复到写入前的原字节, 可以逐步撤销; 写入之后又有改动时拒绝.
func TestUndo(t *testing.T) {
	w := newWorkspace(t)
	read := func() string { return string(must(os.ReadFile(w.repo.Path(doc.KindModule, "discover")))) }
	confirmed := must(w.Confirm(ctx, &pairv1.ConfirmRequest{Target: "discover"}))
	afterConfirm := read()
	list := must(w.GetDoc(ctx, &pairv1.GetDocRequest{Id: "discover"})).Doc.Sections[2]
	removed := must(w.EditPoint(ctx, &pairv1.EditPointRequest{Target: "discover#list", Point: list.Points[0].Hash, Op: pairv1.PointOp_POINT_OP_REMOVE}))
	if strings.Contains(read(), "列表正文.") {
		t.Fatal("条目没有移除")
	}
	if _, err := w.Undo(ctx, &pairv1.UndoRequest{DocId: "discover", Base: confirmed.Base, Previous: confirmed.Previous}); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("之后又有改动 err = %v", err)
	}
	must(w.Undo(ctx, &pairv1.UndoRequest{DocId: "discover", Base: removed.Base, Previous: removed.Previous}))
	if got := read(); got != afterConfirm {
		t.Errorf("撤销移除后:\n%s", got)
	}
	must(w.Undo(ctx, &pairv1.UndoRequest{DocId: "discover", Base: confirmed.Base, Previous: confirmed.Previous}))
	if got := read(); got != discover {
		t.Errorf("撤销确认后:\n%s", got)
	}
}
