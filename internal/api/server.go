package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/app"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
)

type Server struct {
	svc            *app.Service
	handler        http.Handler
	sessions       *adminSessions
	limit          requestLimits
	passwordChecks chan struct{}
	probes         chan struct{}
}

func NewServer(svc *app.Service) *Server {
	s := &Server{
		svc: svc, sessions: newAdminSessions(), passwordChecks: make(chan struct{}, 8), probes: make(chan struct{}, 8),
	}
	mux := http.NewServeMux()
	s.routes(mux)
	s.handler = http.NewCrossOriginProtection().Handler(mux)
	return s
}

func (s *Server) Handler() http.Handler { return http.HandlerFunc(s.serveHTTP) }

type remoteKey struct{}
type remoteInfo struct {
	ip     netip.Addr
	secure bool
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	info := remoteInfo{config.RemoteIP(r.RemoteAddr), r.TLS != nil}
	if s.svc.TrustsProxy(info.ip) {
		if values := strings.Join(r.Header.Values("X-Forwarded-For"), ","); values != "" {
			chain := strings.Split(values, ",")
			for i := len(chain) - 1; i >= 0 && s.svc.TrustsProxy(info.ip); i-- {
				ip, err := netip.ParseAddr(strings.TrimSpace(chain[i]))
				if err != nil || ip.Zone() != "" {
					writeErr(w, http.StatusBadRequest, "代理转发地址无效")
					return
				}
				info.ip = ip.Unmap()
			}
		}
		info.secure = info.secure || r.Header.Get("X-Forwarded-Proto") == "https"
	}
	r = r.WithContext(context.WithValue(r.Context(), remoteKey{}, info))
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	connect := "connect-src 'self' https:"
	if s.svc.AllowsHTTPProbes() && !info.secure {
		connect += " http:"
	}
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+connect+"; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
	if info.secure {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	path := r.URL.Path
	if path == "/admin" || strings.HasPrefix(path, "/admin/") || path == "/api/admin" || strings.HasPrefix(path, "/api/admin/") {
		if !s.svc.AllowsAdmin(info.ip) || !info.secure && !info.ip.IsLoopback() {
			writeErr(w, http.StatusForbidden, "此地址无法访问管理后台")
			return
		}
	} else if path != "/readyz" && !s.svc.AllowsEmployee(info.ip) {
		writeErr(w, http.StatusForbidden, "此地址无法访问员工端")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		u, err := url.Parse(origin)
		scheme := "http"
		if info.secure {
			scheme = "https"
		}
		if err != nil || u.Scheme != scheme || !strings.EqualFold(u.Host, r.Host) || u.User != nil || u.Path != "" {
			writeErr(w, http.StatusForbidden, "请求来源与网关不一致")
			return
		}
	}
	s.handler.ServeHTTP(w, r)
}

func clientIP(r *http.Request) netip.Addr {
	if info, ok := r.Context().Value(remoteKey{}).(remoteInfo); ok {
		return info.ip
	}
	return config.RemoteIP(r.RemoteAddr)
}

func isSecure(r *http.Request) bool {
	info, _ := r.Context().Value(remoteKey{}).(remoteInfo)
	return r.TLS != nil || info.secure
}

func (s *Server) routes(m *http.ServeMux) {
	m.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if !s.svc.Ready() {
			writeErr(w, http.StatusServiceUnavailable, "代理未就绪")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ready": true})
	})
	m.HandleFunc("GET /api/site-config", s.handleSiteConfig)
	m.HandleFunc("GET /api/exit-ips", s.handleExitIPs)
	m.HandleFunc("GET /api/nodes", s.handleEmployeeNodes)
	m.HandleFunc("GET /api/current", s.handleCurrent)
	m.HandleFunc("POST /api/switch", s.handleSwitch)
	m.HandleFunc("GET /api/proxy-check", s.handleExitIPs)
	m.HandleFunc("POST /api/connectivity", s.handleConnectivity)
	m.HandleFunc("GET /api/download-script/{os}", s.handleDownloadScript)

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
	m.HandleFunc("/", s.handleStatic)
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		writeErr(w, http.StatusUnsupportedMediaType, "请求需要 application/json")
		return false
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			writeErr(w, http.StatusRequestEntityTooLarge, "请求体过大")
		} else {
			writeErr(w, http.StatusBadRequest, "JSON 请求不合法或包含未知字段")
		}
		return false
	}
	if !errors.Is(decoder.Decode(new(any)), io.EOF) {
		writeErr(w, http.StatusBadRequest, "请求只能包含一个 JSON 值")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("写入 API 响应失败: %v", err)
	}
}

func writeErr(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func appError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, app.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		writeErr(w, http.StatusNotFound, "记录不存在")
	case errors.Is(err, app.ErrCooldown):
		writeErr(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, app.ErrNoNode), errors.Is(err, app.ErrNoAlternative), errors.Is(err, app.ErrHealthRunning):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusRequestTimeout, "操作超时")
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func formatDuration(d time.Duration) string {
	d = max(0, d).Truncate(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return d.String()
}
