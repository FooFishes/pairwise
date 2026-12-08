package merge

import (
	"bytes"
	"maps"
	"slices"
	"strings"

	"github.com/FooFishes/pairwise/internal/doc"
)

// Sketches 三路合并文档引用的草图, 键为草图位置 (总览为空, 区块为 sec, 小节为 sec/sub), 缺键表示文件不存在.
// 草图算作引用它的区块的一部分 (总览草图算作前言区): 一侧改了草图、另一侧改了同一区块的文字或草图时判为冲突,
// 两侧改成相同内容的除外. 其余情况取改动的一侧. base、ours、theirs 是三方的文档, 用来判断区块文字是否改动.
func Sketches(base, ours, theirs *doc.Document, bs, os, ts map[string][]byte) (map[string][]byte, []Conflict) {
	bp, _ := parts(base)
	op, _ := parts(ours)
	tp, _ := parts(theirs)
	textChanged := func(v version, sec string) bool {
		if sec == "" {
			sec = preamble
		}
		return !sameContent(bp.text[sec], v.text[sec])
	}
	get := func(m map[string][]byte, k string) *[]byte {
		if v, ok := m[k]; ok {
			return &v
		}
		return nil
	}
	same := func(a, b *[]byte) bool { return a == nil && b == nil || a != nil && b != nil && bytes.Equal(*a, *b) }
	keys := slices.Sorted(maps.Keys(bs))
	for _, m := range []map[string][]byte{os, ts} {
		for k := range m {
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	slices.Sort(keys)
	// touched 报告 m 一侧 (文字为 v) 是否改了区块 sec 的文字或 k 以外的草图; 两侧把文字改成相同内容的不算.
	touched := func(v version, m map[string][]byte, sec, k string) bool {
		if textChanged(v, sec) && !sameSec(op, tp, sec) {
			return true
		}
		return slices.ContainsFunc(keys, func(x string) bool {
			s, _, _ := strings.Cut(x, "/")
			return x != k && s == sec && !same(get(bs, x), get(m, x))
		})
	}
	out := map[string][]byte{}
	var cs []Conflict
	for _, k := range keys {
		sec, _, _ := strings.Cut(k, "/")
		b, o, t := get(bs, k), get(os, k), get(ts, k)
		oc, tc := !same(b, o), !same(b, t)
		res := o
		if tc {
			res = t
		}
		if oc && tc && !same(o, t) || oc && !tc && touched(tp, ts, sec, k) || tc && !oc && touched(op, os, sec, k) {
			cs = append(cs, Conflict{Where: "sketch:" + k, Base: deref(b), Ours: deref(o), Theirs: deref(t)})
			res = o
		}
		if res != nil {
			out[k] = *res
		}
	}
	return out, cs
}

// sameSec 报告两侧区块 sec 的文字是否相同.
func sameSec(a, b version, sec string) bool {
	if sec == "" {
		sec = preamble
	}
	return sameContent(a.text[sec], b.text[sec])
}
