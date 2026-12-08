package doc

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

// SketchText 返回草图原文 <sketch> 根元素内各段非空白文字在原文中的区间, 按出现顺序排列.
// <script> 与 <style> 的内容不算文字. 序号与 preset/sketch.js 给文字的编号一致, 工作台据此改写草图中的文字.
func SketchText(src []byte) []Span {
	z := html.NewTokenizer(bytes.NewReader(src))
	var out []Span
	at, depth, raw := 0, 0, false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return out
		}
		n := len(z.Raw())
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch {
			case string(name) == "sketch" && tt == html.StartTagToken:
				depth++
			case string(name) == "script" || string(name) == "style":
				raw = tt == html.StartTagToken
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "sketch":
				depth = max(depth-1, 0)
			case "script", "style":
				raw = false
			}
		case html.TextToken:
			if depth > 0 && !raw && strings.TrimSpace(html.UnescapeString(string(src[at:at+n]))) != "" {
				out = append(out, Span{at, at + n})
			}
		}
		at += n
	}
}

// SetSketchText 把草图中序号为 index 的文字由 old 改为text, 返回改写后的原文. old 与原文中解码后的文字不一致时拒绝.
// 新文字中的 & 与 < 转义, 其余字节不变.
func SetSketchText(src []byte, index int, old, text string) ([]byte, error) {
	spans := SketchText(src)
	if index < 0 || index >= len(spans) {
		return nil, fmt.Errorf("草图中没有第 %d 段文字", index+1)
	}
	c := spans[index]
	if got := html.UnescapeString(string(src[c.Start:c.End])); got != old {
		return nil, fmt.Errorf("这段文字已变为「%s」", strings.TrimSpace(got))
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("新文字不能为空")
	}
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(text)
	return bytes.Join([][]byte{src[:c.Start], []byte(esc), src[c.End:]}, nil), nil
}
