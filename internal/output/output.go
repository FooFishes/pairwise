// Package output 把常驻进程的响应渲染成面向模型的文本, CLI 与 MCP Server 共用:
// 先给结果, 成功时附带下一步, 失败时附带可直接执行的修复操作.
package output

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
)

// PendingHint 是待核对区块与待核对条目附带的固定提示.
const (
	pendingNote = "非强制规则，与实测结果或新需求冲突时可修订，必要时发起 ask 决策"
	PendingHint = "待核对：" + pendingNote
)

// Text 累积输出文本.
type Text struct{ strings.Builder }

// Line 按格式写入一行.
func (t *Text) Line(format string, args ...any) {
	fmt.Fprintf(&t.Builder, format, args...)
	t.WriteByte('\n')
}

// List 在 items 非空时写入标题行与逐条列表.
func (t *Text) List(title string, items []string) {
	if len(items) == 0 {
		return
	}
	t.Line("%s", title)
	for _, it := range items {
		t.Line("- %s", it)
	}
}

// Diag 写入一条诊断与修复操作.
func (t *Text) Diag(d *pairv1.Diagnostic) {
	loc := d.Path
	if d.Line > 0 {
		loc += ":" + strconv.Itoa(int(d.Line))
	}
	sev := "错误"
	if d.Severity == pairv1.Severity_SEVERITY_WARNING {
		sev = "警告"
	}
	t.Line("%s: %s [%s] %s", loc, sev, d.Code, d.Message)
	if d.Fix != "" {
		t.Line("  修复操作：%s", d.Fix)
	}
}

type count struct {
	name string
	n    int32
}

// counts 把非零计数拼成 "待核对 2, 待核对条目 3" 的形式, 全为零时返回空字符串.
func counts(cs ...count) string {
	var parts []string
	for _, c := range cs {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", c.name, c.n))
		}
	}
	return strings.Join(parts, "，")
}

var kindNames = map[pairv1.DocKind]string{
	pairv1.DocKind_DOC_KIND_MODULE: "模块",
	pairv1.DocKind_DOC_KIND_FLOW:   "流程",
}

var docKinds = []pairv1.DocKind{pairv1.DocKind_DOC_KIND_MODULE, pairv1.DocKind_DOC_KIND_FLOW}

// Status 渲染 pair status.
func Status(res *pairv1.StatusResponse) string {
	var t Text
	t.Line("工作树：%s，分支：%s", res.Root, res.Branch)
	n := map[pairv1.DocKind]int32{}
	var pending []string
	for _, d := range res.Docs {
		n[d.Kind]++
		if c := counts(count{"待核对区块", d.PendingCount}, count{"待核对条目", d.PointCount}); c != "" {
			pending = append(pending, d.Id+"："+c)
		}
	}
	var cs []count
	for _, k := range docKinds {
		cs = append(cs, count{kindNames[k], n[k]})
	}
	t.Line("文档：%s", cmpOr(counts(cs...), "无"))
	t.List("待核对（"+pendingNote+"）：", pending)
	if res.Waiting > 0 {
		t.Line("等待开发者回应的请求：%d", res.Waiting)
	}
	if c := counts(count{"错误", res.ErrorCount}, count{"警告", res.WarningCount}); c != "" {
		t.Line("校验：%s", c)
	}
	var next []string
	if len(res.Docs) == 0 {
		next = append(next, "尚无文档：按 `pair init` 输出的轻迁移指引先创建模块骨架")
	}
	if res.ErrorCount > 0 {
		next = append(next, "执行 `pair check` 查看并修复校验错误")
	}
	if len(pending) > 0 || res.Waiting > 0 {
		next = append(next, "开发者执行 `pair serve --open`，在工作台核对待核对内容并回应等待中的请求")
	}
	t.List("下一步：", cmpOrList(next, "暂无待处理事项"))
	return t.String()
}

