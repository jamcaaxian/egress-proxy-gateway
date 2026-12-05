package api

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/app"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/scripts"
)

func (s *Server) handleSiteConfig(w http.ResponseWriter, r *http.Request) {
	settings := s.svc.Settings()
	writeJSON(w, http.StatusOK, map[string]any{
		"gatewayIP": s.svc.GatewayIP(), "proxyPort": s.svc.ProxyPort(),
		"proxyAddress": net.JoinHostPort(s.svc.GatewayIP(), strconv.Itoa(s.svc.ProxyPort())),
		"probeTargets": settings.ProbeTargets, "testTargets": settings.TestTargets,
	})
}

func (s *Server) handleExitIPs(w http.ResponseWriter, r *http.Request) {
	nodes, invalid := s.svc.NodeStates()
	seen := map[string]bool{}
	ips := make([]string, 0)
	for _, n := range nodes {
		if app.NodeEnabled(n) && invalid[n.ID] == "" && n.Status == db.NodeOnline && n.ExitIP != "" && !seen[n.ExitIP] {
			ips = append(ips, n.ExitIP)
			seen[n.ExitIP] = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"gatewayIP": s.svc.GatewayIP(), "nodeExitIPs": ips})
}

func (s *Server) handleEmployeeNodes(w http.ResponseWriter, r *http.Request) {
	nodes, invalid := s.svc.NodeStates()
	current := s.svc.CurrentEmployee(clientIP(r))
	out := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		if app.NodeEnabled(n) && invalid[n.ID] == "" {
			out = append(out, nodePublic(n, current != nil && current.ID == n.ID))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCurrent(w http.ResponseWriter, r *http.Request) {
	node := s.svc.CurrentEmployee(clientIP(r))
	if node == nil {
		writeJSON(w, http.StatusOK, map[string]any{"node": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": nodePublic(node, true)})
}

func (s *Server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	node, err := s.svc.SwitchEmployee(clientIP(r))
	if err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": nodePublic(node, true)})
}

func (s *Server) handleConnectivity(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limit.take("connectivity/"+ip.String(), 3, time.Minute) {
		writeErr(w, http.StatusTooManyRequests, "检测频率过高")
		return
	}
	select {
	case s.probes <- struct{}{}:
		defer func() { <-s.probes }()
	default:
		writeErr(w, http.StatusTooManyRequests, "检测服务繁忙，请稍后重试")
		return
	}
	result, err := s.svc.TestConnectivity(r.Context(), ip)
	if err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleDownloadScript(w http.ResponseWriter, r *http.Request) {
	name, content, mime, err := scripts.Generate(scripts.OS(r.PathValue("os")), s.svc.GatewayIP(), s.svc.ProxyPort(), r.URL.Query().Get("format"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.limit.take("download-log/"+clientIP(r).String(), 3, time.Minute) {
		s.svc.Audit().Info(clientIP(r).String(), "script_download", "下载 "+name)
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, content)
}

func nodePublic(n *db.Node, current bool) map[string]any {
	return map[string]any{"id": n.ID, "name": n.Name, "status": n.Status, "latencyMs": n.LatencyMS, "current": current}
}
