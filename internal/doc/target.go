package doc

import (
	"fmt"
	"strings"
)

// Target 是 doc、doc#sec 或 doc#sec/sub 形式的定位路径; sec/sub 是区块与小节, 或带类型的块与其中的方案、场景.
type Target struct {
	Doc     string
	Section string
	// Item 是 ### 小节的 ID, 或带类型的块中方案与场景的 ID (此时 Section 是块的 ID).
	Item string
}

// ParseTarget 解析定位路径, 允许带前导 @.
func ParseTarget(s string) (Target, error) {
	id, rest, hasSec := strings.Cut(strings.TrimPrefix(s, "@"), "#")
	t := Target{Doc: id}
	var hasItem bool
	if hasSec {
		t.Section, t.Item, hasItem = strings.Cut(rest, "/")
	}
	if !idRe.MatchString(t.Doc) || hasSec && !idRe.MatchString(t.Section) || hasItem && !idRe.MatchString(t.Item) {
		return Target{}, fmt.Errorf("目标路径 %q 无效：应为 doc、doc#sec 或 doc#sec/sub，各段 ID 仅支持字母、数字、- 与 _", s)
	}
	return t, nil
}

// String 返回规范形式, 不带前导 @.
func (t Target) String() string {
	s := t.Doc
	if t.Section != "" {
		s += "#" + t.Section
	}
	if t.Item != "" {
		s += "/" + t.Item
	}
	return s
}
