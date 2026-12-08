package doc

import (
	"slices"
	"strings"
	"testing"
)

func TestSketchText(t *testing.T) {
	src := `<style>.x { color: red }</style>
<sketch states="初始 待确认">
  <div class="box row"><span>标题</span> <b>粗</b>体 &amp; 尾</div>
  <!-- 注释 -->
  <button n="1" goto="待确认">取消请求</button>
  <script>root.querySelector("b").textContent = "x"</script>
</sketch>
<p>根元素之外</p>
`
	var got []string
	for _, s := range SketchText([]byte(src)) {
		got = append(got, src[s.Start:s.End])
	}
	want := []string{"标题", "粗", "体 &amp; 尾", "取消请求"}
	if !slices.Equal(got, want) {
		t.Fatalf("SketchText = %q, 期望 %q", got, want)
	}

	cases := []struct {
		name       string
		index      int
		old, text  string
		want, fail string
	}{
		{name: "改写按钮", index: 3, old: "取消请求", text: "撤回请求", want: "撤回请求"},
		{name: "解码后比较并转义新文字", index: 2, old: "体 & 尾", text: "体 < 尾", want: "体 &lt; 尾"},
		{name: "旧文字不一致", index: 3, old: "撤回请求", text: "x", fail: "已变为"},
		{name: "序号越界", index: 4, old: "x", text: "y", fail: "没有第 5 段文字"},
		{name: "新文字为空", index: 0, old: "标题", text: " ", fail: "不能为空"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := SetSketchText([]byte(src), c.index, c.old, c.text)
			if c.fail != "" {
				if err == nil || !strings.Contains(err.Error(), c.fail) {
					t.Fatalf("错误 = %v, 期望包含 %q", err, c.fail)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			s := SketchText(out)[c.index]
			if string(out[s.Start:s.End]) != c.want {
				t.Fatalf("改写后 = %q, 期望 %q", out[s.Start:s.End], c.want)
			}
			// 其余字节不变.
			old := SketchText([]byte(src))[c.index]
			if string(out[:s.Start]) != src[:old.Start] || string(out[s.End:]) != src[old.End:] {
				t.Fatal("改写之外的字节有变化")
			}
		})
	}
}
