// Package preset 内嵌草图的预设 (sketch.css 与 sketch.js), 随 pair 一起提供给各种显示端.
// 预设不依赖任何显示端的代码: 常驻进程在 /preset/ 下提供这两个文件, 网页工作台与其他包装 pair 的显示端取用同一份.
package preset

import "embed"

//go:embed sketch.css sketch.js
var FS embed.FS
