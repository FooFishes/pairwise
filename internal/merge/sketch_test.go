package merge

import (
	"maps"
	"slices"
	"testing"

	"github.com/FooFishes/pairwise/internal/doc"
)

func TestSketches(t *testing.T) {
	const base = "# 文档\n\n## 甲 {#a}\n\n文字\n\n## 乙 {#b}\n\n文字\n"
	edited := "# 文档\n\n## 甲 {#a}\n\n改了\n\n## 乙 {#b}\n\n文字\n"
	b := map[string][]byte{"a": []byte("A"), "b": []byte("B")}
	tests := []struct {
		name         string
		ours, theirs string
		os, ts       map[string][]byte
		want         map[string]string
		conflicts    []string
	}{
		{"都没改", base, base, b, b, map[string]string{"a": "A", "b": "B"}, nil},
		{"只有 theirs 改草图", base, base, b, map[string][]byte{"a": []byte("A2"), "b": []byte("B")}, map[string]string{"a": "A2", "b": "B"}, nil},
		{"两侧改了不同区块的草图", base, base, map[string][]byte{"a": []byte("A1"), "b": []byte("B")}, map[string][]byte{"a": []byte("A"), "b": []byte("B2")}, map[string]string{"a": "A1", "b": "B2"}, nil},
		{"两侧改同一张草图", base, base, map[string][]byte{"a": []byte("A1"), "b": []byte("B")}, map[string][]byte{"a": []byte("A2"), "b": []byte("B")}, map[string]string{"a": "A1", "b": "B"}, []string{"sketch:a"}},
		{"两侧改成相同内容", base, base, map[string][]byte{"a": []byte("A1"), "b": []byte("B")}, map[string][]byte{"a": []byte("A1"), "b": []byte("B")}, map[string]string{"a": "A1", "b": "B"}, nil},
		{"一侧改草图另一侧改同一区块的文字", edited, base, b, map[string][]byte{"a": []byte("A2"), "b": []byte("B")}, map[string]string{"a": "A", "b": "B"}, []string{"sketch:a"}},
		{"一侧改草图另一侧改别的区块的文字", edited, base, b, map[string][]byte{"a": []byte("A"), "b": []byte("B2")}, map[string]string{"a": "A", "b": "B2"}, nil},
		{"theirs 删除草图", base, base, b, map[string][]byte{"b": []byte("B")}, map[string]string{"b": "B"}, nil},
		{"ours 改了小节草图, theirs 改同一区块的另一张", base, base, map[string][]byte{"a": []byte("A"), "a/s": []byte("S1"), "b": []byte("B")}, map[string][]byte{"a": []byte("A2"), "b": []byte("B")}, map[string]string{"a": "A", "a/s": "S1", "b": "B"}, []string{"sketch:a", "sketch:a/s"}},
	}
	parse := func(s string) *doc.Document {
		d, err := doc.Parse([]byte(s), doc.KindModule)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, tt := range tests {
		got, cs := Sketches(parse(base), parse(tt.ours), parse(tt.theirs), b, tt.os, tt.ts)
		gs := map[string]string{}
		for k, v := range got {
			gs[k] = string(v)
		}
		var where []string
		for _, c := range cs {
			where = append(where, c.Where)
		}
		if !maps.Equal(gs, tt.want) || !slices.Equal(where, tt.conflicts) {
			t.Errorf("%s: got %v %v, want %v %v", tt.name, gs, where, tt.want, tt.conflicts)
		}
	}
}
