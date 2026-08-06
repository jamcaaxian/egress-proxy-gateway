package api

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/jamcaaxian/intranet-proxy-gateway/web"
)

// staticFS 前端构建产物（web/dist）
var staticFS = func() fs.FS {
	sub, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic("前端产物缺失，请先构建 web（npm run build）: " + err.Error())
	}
	return sub
}()

// handleStatic 静态资源入口：SPA 单页（React Router 客户端路由）。
// API 路径优先由 mux 命中；未命中的 /api/* 返回 404。
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeErr(w, http.StatusNotFound, "接口不存在")
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		p = "index.html"
	}
	data, err := fs.ReadFile(staticFS, p)
	if err != nil {
		// SPA 回退：客户端路由（如 /admin/dashboard）落到 index.html
		data, err = fs.ReadFile(staticFS, "index.html")
		if err != nil {
			writeErr(w, http.StatusNotFound, "资源不存在")
			return
		}
		p = "index.html"
	}
	ct := mime.TypeByExtension(path.Ext(p))
	if ct == "" {
		ct = "application/octet-stream"
	}
	// 避免 charset 重复追加
	if !strings.Contains(ct, "charset=") && (strings.HasPrefix(ct, "text/") || ct == "application/javascript" || ct == "application/json") {
		ct += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