// List 渲染 pair list, kind 为零值时列出全部类型.
func List(res *pairv1.ListDocsResponse, kind pairv1.DocKind) string {
	var t Text
	for _, k := range docKinds {
		if kind != pairv1.DocKind_DOC_KIND_UNSPECIFIED && k != kind {
			continue
		}
		var items []string
		for _, d := range res.Docs {
			if d.Kind != k {
				continue
			}
			s := d.Id
			if d.Title != "" {
				s += " " + d.Title
			}
			if d.Group != "" {
				s += " [" + d.Group + "]"
			}
			s += "（" + d.Path + "）"
			if c := counts(count{"区块", d.SectionCount}, count{"待核对", d.PendingCount}, count{"待核对条目", d.PointCount},
				count{"过渡项", d.WorkaroundCount}); c != "" {
				s += "：" + c
			}
			items = append(items, s)
		}
		if len(items) > 0 || kind != pairv1.DocKind_DOC_KIND_UNSPECIFIED {
			t.Line("%s（%d）：", kindNames[k], len(items))
			for _, it := range items {
				t.Line("- %s", it)
			}
		}
	}
	switch {
	case len(res.Docs) > 0:
		t.Line("下一步：执行 `pair show <id>` 查看内容与基准哈希")
	case kind == pairv1.DocKind_DOC_KIND_FLOW:
		t.Line("下一步：执行 `pair update <id> --kind flow <<'EOF'`（或 `--file <doc.md>`）创建流程文档")
	default:
		t.Line("下一步：执行 `pair update <id> --kind module <<'EOF'`（或 `--file <doc.md>`）创建模块文档")
	}
	return t.String()
}

// baseNote 说明基准哈希覆盖的范围.
func baseNote(d *pairv1.Doc) string {
	if len(d.GetSketches()) > 0 {
		return fmt.Sprintf("%s 及其草图的基准哈希", d.GetPath())
	}
	return fmt.Sprintf("%s 的整文件基准哈希", d.GetPath())
}

// Show 渲染 pair show: 原文原样输出, 可直接作为 update 的输入底稿; 其后按区块顺序标注两层状态与待核对条目.
// sketch 为真时只输出所请求范围的草图源码.
func Show(res *pairv1.ShowResponse, sketch bool) string {
	if sketch {
		return showSketches(res)
	}
	var t Text
	t.WriteString(res.Content)
	if !strings.HasSuffix(res.Content, "\n") {
		t.WriteByte('\n')
	}
	t.Line("")
	d := res.GetDoc()
	t.Line("base: %s（%s）", res.Base, baseNote(d))
	// 无法解析的文档不能按区块合并, 只能以完整文档覆盖.
	if i := slices.IndexFunc(d.GetDiagnostics(), func(g *pairv1.Diagnostic) bool { return g.Code == "parse-error" }); i >= 0 {
		t.Line("该文件无法解析：%s", d.Diagnostics[i].Message)
		t.Line("下一步：提交完整文档（含 Frontmatter）覆盖该文件：`pair update %s --base %s <<'EOF'`（或 `--file <doc.md>`）", d.GetId(), res.Base)
		return t.String()
	}
	var states []string
	for _, s := range d.GetSections() {
		if res.SectionId != "" && s.Id != res.SectionId {
			continue
		}
		line := fmt.Sprintf("#%s「%s」：已确认", s.Id, s.Title)
		if s.Status != pairv1.SectionStatus_SECTION_STATUS_CONFIRMED {
			line = fmt.Sprintf("#%s「%s」：待核对（%s）", s.Id, s.Title, pendingNote)
		}
		for _, p := range pendingPoints(s.Points) {
			first, _, _ := strings.Cut(strings.TrimSpace(p.Block.GetMarkdown()), "\n")
			line += fmt.Sprintf("\n  - 待核对条目：%s（%s）", first, PendingHint)
		}
		states = append(states, line)
	}
	t.List("区块状态（已确认规则必须遵守）：", states)
	var sketches []string
	for _, s := range d.GetSketches() {
		sec, _, _ := strings.Cut(s.Key, "/")
		if res.SectionId != "" && sec != res.SectionId {
			continue
		}
		line := fmt.Sprintf("%s「%s」：%s", sketchPlace(s.Key), s.Title, s.Path)
		if !s.Exists {
			line += "（文件不存在）"
		}
		sketches = append(sketches, line)
	}
	if len(sketches) > 0 {
		read := fmt.Sprintf("`pair show %s#<sec> --sketch`", d.GetId())
		if res.SectionId != "" {
			read = fmt.Sprintf("`pair show %s#%s --sketch`", d.GetId(), res.SectionId)
		}
		t.List(fmt.Sprintf("草图（源码不在此输出；需要修改草图时执行 %s 读取，总览草图执行 `pair show %s --overview`）：", read, d.GetId()), sketches)
	}
	if res.SectionId == "" {
		t.Line("下一步：更新单个区块执行 `pair update %s#<sec> --base %s <<'EOF'`（仅输入该区块）；"+
			"提交完整文档（含 Frontmatter）执行 `pair update %[1]s --base %[2]s <<'EOF'`（或 `--file <doc.md>`）", d.GetId(), res.Base)
		return t.String()
	}
	t.Line("下一步：修改后执行 `pair update %s#%s --base %s <<'EOF'` 提交；输入首行为 `## 标题 {#%[2]s}` 时整体替换区块，"+
		"否则保留原标题仅替换正文；草图引用原样保留时草图文件不变", d.GetId(), res.SectionId, res.Base)
	return t.String()
}

