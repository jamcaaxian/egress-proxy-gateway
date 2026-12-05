package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/app"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
)

func localHandler(t *testing.T) http.Handler {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Admin.InitialPassword = "fixture-owner-password"
	s, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return NewServer(s).Handler()
}

func apiRequest(h http.Handler, method, path string, body any, session *http.Cookie) *httptest.ResponseRecorder {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "https://localhost"+path, bytes.NewReader(data))
	r.RemoteAddr = "127.0.0.1:12345"
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if session != nil {
		r.AddCookie(session)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func login(t *testing.T, h http.Handler, user, password string) *http.Cookie {
	t.Helper()
	response := apiRequest(h, http.MethodPost, "/api/admin/login", map[string]string{"username": user, "password": password}, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("login status %d", response.Code)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie missing security attributes")
	}
	return cookies[0]
}

func TestAccountChangesInvalidateSessions(t *testing.T) {
	h := localHandler(t)
	owner := login(t, h, "admin", "fixture-owner-password")
	w := apiRequest(h, http.MethodPost, "/api/admin/admins", map[string]string{"username": "operator", "password": "fixture-operator-password"}, owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("create operator %d: %s", w.Code, w.Body.String())
	}
	operator := login(t, h, "operator", "fixture-operator-password")
	w = apiRequest(h, http.MethodPut, "/api/admin/admins/2", map[string]string{"password": "fixture-new-operator-password"}, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("reset %d: %s", w.Code, w.Body.String())
	}
	if got := apiRequest(h, http.MethodGet, "/api/admin/stats", nil, operator).Code; got != http.StatusUnauthorized {
		t.Fatalf("old session result %d", got)
	}
	operator = login(t, h, "operator", "fixture-new-operator-password")
	for _, change := range []struct {
		method string
		body   any
	}{
		{http.MethodPut, map[string]bool{"enabled": false}},
		{http.MethodDelete, nil},
	} {
		if got := apiRequest(h, change.method, "/api/admin/admins/2", change.body, owner).Code; got != http.StatusOK {
			t.Fatalf("admin change result %d", got)
		}
		if got := apiRequest(h, http.MethodGet, "/api/admin/me", nil, operator).Code; got != http.StatusUnauthorized {
			t.Fatalf("inactive session result %d", got)
		}
	}
	if got := apiRequest(h, http.MethodPut, "/api/admin/admins/1", map[string]bool{"enabled": false}, owner).Code; got != http.StatusBadRequest {
		t.Fatalf("last administrator disable result %d", got)
	}
}

func TestEmptyLogsAreJSONArray(t *testing.T) {
	h := localHandler(t)
	owner := login(t, h, "admin", "fixture-owner-password")
	got := apiRequest(h, http.MethodGet, "/api/admin/logs?keyword=missing-entry", nil, owner)
	if got.Code != http.StatusOK || !bytes.Contains(got.Body.Bytes(), []byte(`"logs":[]`)) {
		t.Fatalf("empty logs: %d %s", got.Code, got.Body.String())
	}
}

func TestAdminRequiresLocalOrApprovedTLSNetwork(t *testing.T) {
	h := localHandler(t)
	r := httptest.NewRequest(http.MethodGet, "https://localhost/api/admin/me", nil)
	r.RemoteAddr = "192.0.2.47:1234"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unexpected network policy status: %d", w.Code)
	}
}

func TestOriginAndBodyValidation(t *testing.T) {
	h := localHandler(t)
	for index, header := range []struct {
		origin, contentType string
		code                int
	}{
		{"https://other.example.net", "application/json", http.StatusForbidden},
		{"https://localhost", "text/plain", http.StatusUnsupportedMediaType},
	} {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "https://localhost/api/admin/login", bytes.NewBufferString("{}"))
			r.RemoteAddr = "127.0.0.1:12345"
			r.Header.Set("Origin", header.origin)
			r.Header.Set("Content-Type", header.contentType)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != header.code {
				t.Fatalf("response %d, want %d", w.Code, header.code)
			}
		})
	}
}
