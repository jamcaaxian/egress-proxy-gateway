package api

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/web"
)

var staticFS, _ = fs.Sub(web.Dist, "dist")

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		writeErr(w, http.StatusNotFound, "接口不存在")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeErr(w, http.StatusMethodNotAllowed, "请求方法不支持")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" || (name == "admin" || strings.HasPrefix(name, "admin/")) && path.Ext(name) == "" {
		name = "index.html"
	}
	if !fs.ValidPath(name) || name == "." {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(staticFS, name)
	if err != nil {
		if name == "index.html" {
			writeErr(w, http.StatusServiceUnavailable, "缺少前端构建产物，请先构建 web")
			return
		}
		http.NotFound(w, r)
		return
	}
	cache := "no-cache"
	if strings.HasPrefix(name, "assets/") {
		cache = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