// sketchPlace 返回草图位置的说法: 总览、区块 #sec 或小节 #sec/sub.
func sketchPlace(key string) string {
	if key == "" {
		return "总览"
	}
	return "#" + key
}

// showSketches 渲染 show --sketch 与 --overview: 每张草图以文件路径开头, 其后是源码.
func showSketches(res *pairv1.ShowResponse) string {
	var t Text
	d := res.GetDoc()
	target := d.GetId()
	if res.SectionId != "" {
		target += "#" + res.SectionId
	}
	if len(res.Sketches) == 0 {
		t.Line("%s 没有草图引用", target)
		t.Line("下一步：需要草图时，在单元的说明之后加入引用 ```` ```sketch <标题> ```` 与结束行 ```` ``` ````，与草图一起执行 `pair update %s --sketch <文件> --base %s` 写入", target, res.Base)
		return t.String()
	}
	var flags []string
	for _, s := range res.Sketches {
		t.Line("==> %s（%s「%s」）<==", s.Path, sketchPlace(s.Key), s.Title)
		if s.Exists {
			t.WriteString(s.Content)
			if !strings.HasSuffix(s.Content, "\n") {
				t.WriteByte('\n')
			}
		} else {
			t.Line("（文件不存在）")
		}
		t.Line("")
		switch s.Key {
		case "":
			flags = append(flags, "--overview <文件>")
		case res.SectionId:
			flags = append(flags, "--sketch <文件>")
		default:
			flags = append(flags, "--sketch "+s.Key+"=<文件>")
		}
	}
	t.Line("base: %s（%s）", res.Base, baseNote(d))
	t.Line("下一步：修改后执行 `pair update %s %s --base %s` 交回；只交回改动的草图，规则里的编号 (3) 与草图元素的 n=\"3\" 在同一次写入中对应", target, strings.Join(flags, " "), res.Base)
	return t.String()
}

// SketchConflict 是草图合并驱动报告冲突时写给 Git 输出的提示.
func SketchConflict(path string) string {
	var t Text
	t.Line("草图 %s 在两个分支都被改动，Pairwise 不自动合并草图。", path)
	t.Line("工作树中保留的是 HEAD 的版本。")
	t.Line("修复操作：")
	t.Line("  git checkout --ours %s   # 保留 HEAD 的版本", path)
	t.Line("  git checkout --theirs %s # 改用另一侧的版本", path)
	t.Line("  git add %s", path)
	return t.String()
}

// Exported 渲染 pair export --out 的结果.
func Exported(dir string, files []string) string {
	var t Text
	t.Line("已导出 %d 篇文档到 %s：", len(files), dir)
	for _, f := range files {
		t.Line("- %s", f)
	}
	t.Line("下一步：导出结果只供阅读，不提交进仓库；文档有改动时重新执行 `pair export --out %s`", dir)
	return t.String()
}

// pendingPoints 返回条目树中最外层的待核对条目.
func pendingPoints(ps []*pairv1.Point) []*pairv1.Point {
	var out []*pairv1.Point
	for _, p := range ps {
		if p.Pending {
			out = append(out, p)
		} else {
			out = append(out, pendingPoints(p.Children)...)
		}
	}
	return out
}

