package api

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/scripts"
)

// handleSiteConfig 员工端站点配置（FR-EMP-01/02/06）
func (s *Server) handleSiteConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"gatewayIP":    s.svc.GatewayIP(),
		"proxyPort":    s.svc.ProxyPort(),
		"probeTargets": s.svc.Settings().ProbeTargets,
		"testTargets":  s.svc.Settings().TestTargets,
	})
}

// handleExitIPs 已知节点出口 IP 集合 + 网关自身 IP（FR-EMP-01 检测比对）
func (s *Server) handleExitIPs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"gatewayIP":   s.svc.GatewayIP(),
		"nodeExitIPs": s.nodeExitIPs(),
	})
}

// nodeExitIPs 收集启用节点的去重出口 IP
func (s *Server) nodeExitIPs() []string {
	nodes, err := s.svc.Store().ListEnabledNodes()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range nodes {
		ip := strings.TrimSpace(n.ExitIP)
		if ip != "" && !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	return out
}

// handleEmployeeNodes 员工端节点列表（不下发地址与协议参数）
func (s *Server) handleEmployeeNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.svc.Store().ListEnabledNodes()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败")
		return
	}
	ip := clientIP(r)
	currentName := ""
	if sess, _ := s.svc.Sessions().Get(ip); sess != nil {
		if n, _ := s.svc.Store().GetNode(sess.NodeID); n != nil {
			currentName = n.Name
		}
	}
	type nodeView struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Status    string `json:"status"`
		LatencyMS int    `json:"latencyMs"`
		Current   bool   `json:"current"`
	}
	out := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, nodeView{
			ID:        n.ID,
			Name:      n.Name,
			Status:    string(n.Status),
			LatencyMS: n.LatencyMS,
			Current:   n.Name == currentName,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCurrent 当前源 IP 的分配节点；首次访问自动分配（PRD：新员工自动分配）。
func (s *Server) handleCurrent(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	node, err := s.svc.EnsureEmployee(ip)
	if err != nil {
		// 无可用节点时返回 null，前端显示提示
		writeJSON(w, http.StatusOK, map[string]any{"node": nil, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": nodePublic(node, true)})
}

// handleSwitch 员工手动切换节点（冷却 + 避开当前）
func (s *Server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	node, err := s.svc.SwitchEmployee(ip)
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, err.Error())
		return
	}
	s.svc.Audit().Info(ip, "employee_switch", "手动切换 → "+node.Name)
	writeJSON(w, http.StatusOK, map[string]any{"node": nodePublic(node, true)})
}

// handleProxyCheck 后端兜底检测：返回网关直连出口探测结果与节点出口 IP 集合
func (s *Server) handleProxyCheck(w http.ResponseWriter, r *http.Request) {
	exitIP := s.directEgressProbe()
	writeJSON(w, http.StatusOK, map[string]any{
		"exitIP":      exitIP,
		"gatewayIP":   s.svc.GatewayIP(),
		"nodeExitIPs": s.nodeExitIPs(),
	})
}

// directEgressProbe 网关自身直连探测出口 IP（尽力而为）
func (s *Server) directEgressProbe() string {
	targets := s.svc.Settings().ProbeTargets
	if len(targets) == 0 {
		return ""
	}
	client := &http.Client{Timeout: 5 * time.Second}
	for _, t := range targets {
		resp, err := client.Get(t)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		resp.Body.Close()
		s := strings.TrimSpace(string(body))
		if ip := net.ParseIP(strings.Trim(s, `"`)); ip != nil {
			return strings.Trim(s, `"`)
		}
	}
	return ""
}

// handleDownloadScript 一键配置脚本下载（FR-EMP-03）
func (s *Server) handleDownloadScript(w http.ResponseWriter, r *http.Request) {
	osName := r.PathValue("os")
	format := r.URL.Query().Get("format")
	if !scripts.Supported(osName) {
		writeErr(w, http.StatusBadRequest, "不支持的操作系统")
		return
	}
	filename, content, mime, err := scripts.Generate(scripts.OS(osName), s.svc.GatewayIP(), s.svc.ProxyPort(), format)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ip := clientIP(r)
	s.svc.Audit().Info(ip, "script_download", fmt.Sprintf("下载 %s", filename))
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, content)
}

// nodePublic 员工可见的节点信息（绝不下发 server/port/params）
func nodePublic(n *db.Node, current bool) map[string]any {
	return map[string]any{
		"id":        n.ID,
		"name":      n.Name,
		"status":    string(n.Status),
		"latencyMs": n.LatencyMS,
		"current":   current,
	}
}
