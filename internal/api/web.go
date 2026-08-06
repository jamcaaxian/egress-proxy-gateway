package api

import (
	"net/http"
)

// handleStatic 静态资源入口。M2 之前前端未构建，返回占位页；
// M2 阶段替换为 embed.FS（见 web_dist.go）。
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" {
		writeErr(w, http.StatusNotFound, "接口不存在")
		return
	}
	// SPA 占位页：后续由 web/dist 的 index.html 替换
	_ = s
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>内网代理聚合网关</title>
<meta http-equiv="refresh" content="0; url=/api/site-config"></head>
<body><h3>内网代理聚合网关</h3><p>前端正在构建中，当前仅提供 API。</p></body></html>`))
}