// Lookup 渲染 pair lookup.
func Lookup(res *pairv1.LookupResponse) string {
	var t Text
	var matched, unmatched bool
	for _, r := range res.Results {
		switch {
		case r.Path == ".." || strings.HasPrefix(r.Path, "../"):
			t.Line("%s：不在当前工作树内，与本仓库的模块文档无关", r.Path)
		case r.Ignored:
			t.Line("%s：已被 config.toml 中的 ignore_globs 忽略，不受 `pair check --diff` 约束", r.Path)
		case len(r.Docs) == 0:
			unmatched = true
			t.Line("%s：未命中任何模块 scope", r.Path)
		default:
			matched = true
			t.Line("%s：", r.Path)
			for _, d := range r.Docs {
				s := d.Id
				if d.Title != "" {
					s += " " + d.Title
				}
				t.Line("- %s（%s）", s, d.Path)
			}
		}
	}
	if matched {
		t.Line("下一步：执行 `pair show <id>` 查看模块规则；修改源码涉及规则变更时使用 `pair update` 同步文档")
	}
	if unmatched {
		t.Line("下一步：若未命中的源码属于新子系统，执行 `pair update <id> --kind module <<'EOF'`（或 `--file <doc.md>`）新建模块并在 scope 中覆盖")
	}
	if !matched && !unmatched {
		t.Line("下一步：这些路径无需同步文档")
	}
	return t.String()
}

// Update 渲染 pair update, target 是请求的定位路径.
func Update(target string, res *pairv1.UpdateResponse) string {
	var t Text
	switch {
	case res.Created:
		t.Line("已新建 %s（%s）", res.DocId, res.Path)
	case res.Changed:
		t.Line("已更新 %s（%s）", target, res.Path)
	default:
		t.Line("%s 内容无变化（%s）", target, res.Path)
	}
	t.Line("新 base: %s", res.Base)
	t.Line("下一步：继续修改该文档时携带 `--base %s`", res.Base)
	return t.String()
}

// Delete 渲染 pair delete.
func Delete(res *pairv1.DeleteResponse) string {
	var t Text
	notes := 0
	for _, d := range res.Docs {
		t.Line("已删除 %s（%s）", d.Id, d.Path)
		for _, s := range d.Sketches {
			t.Line("- 草图 %s", s)
		}
		if d.QueuedNotes > 0 {
			t.Line("- 开发者对该文档有 %d 条意见还没有送出，意见保留在工作台的意见页", d.QueuedNotes)
			notes += int(d.QueuedNotes)
		}
	}
	if notes > 0 {
		t.Line("下一步：执行 `pair check` 确认没有遗留的引用；未送出的意见由开发者决定送出或删除")
	} else {
		t.Line("下一步：执行 `pair check` 确认没有遗留的引用")
	}
	return t.String()
}

// Confirm 渲染 pair confirm.
func Confirm(res *pairv1.ConfirmResponse) string {
	var t Text
	t.Line("已确认 %s：%s（已写入 confirmed_hash 并清空待核对条目）", res.DocId, strings.Join(res.Sections, ", "))
	t.Line("新 base: %s", res.Base)
	t.Line("下一步：继续修改该文档时携带 `--base %s`；后续改动这些区块将重新变为待核对", res.Base)
	return t.String()
}

// Request 渲染 ask 或 review 请求的当前结果: 仍在等待、开发者的回应或已取消.
func Request(r *pairv1.Interaction) string {
	var t Text
	switch r.State {
	case pairv1.InteractionState_INTERACTION_STATE_PENDING:
		t.Line("请求 %s「%s」仍在等待开发者回应", r.Id, r.Title)
		t.Line("下一步：执行 `pair wait %s` 继续等待；开发者可执行 `pair serve --open` 在工作台回应", r.Id)
	case pairv1.InteractionState_INTERACTION_STATE_CANCELLED:
		t.Line("请求 %s「%s」已取消，未收到开发者回应", r.Id, r.Title)
		t.Line("下一步：如实告知开发者该请求未收到回应，不要自行假定结论")
	default:
		if r.Kind == pairv1.InteractionKind_INTERACTION_KIND_REVIEW {
			review(&t, r)
		} else {
			ask(&t, r)
		}
	}
	return t.String()
}

