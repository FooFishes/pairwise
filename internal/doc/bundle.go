package doc

import (
	"bytes"
	"maps"
	"slices"
	"strconv"
)

// Bundle 把文档原文与它引用的草图拼成一份快照, 用于计算与保存基准哈希: 基准哈希覆盖文档与草图,
// 开发者在 Agent 读取之后改了草图时, Agent 的写入按冲突处理. 没有草图时快照就是原文, 基准哈希等于整文件哈希.
// 每张草图以 NUL、位置、NUL、长度与换行开头, 后接源码; 文档原文不含 NUL.
func Bundle(raw []byte, sketches map[string][]byte) []byte {
	out := slices.Clone(raw)
	for _, k := range slices.Sorted(maps.Keys(sketches)) {
		out = append(out, 0)
		out = append(out, k...)
		out = append(out, 0)
		out = strconv.AppendInt(out, int64(len(sketches[k])), 10)
		out = append(out, '\n')
		out = append(out, sketches[k]...)
	}
	return out
}

// SplitBundle 拆开 Bundle 生成的快照; 格式不对时把整份当作原文.
func SplitBundle(b []byte) (raw []byte, sketches map[string][]byte) {
	sketches = map[string][]byte{}
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return b, sketches
	}
	raw, rest := b[:i], b[i:]
	for len(rest) > 0 {
		k := bytes.IndexByte(rest[1:], 0)
		nl := bytes.IndexByte(rest, '\n')
		if rest[0] != 0 || k < 0 || nl < k+2 {
			return b, map[string][]byte{}
		}
		n, err := strconv.Atoi(string(rest[k+2 : nl]))
		if err != nil || nl+1+n > len(rest) {
			return b, map[string][]byte{}
		}
		sketches[string(rest[1:k+1])] = rest[nl+1 : nl+1+n]
		rest = rest[nl+1+n:]
	}
	return raw, sketches
}
