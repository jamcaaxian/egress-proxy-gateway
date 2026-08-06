// Package api 提供 HTTP 层：员工端端点（无需鉴权）与管理端端点（会话鉴权）。
// 静态资源（React 构建产物）通过 embed 提供，见 web.go。
package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/app"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// Server HTTP 服务
type Server struct {
	svc      *app.Service
	mux      *http.ServeMux
	sessions *adminSessions

	rateMu   sync.Mutex
	connPrev map[string]connPoint // 连接速率计算缓存
}

// connPoint 连接速率采样点
type connPoint struct {
	t    time.Time
	up   int64
	down int64
}

// NewServer 创建 API 服务
func NewServer(svc *app.Service) *Server {
	s := &Server{
		svc:      svc,
		mux:      http.NewServeMux(),
		sessions: newAdminSessions(),
		connPrev: map[string]connPoint{},
	}
	s.routes()
	return s
}

// Handler 返回 HTTP handler
func (s *Server) Handler() http.Handler { return s.mux }

// routes 注册全部路由
func (s *Server) routes() {
	// 员工端
	m := s.mux
	m.HandleFunc("GET /api/site-config", s.handleSiteConfig)
	m.HandleFunc("GET /api/exit-ips", s.handleExitIPs)
	m.HandleFunc("GET /api/nodes", s.handleEmployeeNodes)
	m.HandleFunc("GET /api/current", s.handleCurrent)
	m.HandleFunc("POST /api/switch", s.handleSwitch)
	m.HandleFunc("GET /api/proxy-check", s.handleProxyCheck)
	m.HandleFunc("GET /api/download-script/{os}", s.handleDownloadScript)

	// 管理端
	m.HandleFunc("POST /api/admin/login", s.handleLogin)
	m.HandleFunc("POST /api/admin/logout", s.auth(s.handleLogout))
	m.HandleFunc("GET /api/admin/me", s.auth(s.handleMe))
	m.HandleFunc("GET /api/admin/stats", s.auth(s.handleStats))
	m.HandleFunc("GET /api/admin/subscriptions", s.auth(s.handleListSubscriptions))
	m.HandleFunc("POST /api/admin/subscriptions", s.auth(s.handleCreateSubscription))
	m.HandleFunc("PUT /api/admin/subscriptions/{id}", s.auth(s.handleUpdateSubscription))
	m.HandleFunc("DELETE /api/admin/subscriptions/{id}", s.auth(s.handleDeleteSubscription))
	m.HandleFunc("POST /api/admin/subscriptions/{id}/update", s.auth(s.handleUpdateSubscriptionNow))
	m.HandleFunc("GET /api/admin/nodes", s.auth(s.handleAdminNodes))
	m.HandleFunc("POST /api/admin/nodes", s.auth(s.handleCreateNode))
	m.HandleFunc("PUT /api/admin/nodes/{id}", s.auth(s.handleUpdateNode))
	m.HandleFunc("DELETE /api/admin/nodes/{id}", s.auth(s.handleDeleteNode))
	m.HandleFunc("POST /api/admin/nodes/speedtest", s.auth(s.handleSpeedTest))
	m.HandleFunc("GET /api/admin/connections", s.auth(s.handleConnections))
	m.HandleFunc("POST /api/admin/connections/{ip}/switch", s.auth(s.handleAdminSwitch))
	m.HandleFunc("GET /api/admin/rules", s.auth(s.handleGetRules))
	m.HandleFunc("PUT /api/admin/rules", s.auth(s.handleSaveRules))
	m.HandleFunc("GET /api/admin/settings", s.auth(s.handleGetSettings))
	m.HandleFunc("PUT /api/admin/settings", s.auth(s.handleSaveSettings))
	m.HandleFunc("GET /api/admin/logs", s.auth(s.handleLogs))
	m.HandleFunc("GET /api/admin/admins", s.auth(s.handleListAdmins))
	m.HandleFunc("POST /api/admin/admins", s.auth(s.handleCreateAdmin))
	m.HandleFunc("PUT /api/admin/admins/{id}", s.auth(s.handleUpdateAdmin))
	m.HandleFunc("DELETE /api/admin/admins/{id}", s.auth(s.handleDeleteAdmin))

	// 静态资源（SPA）
	m.HandleFunc("/", s.handleStatic)
}

// ============ 通用辅助 ============

// writeJSON 输出 JSON
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeErr 输出错误
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// clientIP 从请求提取客户端源 IP（内网环境下唯一标识员工）
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// auth 管理端鉴权中间件
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("gw_session")
		if err != nil || !s.sessions.valid(cookie.Value) {
			writeErr(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		next(w, r)
	}
}

// currentAdmin 返回当前登录管理员（auth 之后调用）
func (s *Server) currentAdmin(r *http.Request) *db.Admin {
	cookie, _ := r.Cookie("gw_session")
	aid, ok := s.sessions.adminID(cookie.Value)
	if !ok {
		return nil
	}
	admins, _ := s.svc.Store().ListAdmins()
	for _, a := range admins {
		if a.ID == aid {
			return a
		}
	}
	return nil
}

// ============ 管理员会话 ============

type adminSessions struct {
	mu       sync.Mutex
	tokens   map[string]int64 // token → adminID
	expireAt map[string]time.Time
}

func newAdminSessions() *adminSessions {
	return &adminSessions{tokens: map[string]int64{}, expireAt: map[string]time.Time{}}
}

func (a *adminSessions) create(adminID int64, ttl time.Duration) string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	token := hex.EncodeToString(buf)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tokens[token] = adminID
	a.expireAt[token] = time.Now().Add(ttl)
	return token
}

func (a *adminSessions) valid(token string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.expireAt[token]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(a.tokens, token)
		delete(a.expireAt, token)
		return false
	}
	return true
}

func (a *adminSessions) adminID(token string) (int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.tokens[token]
	return id, ok
}

func (a *adminSessions) revoke(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.tokens, token)
	delete(a.expireAt, token)
}

// sanitizeIP 供日志使用
func sanitizeIP(s string) string { return strings.TrimSpace(s) }

// formatDuration 人类可读时长
func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
}