func ask(t *Text, r *pairv1.Interaction) {
	card, a := r.GetAsk(), r.GetAnswer()
	t.Line("请求 %s「%s」", r.Id, r.Title)
	def := card.GetDefaultOption()
	if i := slices.IndexFunc(card.GetOptions(), func(o *pairv1.BlockItem) bool { return o.Id == def }); i >= 0 {
		def += "（" + card.Options[i].Title + "）"
	}
	switch {
	case r.State == pairv1.InteractionState_INTERACTION_STATE_SKIPPED && card.GetDefaultOption() != "":
		t.Line("开发者选择使用默认方案 %s", def)
	case r.State == pairv1.InteractionState_INTERACTION_STATE_SKIPPED:
		t.Line("开发者暂不决定")
	case len(a.GetPicks()) > 0:
		var picks []string
		for _, p := range a.Picks {
			picks = append(picks, fmt.Sprintf("%s（%s）", p.Id, p.Title))
		}
		t.Line("开发者选择方案 %s", strings.Join(picks, "、"))
		if a.Note != "" {
			t.Line("备注：%s", a.Note)
		}
	default:
		t.Line("开发者回复：%s", a.GetReply())
	}
	if card.GetDefaultOption() != "" {
		t.Line("default_option: %s", def)
	}
	if len(card.GetTargets()) > 0 {
		t.Line("targets: %s", strings.Join(card.Targets, ", "))
	}
	switch {
	case r.State != pairv1.InteractionState_INTERACTION_STATE_SKIPPED:
		t.Line("下一步：按开发者结论继续执行；若涉及文档变更，使用 `pair update` 同步受影响的区块")
	case card.GetDefaultOption() != "":
		t.Line("下一步：按默认方案 %s 继续执行", card.DefaultOption)
	default:
		t.Line("下一步：暂不就此取舍做决定，继续推进其余无关工作")
	}
}

var outcomeNames = map[string]string{
	"noted": "已附意见", "edited": "开发者已编辑", "confirmed": "开发者已确认", "pending": "仍待核对", "untouched": "未改动",
}

func review(t *Text, r *pairv1.Interaction) {
	a := r.GetAnswer()
	t.Line("请求 %s「%s」：开发者已完成审阅", r.Id, r.Title)
	if a.GetComment() != "" {
		t.Line("总体意见：%s", a.Comment)
	}
	for _, o := range a.GetSections() {
		t.Line("- %s：%s", o.Target, outcomeNames[o.Outcome])
		if o.Diff != "" {
			t.Line("  相对审阅起点的改动：")
			for l := range strings.Lines(o.Diff) {
				t.WriteString("    " + l)
			}
			if !strings.HasSuffix(o.Diff, "\n") {
				t.WriteByte('\n')
			}
		}
	}
	if notes := a.GetNotes(); len(notes) > 0 {
		t.Line("意见：")
		noteList(t, notes)
	}
	var bases []string
	for _, b := range a.GetBases() {
		bases = append(bases, b.DocId+" "+b.Base)
	}
	if len(bases) > 0 {
		t.Line("最新 base: %s", strings.Join(bases, ", "))
	}
	if len(a.GetNotes()) > 0 || a.GetComment() != "" {
		t.Line("下一步：按意见修改，使用上述最新 base 执行 `pair update <doc#sec> --base <hash> <<'EOF'`；开发者编辑过的内容已是最新，不要改回")
	} else {
		t.Line("下一步：开发者无修改意见，继续执行；开发者编辑过的内容已是最新，不要改回")
	}
}

