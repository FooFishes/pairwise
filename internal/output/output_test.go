package output

import (
	"strings"
	"testing"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
)

func TestRender(t *testing.T) {
	card := &pairv1.AskCard{
		Options:       []*pairv1.BlockItem{{Id: "opt-a", Title: "剔除"}, {Id: "opt-b", Title: "保留"}},
		Targets:       []string{"discover#list"},
		DefaultOption: "opt-a",
	}
	ask := func(state pairv1.InteractionState, c *pairv1.AskCard, a *pairv1.Answer) string {
		return Request(&pairv1.Interaction{Id: "r-1", Title: "歇业门店", Kind: pairv1.InteractionKind_INTERACTION_KIND_ASK, State: state, Ask: c, Answer: a})
	}
	tests := []struct {
		name, got, want string
	}{
		{
			name: "show 原文原样输出, 其后标注区块状态与待核对条目",
			got: Show(&pairv1.ShowResponse{Content: "## 列表 {#list}\n正文\n", SectionId: "list", Base: "a84f21c09e12", Doc: &pairv1.Doc{
				Id: "discover", Path: ".pair/modules/discover.md",
				Sections: []*pairv1.Section{{Id: "list", Title: "列表", Status: pairv1.SectionStatus_SECTION_STATUS_PENDING, Points: []*pairv1.Point{
					{Hash: "1", Block: &pairv1.Block{Markdown: "已确认条目"}, Children: []*pairv1.Point{
						{Hash: "2", Pending: true, Block: &pairv1.Block{Markdown: "共用排序\n第二行"}}}},
				}}},
				Sketches: []*pairv1.Sketch{{Key: "list", Title: "列表草图", Path: ".pair/artifacts/discover/list.html", Exists: true}, {Key: "other", Title: "别的"}},
			}}, false),
			want: "## 列表 {#list}\n正文\n\n" +
				"base: a84f21c09e12（.pair/modules/discover.md 及其草图的基准哈希）\n" +
				"区块状态（已确认规则必须遵守）：\n" +
				"- #list「列表」：待核对（" + pendingNote + "）\n" +
				"  - 待核对条目：共用排序（" + PendingHint + "）\n" +
				"草图（源码不在此输出；需要修改草图时执行 `pair show discover#list --sketch` 读取，总览草图执行 `pair show discover --overview`）：\n" +
				"- #list「列表草图」：.pair/artifacts/discover/list.html\n" +
				"下一步：修改后执行 `pair update discover#list --base a84f21c09e12 <<'EOF'` 提交；输入首行为 `## 标题 {#list}` 时整体替换区块，" +
				"否则保留原标题仅替换正文；草图引用原样保留时草图文件不变\n",
		},
		{
			name: "show --sketch 只输出草图源码",
			got: Show(&pairv1.ShowResponse{SectionId: "list", Base: "b", Doc: &pairv1.Doc{Id: "discover", Path: ".pair/modules/discover.md",
				Sketches: []*pairv1.Sketch{{Key: "list"}}},
				Sketches: []*pairv1.Sketch{
					{Key: "list", Title: "列表", Path: ".pair/artifacts/discover/list.html", Exists: true, Content: "<sketch></sketch>\n"},
					{Key: "list/day", Title: "白天", Path: ".pair/artifacts/discover/list/day.html"},
				}}, true),
			want: "==> .pair/artifacts/discover/list.html（#list「列表」）<==\n<sketch></sketch>\n\n" +
				"==> .pair/artifacts/discover/list/day.html（#list/day「白天」）<==\n（文件不存在）\n\n" +
				"base: b（.pair/modules/discover.md 及其草图的基准哈希）\n" +
				"下一步：修改后执行 `pair update discover#list --sketch <文件> --sketch list/day=<文件> --base b` 交回；只交回改动的草图，规则里的编号 (3) 与草图元素的 n=\"3\" 在同一次写入中对应\n",
		},
		{
			name: "ask 选方案",
			got:  ask(pairv1.InteractionState_INTERACTION_STATE_ANSWERED, card, &pairv1.Answer{Picks: []*pairv1.Pick{{Id: "opt-b", Title: "保留"}}, Note: "先保留"}),
			want: "请求 r-1「歇业门店」\n开发者选择方案 opt-b（保留）\n备注：先保留\ndefault_option: opt-a（剔除）\ntargets: discover#list\n" +
				"下一步：按开发者结论继续执行；若涉及文档变更，使用 `pair update` 同步受影响的区块\n",
		},
		{
			name: "ask 没有默认方案时跳过即暂不决定",
			got:  ask(pairv1.InteractionState_INTERACTION_STATE_SKIPPED, &pairv1.AskCard{}, &pairv1.Answer{}),
			want: "请求 r-1「歇业门店」\n开发者暂不决定\n下一步：暂不就此取舍做决定，继续推进其余无关工作\n",
		},
		{
			name: "仍在等待时给出续等命令",
			got:  ask(pairv1.InteractionState_INTERACTION_STATE_PENDING, card, nil),
			want: "请求 r-1「歇业门店」仍在等待开发者回应\n下一步：执行 `pair wait r-1` 继续等待；开发者可执行 `pair serve --open` 在工作台回应\n",
		},
		{
			name: "review 带回判定、意见、差异与最新 base",
			got: Request(&pairv1.Interaction{Id: "r-2", Title: "审阅 discover", Kind: pairv1.InteractionKind_INTERACTION_KIND_REVIEW,
				State: pairv1.InteractionState_INTERACTION_STATE_ANSWERED, Answer: &pairv1.Answer{
					Sections: []*pairv1.ReviewOutcome{
						{Target: "discover#stage", Outcome: "noted"},
						{Target: "discover#tabs", Outcome: "edited", Diff: "-旧\n+新\n"},
						{Target: "discover#list", Outcome: "pending"},
					},
					Notes: []*pairv1.Note{{Id: "n-1", Text: "写高度", Place: &pairv1.NotePlace{Doc: "discover", Section: "stage", SectionTitle: "舞台", Quote: "舞台正文.", Num: 3}}},
					Bases: []*pairv1.DocBase{{DocId: "discover", Base: "b1"}},
				}}),
			want: "请求 r-2「审阅 discover」：开发者已完成审阅\n- discover#stage：已附意见\n- discover#tabs：开发者已编辑\n" +
				"  相对审阅起点的改动：\n    -旧\n    +新\n- discover#list：仍待核对\n" +
				"意见：\n1. 位置：discover#stage「舞台」中编号为 (3) 的条目\n   原文：\n   > 舞台正文.\n   意见：写高度\n最新 base: discover b1\n" +
				"下一步：按意见修改，使用上述最新 base 执行 `pair update <doc#sec> --base <hash> <<'EOF'`；开发者编辑过的内容已是最新，不要改回\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("输出:\n%s\n期望:\n%s", tt.got, tt.want)
			}
		})
	}
	if got := Request(&pairv1.Interaction{Id: "r-3", State: pairv1.InteractionState_INTERACTION_STATE_CANCELLED}); !strings.Contains(got, "未收到开发者回应") {
		t.Errorf("取消 = %s", got)
	}
}
