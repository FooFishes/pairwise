package check

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/repo"
)

// newRepo 在临时目录中初始化分支为 main 的仓库, 写入 files 并隔离用户与系统级 git 配置.
func newRepo(t *testing.T, files map[string]string) (r *repo.Repo, git func(args ...string)) {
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
	git = func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	writeFiles(t, root, files)
	if r, err = repo.Open(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	return r, git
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

func load(t *testing.T, r *repo.Repo) *repo.Index {
	t.Helper()
	ix, err := r.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

const (
	discover = `---
id: discover
scope:
  - "src/discover/**"
---

# 发现页

## 列表 {#list}

列表按时段展示。

` + "```scenarios 时段 {#states}\n#### 白天 {#day}\n白天展示\n```" + `

- 列表按时间排序。
`
	pickShop = `---
id: pick-shop
scope:
  - "src/shop/**"
---

## 列表 {#list}

与 @discover#list 的白天场景 @discover#states/day 一致, 本页 @pick-shop#list.

- 规则。
`
	meal = `---
id: meal
---

## 步骤 {#steps}

先看 @discover#list, 再看 @pick-shop#list.

- 规则。
`
)

func TestRun(t *testing.T) {
	base := map[string]string{
		".pair/modules/discover.md":  discover,
		".pair/modules/pick-shop.md": pickShop,
		".pair/flows/meal.md":        meal,
		".pair/notes/closed-shop.md": "---\nid: other\n---\n", // modules/ 与 flows/ 以外的文件不加载也不校验
	}
	tests := []struct {
		name   string
		files  map[string]string
		strict bool
		want   []string
	}{
		{"全部合法", nil, false, nil},
		{"骨架模块没有区块", map[string]string{
			".pair/modules/skeleton.md": "---\nid: skeleton\nscope: [\"src/skeleton/**\"]\n---\n\n# 骨架\n\n待补齐.\n",
		}, false, nil},
		{"引用不可解析", map[string]string{
			".pair/flows/meal.md": "---\nid: meal\n---\n\n## 步骤 {#steps}\n" +
				"@nope#x @discover#missing @discover#states/night @discover#list/day @closed-shop#options\n" +
				"整篇引用 @discover 可解析, @nope 不可解析\n\n- 规则。\n",
		}, false, []string{
			".pair/flows/meal.md:unresolved-ref", ".pair/flows/meal.md:unresolved-ref", ".pair/flows/meal.md:unresolved-ref",
			".pair/flows/meal.md:unresolved-ref", ".pair/flows/meal.md:unresolved-ref", ".pair/flows/meal.md:unresolved-ref",
		}},
		{"id 与文件名不一致", map[string]string{
			".pair/modules/discover.md": strings.Replace(discover, "id: discover", "id: discovery", 1),
		}, false, []string{".pair/modules/discover.md:id-mismatch"}},
		{"模块缺 scope", map[string]string{
			".pair/modules/pick-shop.md": strings.Replace(pickShop, "scope:\n  - \"src/shop/**\"\n", "", 1),
		}, false, []string{".pair/modules/pick-shop.md:missing-scope"}},
		{"元数据指向不存在的区块", map[string]string{
			".pair/modules/pick-shop.md": strings.Replace(pickShop, "---\n\n", "sections:\n  gone:\n    confirmed_hash: \"abc\"\n---\n\n", 1),
		}, false, []string{".pair/modules/pick-shop.md:stale-meta"}},
		{"模块与流程 ID 冲突", map[string]string{
			".pair/flows/discover.md": "---\nid: discover\n---\n",
		}, false, []string{".pair/flows/discover.md:duplicate-doc-id"}},
		{"文件无法解析", map[string]string{
			".pair/flows/broken.md": "---\nid: [\n---\n",
		}, false, []string{".pair/flows/broken.md:parse-error"}},
		{"解析诊断原样汇总", map[string]string{
			".pair/flows/meal.md": meal + "\n## 无锚点\n\n说明。\n\n- 规则。\n",
		}, false, []string{".pair/flows/meal.md:missing-anchor"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := maps.Clone(base)
			maps.Copy(files, tt.files)
			r, _ := newRepo(t, files)
			ds := Run(load(t, r), Options{Strict: tt.strict})
			var got []string
			for _, d := range ds {
				got = append(got, d.Path+":"+d.Code)
				if d.Fix == "" || d.Line == 0 {
					t.Errorf("诊断缺少修复指引或行号: %+v", d)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Run = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunStrictPromotesWarnings(t *testing.T) {
	r, _ := newRepo(t, map[string]string{
		".pair/modules/pick-shop.md": strings.Replace(pickShop, "---\n\n", "sections:\n  gone:\n    confirmed_hash: \"abc\"\n---\n\n", 1),
		".pair/modules/discover.md":  discover,
	})
	ix := load(t, r)
	if ds := Run(ix, Options{}); len(ds) != 1 || ds[0].Severity != doc.SeverityWarning || ds[0].Line != 6 {
		t.Fatalf("Run = %+v, want 第 6 行的一条警告", ds)
	}
	if ds := Run(ix, Options{Strict: true}); len(ds) != 1 || ds[0].Severity != doc.SeverityError {
		t.Errorf("Strict 时警告应升级为错误: %+v", ds)
	}
}

func TestCard(t *testing.T) {
	r, _ := newRepo(t, map[string]string{
		".pair/modules/discover.md":  discover,
		".pair/modules/pick-shop.md": pickShop,
	})
	ix := load(t, r)
	const body = "# 歇业店铺如何展示\n\n影响 @discover#list.\n\n```compare 方案 {#options}\n#### 方案 A {#opt-a}\n剔除\n#### 方案 B {#opt-b}\n保留\n```\n"
	tests := []struct {
		name          string
		body          string
		targets       []string
		defaultOption string
		want          []string
	}{
		{"targets 与默认方案都可省略", body, nil, "", nil},
		{"全部合法", body, []string{"discover#list", "pick-shop#list"}, "opt-b", nil},
		{"默认方案不是方案", body, nil, "opt-c", []string{"invalid-default-option"}},
		{"缺对比块且引用与目标不可解析", "影响 @discover#nope.\n", []string{"discover#nope", "bad target"}, "", []string{
			"unresolved-ref", "unresolved-target", "invalid-target", "missing-compare",
		}},
		{"目标须是 ## 区块的规范路径", body, []string{"pick-shop", "@pick-shop#list", "discover#states", "discover#states/day"}, "", []string{
			"invalid-target", "invalid-target", "invalid-target", "invalid-target",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := doc.Parse([]byte(tt.body), 0)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, dg := range Card(ix, d, tt.targets, tt.defaultOption) {
				got = append(got, dg.Code)
				if dg.Fix == "" {
					t.Errorf("诊断缺少修复指引: %+v", dg)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Card = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDiff(t *testing.T) {
	ctx := context.Background()
	r, git := newRepo(t, map[string]string{
		".pair/config.toml":          "ignore_globs = [\"src/discover/gen/**\"]\n",
		".pair/modules/discover.md":  discover,
		".pair/modules/pick-shop.md": pickShop,
		"src/discover/a.go":          "package discover",
		"src/shop/b.go":              "package shop",
	})
	git("add", ".")
	git("commit", "-q", "-m", "init")
	root := r.Root()

	// 暂存区模式: discover 源码有改动而文档未改, pick-shop 文档随源码一起改动, 忽略路径不计入.
	writeFiles(t, root, map[string]string{
		"src/discover/a.go":          "package discover // 改",
		"src/discover/gen/x.go":      "package gen",
		"src/shop/b.go":              "package shop // 改",
		".pair/modules/pick-shop.md": pickShop + "\n补充\n",
		"README.md":                  "说明",
	})
	git("add", ".")
	ix := load(t, r)
	res, err := Diff(ctx, r, ix, DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"README.md", "src/discover/a.go", "src/shop/b.go"}; !slices.Equal(res.Changed, want) {
		t.Errorf("Changed = %q, want %q", res.Changed, want)
	}
	if len(res.Missing) != 1 || res.Missing[0].DocID != "discover" || res.Missing[0].Path != ".pair/modules/discover.md" ||
		!slices.Equal(res.Missing[0].Files, []string{"src/discover/a.go"}) {
		t.Errorf("暂存区模式 = %+v, want discover 漏更新", res)
	}
	git("commit", "-q", "-m", "chore")

	// 区间模式: 分支上的两个提交都漏改文档.
	git("checkout", "-q", "-b", "feat")
	writeFiles(t, root, map[string]string{"src/discover/a.go": "package discover // 再改"})
	git("commit", "-q", "-am", "fix")
	writeFiles(t, root, map[string]string{"src/shop/b.go": "package shop // 再改"})
	git("commit", "-q", "-am", "refactor")
	res, err = Diff(ctx, r, ix, DiffOptions{BaseRef: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Missing) != 2 || res.Missing[0].DocID != "discover" || res.Missing[1].DocID != "pick-shop" {
		t.Errorf("区间模式 = %+v, want discover 与 pick-shop 漏更新", res)
	}
}

func TestUnits(t *testing.T) {
	const front = "---\nid: x\nscope: [\"src/**\"]\n---\n\n"
	tests := []struct {
		name  string
		body  string
		files map[string]string
		want  []string
	}{
		{"完整的单元", "## 甲 {#a}\n\n说明。\n\n```sketch 图\n```\n\n- (1) 规则。\n\n例外：\n\n- 例外。\n",
			map[string]string{".pair/artifacts/x/a.html": "<sketch>\n  <button n=\"1\">按钮</button>\n</sketch>\n"}, nil},
		{"缺说明与缺规则", "## 甲 {#a}\n\n- 规则。\n\n## 乙 {#b}\n\n说明。\n", nil, []string{"8:missing-intro", "12:missing-rules"}},
		{"两个视图", "## 甲 {#a}\n\n说明。\n\n```compare 方案 {#c}\n#### 一 {#o}\n```\n\n```scenarios 场景 {#s}\n#### 一 {#p}\n```\n\n- 规则。\n", nil, []string{"14:multiple-views"}},
		{"第一个小节之前的规则", "## 甲 {#a}\n\n说明。\n\n- 规则。\n\n### 一\n\n说明。\n\n- 规则。\n", nil, []string{"10:content-before-subsection"}},
		{"小节的草图需要锚点", "## 甲 {#a}\n\n说明。\n\n### 一\n\n说明。\n\n```sketch 图\n```\n\n- 规则。\n", nil, []string{"14:sketch-anchor"}},
		{"草图文件不存在", "## 甲 {#a}\n\n说明。\n\n```sketch 图\n```\n\n- 规则。\n", nil, []string{"10:missing-sketch"}},
		{"编号不在草图里", "## 甲 {#a}\n\n说明。\n\n### 一 {#s}\n\n说明。\n\n```sketch 图\n```\n\n- (1) 规则。\n- (2) 规则。\n",
			map[string]string{".pair/artifacts/x/a/s.html": "<sketch><i n=\"1\"></i><i n=\"3\"></i></sketch>"}, []string{"18:unknown-number"}},
		{"编号的写法与过深的标题", "## 甲 {#a}\n\n说明。\n\n- （2） 规则。\n\n1) 规则。\n\n#### 分段\n", nil, []string{"10:wide-number", "12:paren-list", "14:deep-heading"}},
		{"已由草图取代的图", "## 甲 {#a}\n\n说明。\n\n```mermaid\nflowchart LR\n  A --> B\n```\n\n```mermaid\nsequenceDiagram\n  A->>B: x\n```\n\n- 规则。\n", nil, []string{"10:legacy-diagram"}},
		{"视图中以 ) 为标记的有序列表不报告", "## 甲 {#a}\n\n说明。\n\n1) 步骤。\n\n- 规则。\n", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{".pair/modules/x.md": front + tt.body}
			maps.Copy(files, tt.files)
			r, _ := newRepo(t, files)
			var got []string
			for _, d := range Run(load(t, r), Options{}) {
				got = append(got, strconv.Itoa(d.Line)+":"+d.Code)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Run = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestArtifacts(t *testing.T) {
	const x = "---\nid: x\nscope: [\"src/**\"]\n---\n\n## 甲 {#a}\n\n说明。\n\n```sketch 图\n```\n\n- 规则。\n"
	r, git := newRepo(t, map[string]string{
		".pair/modules/x.md":         x,
		".pair/artifacts/x/a.html":   "<sketch>甲</sketch>\n",
		".pair/artifacts/x/b.html":   "<sketch>多余</sketch>\n",
		".pair/artifacts/y.html":     "<div>不是草图</div>\n",
		".pair/artifacts/x/c/d.html": "<<<<<<< ours\n<sketch>甲</sketch>\n=======\n<sketch>乙</sketch>\n>>>>>>> theirs\n",
	})
	var got []string
	for _, d := range Run(load(t, r), Options{}) {
		got = append(got, d.Path+":"+d.Code)
	}
	want := []string{".pair/artifacts/x/b.html:unreferenced-sketch", ".pair/artifacts/x/c/d.html:sketch-conflict-markers",
		".pair/artifacts/y.html:sketch-root", ".pair/artifacts/y.html:unreferenced-sketch"}
	if !slices.Equal(got, want) {
		t.Errorf("Run = %q, want %q", got, want)
	}

	// 两个分支都改了同一张草图: 合并驱动保留 HEAD 的版本, 冲突只记在 Git 的索引里.
	git("add", ".")
	git("commit", "-q", "-m", "init")
	git("checkout", "-q", "-b", "feat")
	writeFiles(t, r.Root(), map[string]string{".pair/artifacts/x/a.html": "<sketch>feat</sketch>\n"})
	git("commit", "-q", "-am", "feat")
	git("checkout", "-q", "main")
	writeFiles(t, r.Root(), map[string]string{".pair/artifacts/x/a.html": "<sketch>main</sketch>\n", ".pair/.gitattributes": "artifacts/** merge=keep\n"})
	git("commit", "-q", "-am", "main")
	git("config", "merge.keep.driver", "false")
	cmd := exec.Command("git", "-C", r.Root(), "merge", "-q", "feat")
	if err := cmd.Run(); err == nil {
		t.Fatal("合并应冲突")
	}
	ix := load(t, r)
	if !ix.Unmerged["artifacts/x/a.html"] {
		t.Fatalf("Unmerged = %v", ix.Unmerged)
	}
	if ds := Run(ix, Options{}); !slices.ContainsFunc(ds, func(d Diagnostic) bool {
		return d.Path == ".pair/artifacts/x/a.html" && d.Code == "sketch-unmerged"
	}) {
		t.Errorf("Run = %+v, want sketch-unmerged", ds)
	}
}