// Check 渲染 pair check. diff 表示执行了 --diff, changed 是其中排除忽略路径后的改动源码数, rerun 是原样重新执行本次检查的命令.
func Check(diags []*pairv1.Diagnostic, diff bool, changed int, rerun string) string {
	var t Text
	var errs, warns int32
	for _, d := range diags {
		t.Diag(d)
		if d.Severity == pairv1.Severity_SEVERITY_WARNING {
			warns++
		} else {
			errs++
		}
	}
	if errs > 0 {
		t.Line("检查未通过：%s", counts(count{"错误", errs}, count{"警告", warns}))
		t.Line("下一步：按各条「修复操作」处理后，重新执行 `%s`", rerun)
		return t.String()
	}
	if warns > 0 {
		t.Line("检查通过，警告 %d", warns)
	} else {
		t.Line("检查通过")
	}
	if diff {
		t.Line("联动检查：改动源码 %d 个，命中 scope 的模块文档均已更新", changed)
	}
	if warns > 0 {
		t.Line("下一步：按各条「修复操作」处理警告；`pair check --strict` 会将警告视为错误")
	} else {
		t.Line("下一步：无需处理")
	}
	return t.String()
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func cmpOrList(items []string, def string) []string {
	if len(items) == 0 {
		return []string{def}
	}
	return items
}

// Serve 渲染 pair serve: 常驻进程信息、当前目录所在的项目 (不在已初始化的工作树中时为 nil) 与工作台地址.
func Serve(ping *pairv1.PingResponse, project *pairv1.Project, url string, auth bool) string {
	var t Text
	t.Line("常驻进程运行中：PID %d，版本 %s", ping.Pid, ping.Version)
	if project != nil {
		t.Line("当前项目：%s（%s）", project.Name, project.Root)
	}
	t.Line("工作台地址：%s", url)
	if auth {
		t.Line("下一步：在浏览器中打开该地址；地址包含一次性访问令牌，首次打开后即作废，如需新地址请重新执行 `pair serve`")
	} else {
		t.Line("下一步：在浏览器中打开该地址，地址固定，可以收藏后直接打开")
	}
	return t.String()
}

// ProjectAdded 渲染 pair project add.
func ProjectAdded(p *pairv1.Project) string {
	var t Text
	t.Line("已登记项目：%s（%s），ID %s", p.Name, p.Root, p.Id)
	t.Line("下一步：执行 `pair serve --open` 在工作台中查看")
	return t.String()
}

// ProjectRemoved 渲染 pair project remove.
func ProjectRemoved(p *pairv1.Project) string {
	var t Text
	t.Line("已移除项目：%s（%s）", p.Name, p.Root)
	t.Line("下一步：无需处理，工作树中的文件未被改动；在该项目中再次执行 pair 命令时将重新登记")
	return t.String()
}

// Projects 渲染 pair project list.
func Projects(res *pairv1.ListProjectsResponse) string {
	var t Text
	if len(res.Projects) == 0 {
		t.Line("项目：无")
		t.Line("下一步：在已初始化的工作树中执行 `pair project add` 登记项目")
		return t.String()
	}
	var broken bool
	for _, p := range res.Projects {
		t.Line("%s  %s  %s", p.Id, p.Name, p.Root)
		if p.Error != "" {
			broken = true
			t.Line("  无法打开：%s", strings.ReplaceAll(p.Error, "\n", "\n  "))
		}
	}
	if broken {
		t.Line("下一步：按各项目的修复操作处理无法打开的项目")
	} else {
		t.Line("下一步：执行 `pair serve --open` 在工作台中查看全部项目")
	}
	return t.String()
}

// Notes 把开发者写下的意见整理成带位置的文字, 供开发者复制后粘贴给 Agent. 意见按写下的顺序排列.
func Notes(notes []*pairv1.Note) string {
	var t Text
	t.Line("开发者在工作台写了 %d 条意见：", len(notes))
	t.WriteByte('\n')
	noteList(&t, notes)
	t.WriteByte('\n')
	t.Line("下一步：逐条处理上述意见；需要修改文档时，先执行 `pair show <文档>#<区块>` 读取最新内容与 base，再执行 `pair update <文档>#<区块> --base <hash>` 写入")
	return t.String()
}

// noteList 逐条写出意见的位置、原文与文字.
func noteList(t *Text, notes []*pairv1.Note) {
	for i, n := range notes {
		if i > 0 {
			t.WriteByte('\n')
		}
		t.Line("%d. 位置：%s", i+1, NotePlace(n.Place))
		if q := n.Place.GetQuote(); q != "" && !n.Place.GetSketch() {
			t.Line("   原文：")
			for l := range strings.Lines(strings.TrimRight(q, "\n")) {
				t.WriteString("   > " + strings.TrimRight(l, "\n") + "\n")
			}
		}
		lines := strings.Split(strings.TrimSpace(n.Text), "\n")
		t.Line("   意见：%s", lines[0])
		for _, l := range lines[1:] {
			t.Line("   %s", l)
		}
	}
}

// NotePlace 写出意见的位置: 文档、区块, 以及条目、草图或草图中的元素.
func NotePlace(p *pairv1.NotePlace) string {
	s := p.GetDoc()
	if p.GetDocTitle() != "" {
		s += "「" + p.DocTitle + "」"
	}
	if p.GetSection() != "" {
		s = p.Doc + "#" + p.Section
		if p.SectionTitle != "" {
			s += "「" + p.SectionTitle + "」"
		}
	}
	switch {
	case p.GetSketch():
		s += "的草图"
		if p.SketchTitle != "" {
			s += "「" + p.SketchTitle + "」"
		}
		if p.Num > 0 {
			s += fmt.Sprintf("中编号为 (%d) 的元素", p.Num)
		}
	case p.GetQuote() != "" && p.Num > 0:
		s += fmt.Sprintf("中编号为 (%d) 的条目", p.Num)
	case p.GetQuote() != "":
		s += "中的条目"
	}
	return s
}
