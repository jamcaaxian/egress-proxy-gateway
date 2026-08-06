// Package web 承载前端构建产物（web/dist）。
// 由 Go embed 内嵌进单二进制；构建前需先执行 web 目录的 npm run build。
package web

import "embed"

// Dist 前端静态资源（Vite 构建产物）
//
//go:embed all:dist
var Dist embed.FS
