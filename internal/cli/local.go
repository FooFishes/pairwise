package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
	"github.com/FooFishes/pairwise/internal/check"
	"github.com/FooFishes/pairwise/internal/doc"
	"github.com/FooFishes/pairwise/internal/gitx"
	"github.com/FooFishes/pairwise/internal/merge"
	"github.com/FooFishes/pairwise/internal/output"
	"github.com/FooFishes/pairwise/internal/repo"
)

// 本文件中的命令在进程内执行, 不经常驻进程: CI 与 git merge 期间不应拉起后台进程.

// mergeAttr 与 sketchAttr 是 .pair/.gitattributes 中为文档与草图注册合并驱动的规则.
const (
	mergeAttr  = "*.md merge=pair"
	sketchAttr = "artifacts/** merge=pair-sketch"
)

// migrationGuide 是 init 输出的轻迁移指引: 先建骨架, 按模块渐进补齐, 首次抽出的区块以基线确认态入库.
const migrationGuide = `轻迁移指引（由 Agent 执行，无需一次迁完）：
1. 先建骨架：扫描源码顶层结构，为每个页面或子系统创建仅含 id、scope（关联源码的 Glob 列表）与导语的模块骨架：
   ` + "`pair update <id> --kind module <<'EOF'`（或 `--file <doc.md>`）" + `。
2. 按模块渐进补齐：首次处理某个模块时再拆分 ` + "`## 标题 {#sec}`" + ` 区块，每个区块依次写说明、视图、规则与例外，界面用草图表达（` + "`pair update <doc#sec> --sketch <file>`" + `）；
   跨模块链路写入流程文档（` + "`--kind flow`" + `，正文通过 ` + "`@module#sec`" + ` 引用），业务类代码 TODO 迁入 ` + "```` ```workaround 标题 {until=\"<解除条件>\"} ````" + ` 块。
3. 基线确认态入库：首次从已有代码抽取的区块附加 ` + "`--baseline`" + ` 写入（新建文档或向骨架追加区块时均可），直接记为已确认规则；
   需要开发者决策之处使用 ` + "`pair ask`" + ` 发起决策卡片。核对后归档或移除原有的重复长篇综述文档。
4. 校验：执行 ` + "`pair check`" + ` 修复全部错误，并用 ` + "`pair lookup <path...>`" + ` 抽查源码能否反查到对应模块。
`

func (a *app) initCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init",
		Short: "初始化 .pair/ 目录、注册 Git 合并驱动并输出轻迁移指引",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if a.json {
				return usagef("init 仅输出面向模型的文本与迁移指引，不支持 --json")
			}
			ctx := cmd.Context()
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			r, err := repo.Open(ctx, dir)
			if err != nil && !errors.Is(err, repo.ErrNotInitialized) {
				return err
			}
			var t output.Text
			t.Line("已初始化 Pairwise：%s", r.PairDir)
			for _, k := range []doc.Kind{doc.KindModule, doc.KindFlow} {
				if err := os.MkdirAll(filepath.Join(r.PairDir, k.Dir()), 0o755); err != nil {
					return err
				}
			}
			cfg := filepath.Join(r.PairDir, "config.toml")
			switch created, err := writeNew(cfg, repo.DefaultConfigTOML()); {
			case err != nil:
				return err
			case created:
				t.Line("- 已创建 %s", r.Rel(cfg))
			default:
				t.Line("- 已保留现有 %s", r.Rel(cfg))
			}
			for _, line := range []string{mergeAttr, sketchAttr} {
				if err := ensureLine(filepath.Join(r.PairDir, ".gitattributes"), line); err != nil {
					return err
				}
			}
			if err := r.Git.SetConfig(ctx, "merge.pair.name", "Pairwise 结构化三路合并"); err != nil {
				return err
			}
			if err := r.Git.SetConfig(ctx, "merge.pair.driver", "pair merge-driver %O %A %B"); err != nil {
				return err
			}
			// 交叉合并时 git 先合并多个合并基得到虚拟 base; 带冲突标记的虚拟 base 无法按结构解析, 内层合并改用 --virtual.
			for _, kv := range [][2]string{
				{"merge.pair-virtual.name", "Pairwise 结构化三路合并（交叉合并基）"},
				{"merge.pair-virtual.driver", "pair merge-driver --virtual --marker-size %L %O %A %B"},
				{"merge.pair.recursive", "pair-virtual"},
				// 草图不自动合并: 两个分支都改了同一张草图时驱动保留 HEAD 的版本并报告冲突.
				{"merge.pair-sketch.name", "Pairwise 草图合并"},
				{"merge.pair-sketch.driver", "pair merge-driver --sketch %O %A %B %P"},
			} {
				if err := r.Git.SetConfig(ctx, kv[0], kv[1]); err != nil {
					return err
				}
			}
			t.Line("- 已注册 Git 合并驱动 merge.pair（.pair/.gitattributes：%s）", mergeAttr)
			t.Line("- 已注册 Git 合并驱动 merge.pair-sketch（.pair/.gitattributes：%s）", sketchAttr)
			t.Line("")
			t.WriteString(migrationGuide)
			_, err = io.WriteString(cmd.OutOrStdout(), t.String())
			return err
		},
	}
	return cmd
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

