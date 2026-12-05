package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/adminauth"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "gw_session"

type adminKey struct{}

type adminSession struct {
	id      int64
	version int64
	expires time.Time
}

type adminSessions struct {
	mu     sync.Mutex
	tokens map[string]adminSession
}

func newAdminSessions() *adminSessions {
	return &adminSessions{tokens: map[string]adminSession{}}
}

func (s *adminSessions) create(a *db.Admin, ttl time.Duration) string {
	var bytes [32]byte
	rand.Read(bytes[:])
	token := hex.EncodeToString(bytes[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, existing := range s.tokens {
		if !existing.expires.After(now) {
			delete(s.tokens, key)
		}
	}
	if len(s.tokens) >= 4096 {
		return ""
	}
	s.tokens[token] = adminSession{a.ID, a.AuthVersion, now.Add(ttl)}
	return token
}

func (s *adminSessions) get(token string) (adminSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.tokens[token]
	if ok && !record.expires.After(time.Now()) {
		delete(s.tokens, token)
		ok = false
	}
	return record, ok
}

func (s *adminSessions) revoke(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tokens, token)
}

func (s *adminSessions) revokeAdmin(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, session := range s.tokens {
		if session.id == id {
			delete(s.tokens, key)
		}
	}
}

type requestLimits struct {
	mu        sync.Mutex
	keys      map[string]requestWindow
	lastSweep time.Time
}
type requestWindow struct {
	until time.Time
	count int
}

func (l *requestLimits) take(key string, maxCount int, period time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.keys == nil {
		l.keys = make(map[string]requestWindow)
	}
	if now.Sub(l.lastSweep) > time.Minute {
		for k, w := range l.keys {
			if !w.until.After(now) {
				delete(l.keys, k)
			}
		}
		l.lastSweep = now
	}
	w, exists := l.keys[key]
	if !exists && len(l.keys) >= 8192 {
		return false
	}
	if !w.until.After(now) {
		w = requestWindow{until: now.Add(period)}
	}
	if w.count >= maxCount {
		return false
	}
	w.count++
	l.keys[key] = w
	return true
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		session, ok := s.sessions.get(cookie.Value)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		admin, err := s.svc.Store().GetAdmin(session.id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusServiceUnavailable, "账号存储暂时不可用")
			return
		}
		if admin == nil || !admin.Enabled || admin.Role != "admin" || admin.AuthVersion != session.version {
			s.sessions.revoke(cookie.Value)
			writeErr(w, http.StatusUnauthorized, "账号或会话已失效")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), adminKey{}, admin)))
	}
}

func currentAdmin(r *http.Request) *db.Admin {
	admin, _ := r.Context().Value(adminKey{}).(*db.Admin)
	return admin
}

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-gateway-account"), bcrypt.DefaultCost)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var input struct{ Username, Password string }
	if !readJSON(w, r, &input) {
		return
	}
	ip := clientIP(r).String()
	if !s.limit.take("login-ip/"+ip, 10, time.Minute) || !s.limit.take("login-all", 60, time.Minute) {
		writeErr(w, http.StatusTooManyRequests, "登录请求过于频繁")
		return
	}
	if !adminauth.ValidUsername(input.Username) || len(input.Password) > 72 {
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	select {
	case s.passwordChecks <- struct{}{}:
		defer func() { <-s.passwordChecks }()
	default:
		writeErr(w, http.StatusTooManyRequests, "登录服务繁忙，请稍后重试")
		return
	}
	account, err := s.svc.Store().GetAdminByUsername(input.Username)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusServiceUnavailable, "账号存储暂时不可用")
		return
	}
	hash := dummyHash
	if account != nil {
		hash = []byte(account.PasswordHash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(input.Password)) != nil || account == nil || !account.Enabled || account.Role != "admin" {
		s.svc.Audit().Fail(ip, "admin_login", "登录凭据无效")
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	ttl := s.svc.AdminTTL()
	token := s.sessions.create(account, ttl)
	if token == "" {
		writeErr(w, http.StatusServiceUnavailable, "管理员会话已达上限")
		return
	}
	if old, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.revoke(old.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: isSecure(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(ttl / time.Second)})
	s.svc.Audit().Info(account.Username, "admin_login", "管理员登录")
	writeJSON(w, http.StatusOK, map[string]any{"admin": adminView(account)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if token, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.revoke(token.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, Secure: isSecure(r), SameSite: http.SameSiteStrictMode, MaxAge: -1})
	s.svc.Audit().Info(currentAdmin(r).Username, "admin_logout", "管理员退出")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"admin": adminView(currentAdmin(r))})
}

func adminView(a *db.Admin) map[string]any {
	return map[string]any{"id": a.ID, "username": a.Username, "role": a.Role}
}

func idValue(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "记录 ID 无效")
		return 0, false
	}
	return id, true
}