// load 打开当前目录所在工作树并加载 .pair/ 全部文档.
func load(ctx context.Context) (*repo.Repo, *repo.Index, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	r, err := repo.Open(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	ix, err := r.Load(ctx)
	return r, ix, err
}

func (a *app) checkCmd() *cobra.Command {
	var strict, diff bool
	cmd := &cobra.Command{
		Use:   "check [--strict] [--diff [<base-ref>]]",
		Short: "校验文档语法与引用；--diff 额外检查改动源码对应的模块文档是否同步更新",
		Long: "校验文档语法与引用。使用 --strict 时，警告视为错误。\n" +
			"使用 --diff 且不带 <base-ref> 时检查暂存区，带 <base-ref> 时检查 <base-ref>...HEAD（适用于 CI）。",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && !diff {
				return usagef("<base-ref> 只能与 --diff 一起使用")
			}
			ctx := cmd.Context()
			r, ix, err := load(ctx)
			if err != nil {
				return err
			}
			var diags []*pairv1.Diagnostic
			for _, d := range check.Run(ix, check.Options{Strict: strict}) {
				diags = append(diags, diagProto(d))
			}
			changed := 0
			rerun := "pair check"
			if strict {
				rerun += " --strict"
			}
			if diff {
				rerun = strings.Join(append([]string{rerun, "--diff"}, args...), " ")
				opts := check.DiffOptions{}
				if len(args) > 0 {
					opts.BaseRef = args[0]
				}
				res, err := check.Diff(ctx, r, ix, opts)
				if err != nil && opts.BaseRef != "" {
					return fmt.Errorf("无法比较 %s...HEAD：%w\n修复操作：执行 `git rev-parse --verify %[1]s` 确认该引用存在；在 CI 浅克隆环境中先执行 `git fetch origin <分支>` 获取目标分支后重试", opts.BaseRef, err)
				}
				if err != nil {
					return err
				}
				changed = len(res.Changed)
				diags = append(diags, missingDiags(res.Missing)...)
			}
			if err := a.reply(cmd, &pairv1.CheckResponse{Diagnostics: diags}, output.Check(diags, diff, changed, rerun)); err != nil {
				return err
			}
			if slices.ContainsFunc(diags, func(d *pairv1.Diagnostic) bool { return d.Severity == pairv1.Severity_SEVERITY_ERROR }) {
				return exitCode(1)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", false, "将警告视为错误")
	cmd.Flags().BoolVar(&diff, "diff", false, "检查改动源码命中 scope 的模块文档是否同步更新")
	return cmd
}

// diagProto 转换诊断; doc 包与 proto 的 Severity 枚举取值一一对应.
func diagProto(d check.Diagnostic) *pairv1.Diagnostic {
	return &pairv1.Diagnostic{Severity: pairv1.Severity(d.Severity), Path: d.Path, Line: int32(d.Line), Code: d.Code, Message: d.Message, Fix: d.Fix}
}

// missingDiags 把漏更新的模块转成诊断.
func missingDiags(ms []check.Missing) []*pairv1.Diagnostic {
	var out []*pairv1.Diagnostic
	for _, m := range ms {
		out = append(out, &pairv1.Diagnostic{
			Severity: pairv1.Severity_SEVERITY_ERROR,
			Path:     m.Path,
			Code:     "doc-not-updated",
			Message:  fmt.Sprintf("模块「%s」scope 下的源码已改动，但模块文档未更新：%s", m.DocID, strings.Join(m.Files, ", ")),
			Fix:      fmt.Sprintf("执行 `pair show %s` 核对规则，使用 `pair update %[1]s#<sec> --base <hash>` 同步文档后与源码一并提交 %s", m.DocID, m.Path),
		})
	}
	return out
}

func (a *app) mergeDriverCmd() *cobra.Command {
	var virtual, sketch bool
	var markerSize int
	cmd := &cobra.Command{
		Use:   "merge-driver <base> <ours> <theirs> [<path>]",
		Short: "供 Git merge/rebase 调用的结构化三路合并驱动（结果写回 <ours>）",
		Args:  cobra.RangeArgs(3, 4),
		RunE: func(cmd *cobra.Command, args []string) error {
			if sketch {
				// 不读取三个版本: <ours> 保持 HEAD 的版本, 以非零状态退出, Git 据此判为冲突.
				path := "<草图>"
				if len(args) == 4 {
					path = args[3]
				}
				fmt.Fprint(cmd.ErrOrStderr(), output.SketchConflict(path))
				return exitCode(1)
			}
			if len(args) != 3 {
				return usagef("merge-driver 只在 --sketch 时接受第四个参数 <path>")
			}
			front, err := readFront(args)
			if err != nil {
				return err
			}
			res, err := mergeDocs(args, virtual)
			switch {
			// 合并基之间只有区块顺序冲突时 Virtual 已按 base 的顺序写出, 不按行合并: 按行合并移动过的区块可能把它复制一份, 外层合并随之删掉它.
			case err == nil && (len(res.Conflicts) == 0 || !virtual || orderOnly(res.Conflicts)):
				if err := os.WriteFile(args[1], res.Raw, 0o644); err != nil {
					return err
				}
				if len(res.Conflicts) == 0 || virtual {
					return nil
				}
				fmt.Fprint(cmd.ErrOrStderr(), conflictText(res.Conflicts, front))
				return exitCode(1)
			case virtual:
				// 合并基之间有冲突或无法解析时按行合并, 与 git 文本合并得到的虚拟 base 一致: 冲突处的标记不等于任何一侧,
				// 长度取 git 给的 %L, 与外层合并的标记区分开; 外层合并见到带标记的 base 就退回按行合并,
				// 不会把与 base 相同的一侧当作未改动而静默采用另一侧.
				_, err := gitx.MergeFile(cmd.Context(), args[1], args[0], args[2], markerSize)
				return err
			}
			// 退回 git 的按行合并, 不能只留下 ours 一侧.
			n, merr := gitx.MergeFile(cmd.Context(), args[1], args[0], args[2], markerSize)
			if merr != nil {
				return merr
			}
			merged, rerr := os.ReadFile(args[1])
			if rerr != nil {
				return rerr
			}
			_, perr := doc.Parse(merged, doc.KindModule)
			switch {
			case perr != nil && (n > 0 || doc.HasMarkers(merged)):
				fmt.Fprintf(cmd.ErrOrStderr(), "pair merge-driver: 无法按结构合并（%v），已回退按行合并，结果仍无法解析\n%s", err, conflictHint(front))
			case perr != nil:
				fmt.Fprintf(cmd.ErrOrStderr(), "pair merge-driver: 无法按结构合并（%v），已回退按行合并，结果不含冲突标记但仍无法解析（%v）\n"+
					"修复操作：执行 `pair show %s` 查看当前内容，按上述原因修正后执行 %s，再 `git add` 该文件完成合并\n", err, perr, frontID(front), redoCmd(front))
			case n > 0:
				fmt.Fprintf(cmd.ErrOrStderr(), "pair merge-driver: 无法按结构合并（%v），已回退按行合并，有 %d 处冲突标记位于围栏代码块内\n%s", err, n, conflictHint(front))
			default:
				fmt.Fprintf(cmd.ErrOrStderr(), "pair merge-driver: 无法按结构合并（%v），已回退按行合并，结果不含冲突标记\n"+
					"修复操作：执行 `pair show %s` 核对合并结果，如有误按其「下一步」修正，再 `git add` 该文件完成合并\n", err, frontID(front))
			}
			return exitCode(1)
		},
	}
	cmd.Flags().BoolVar(&sketch, "sketch", false, "用于草图文件：不自动合并，保留 <ours>（HEAD）的版本并报告冲突；<path> 是草图在仓库中的路径")
	cmd.Flags().BoolVar(&virtual, "virtual", false, "用于交叉合并多个合并基：存在冲突或无法解析时按行合并且以 0 退出，结果作为外层合并的虚拟 base")
	cmd.Flags().IntVar(&markerSize, "marker-size", 7, "按行合并时冲突标记的长度（由 Git 通过 %L 传入）")
	return cmd
}

// mergeDocs 按结构合并 git 传入的 base、ours 与 theirs 三个文件. 没有共同祖先 (双方各自新建) 时 base 为空文件.
// 交叉合并的虚拟 base 用更长的标记 (git 的 %L), 正文中的这类标记 doc.Parse 不认; 合并基与合并虚拟 base 时的
// 全部输入都按任意长度的标记检查, 带标记的视为无法解析.
func mergeDocs(paths []string, virtual bool) (*merge.Result, error) {
	var docs [3]*doc.Document
	for i, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if i == 0 && len(raw) == 0 {
			continue
		}
		role := []string{"合并基", "ours ", "theirs "}[i]
		if (i == 0 || virtual) && doc.HasMarkers(raw) {
			return nil, fmt.Errorf("%s包含未解决的合并冲突", role)
		}
		if docs[i], err = doc.Parse(raw, doc.KindModule); err != nil {
			return nil, fmt.Errorf("%s无法解析：%w", role, err)
		}
	}
	if virtual {
		return merge.Virtual(docs[0], docs[1], docs[2])
	}
	return merge.Merge3(docs[0], docs[1], docs[2], merge.Labels{Base: "base", Ours: "ours", Theirs: "theirs"})
}

// orderOnly 报告冲突是否只有区块顺序一处.
func orderOnly(cs []merge.Conflict) bool {
	return len(cs) == 1 && cs[0].Where == "order"
}

// conflictText 说明按结构合并的冲突与修复操作. 区块顺序冲突不写标记, 按 ours 的顺序写入, 因此列出两侧的顺序.
func conflictText(cs []merge.Conflict, f *doc.Front) string {
	var where []string
	var order *merge.Conflict
	for i, c := range cs {
		where = append(where, c.Where)
		if c.Where == "order" {
			order = &cs[i]
		}
	}
	if orderOnly(cs) {
		return fmt.Sprintf("pair merge-driver: 两侧以不同方式调整了区块顺序，已按 ours 的顺序写入，文件不含冲突标记（ours：%s；theirs：%s）\n"+
			"修复操作：如需其他顺序，执行 `pair show %s` 查看当前内容，调整区块顺序后执行 %s，再 `git add` 该文件完成合并\n",
			orderText(order.Ours), orderText(order.Theirs), frontID(f), redoCmd(f))
	}
	msg := "已写入冲突标记"
	if order != nil {
		msg += fmt.Sprintf("；两侧以不同方式调整了区块顺序，已按 ours 的顺序写入，theirs 的顺序为 %s", orderText(order.Theirs))
	}
	return fmt.Sprintf("pair merge-driver: 共 %d 处冲突（%s），%s\n%s", len(where), strings.Join(where, ", "), msg, conflictHint(f))
}

// orderText 把按行排列的区块键序写成一行, 前言区的空键不列出.
func orderText(keys []byte) string {
	return strings.Join(slices.DeleteFunc(strings.Split(string(keys), "\n"), func(k string) bool { return k == "" }), ", ")
}

// readFront 依次读取 ours、theirs 与 base 的 Frontmatter, 取第一个带 id 的, 用来给出修复命令; 都不可读时为 nil.
func readFront(paths []string) (*doc.Front, error) {
	for _, i := range []int{1, 2, 0} {
		raw, err := os.ReadFile(paths[i])
		if err != nil {
			return nil, err
		}
		if f, err := doc.ReadFront(raw); err == nil && f.ID != "" {
			return f, nil
		}
	}
	return nil, nil
}

// redoCmd 返回以完整文档覆盖的命令.
func redoCmd(f *doc.Front) string {
	return fmt.Sprintf("`pair update %s --base <hash> <<'EOF'`（或 `--file <doc.md>`）以完整文档覆盖", frontID(f))
}

func frontID(f *doc.Front) string {
	if f == nil {
		return "<id>"
	}
	return f.ID
}

// conflictHint 返回解决带冲突标记的合并结果的修复操作.
func conflictHint(f *doc.Front) string {
	id, redo := frontID(f), redoCmd(f)
	return fmt.Sprintf("修复操作：执行 `pair show %s` 查看冲突，合并两侧内容并删除冲突标记行后执行 %s，"+
		"再 `git add` 该文件完成合并；不要使用 `git checkout --ours/--theirs` 丢弃另一侧\n", id, redo)
}
