package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/proxyuri"
)

// ============ 健康检查与出口 IP 探测（FR-CORE-02） ============

// healthCheckOnce 对启用且在内核中的节点逐一探测：
// 先用健康目标（gstatic，与 mihomo url-test 对齐）判定状态与延迟，
// 再尽力经节点探测出口 IP（失败不影响状态）。
// 连续失败达阈值 → down 并迁移其上员工。
func (s *Service) healthCheckOnce(ctx context.Context) {
	nodes, err := s.store.ListEnabledNodes()
	if err != nil {
		return
	}
	// 只探测内核中存在的节点
	active := make(map[string]bool)
	for _, n := range s.kernel.NodeNames() {
		active[n] = true
	}
	timeout := time.Duration(s.settings.HealthTimeoutSeconds) * time.Second
	healthURL := s.settings.HealthURL
	if healthURL == "" {
		healthURL = "http://www.gstatic.com/generate_204"
	}

	for _, n := range nodes {
		if !active[n.Name] {
			continue
		}
		latency, _, err := s.kernel.ProbeNode(ctx, n.Name, healthURL, timeout)
		if err == nil {
			// 健康：尽力探测出口 IP
			exitIP := s.probeExitIP(ctx, n.Name, timeout)
			if n.Status != db.NodeOnline {
				s.audit.Info(n.Name, "node_recovered", "节点恢复在线，延迟 "+fmt.Sprint(latency)+"ms")
			}
			_ = s.store.UpdateNodeHealth(n.ID, db.NodeOnline, latency, exitIP, 0)
			continue
		}
		// 失败：递增失败计数
		fail := n.FailCount + 1
		if fail >= s.settings.FailThreshold {
			_ = s.store.UpdateNodeHealth(n.ID, db.NodeDown, n.LatencyMS, n.ExitIP, fail)
			if n.Status != db.NodeDown {
				s.audit.Warn(n.Name, "node_down", "连续 "+fmt.Sprint(fail)+" 次探测失败，节点失效")
				_ = s.migrateFromNode(n.ID, n.Name, "node_down")
			}
		} else {
			_ = s.store.UpdateNodeHealth(n.ID, db.NodeProbing, n.LatencyMS, n.ExitIP, fail)
		}
	}
}

// RunHealthCheck 立即执行一轮全节点健康检查（管理端「一键测速」）。
// 同步执行；调用方可等其结束后读取最新节点状态。
func (s *Service) RunHealthCheck(ctx context.Context) {
	s.healthCheckOnce(ctx)
}

// probeExitIP 尽力经节点探测出口 IP（多目标轮换），失败返回空串
func (s *Service) probeExitIP(ctx context.Context, nodeName string, timeout time.Duration) string {
	targets := s.settings.ProbeTargets
	if len(targets) == 0 {
		return ""
	}
	s.probeRotate++
	target := targets[s.probeRotate%len(targets)]
	_, exitIP, err := s.kernel.ProbeNode(ctx, nodeName, target, timeout)
	if err != nil {
		return ""
	}
	return exitIP
}

// ============ 订阅拉取与解析（FR-CORE-01 / FR-ADM-03） ============

// ImportSubscription 拉取订阅内容并同步节点入库。
// 返回本次新增节点数。
func (s *Service) ImportSubscription(sub *db.Subscription) (int, error) {
	body, err := fetchURL(sub.URL)
	if err != nil {
		return 0, fmt.Errorf("拉取订阅失败: %w", err)
	}
	entries, err := parseClashProxies(body)
	if err != nil {
		return 0, fmt.Errorf("解析订阅失败: %w", err)
	}
	added := 0
	for _, e := range entries {
		name, _ := e["name"].(string)
		server, _ := e["server"].(string)
		port, _ := toInt(e["port"])
		typ, _ := e["type"].(string)
		if name == "" || server == "" || port <= 0 || typ == "" {
			continue
		}
		// 去重：同 server:port:protocol 视为同一节点
		existing, err := s.store.FindNodeByEndpoint(server, port, typ)
		if err != nil {
			return added, err
		}
		params, err := json.Marshal(e)
		if err != nil {
			continue
		}
		if existing != nil {
			// 更新参数与归属，保持 ID 稳定（会话引用不失效）
			existing.ParamsJSON = string(params)
			existing.Name = name
			existing.SubscriptionID = &sub.ID
			existing.Enabled = true
			_ = s.store.UpdateNode(existing)
			continue
		}
		node := &db.Node{
			Name:           name,
			Server:         server,
			Port:           port,
			Protocol:       typ,
			ParamsJSON:     string(params),
			Weight:         1.0,
			Enabled:        true,
			Status:         db.NodeProbing,
			Source:         db.SourceSubscription,
			SubscriptionID: &sub.ID,
			Remark:         "来自订阅 " + sub.Name,
		}
		if err := s.store.CreateNode(node); err != nil {
			// 名称冲突（唯一约束）：加后缀重试
			node.Name = fmt.Sprintf("%s-%d", name, node.ID+10000)
			if err2 := s.store.CreateNode(node); err2 != nil {
				return added, err2
			}
		}
		added++
	}
	_ = s.store.MarkSubscriptionUpdated(sub.ID)
	s.ScheduleRebuild()
	return added, nil
}

// autoUpdateSubscriptions 自动更新启用的订阅
func (s *Service) autoUpdateSubscriptions() {
	subs, err := s.store.ListSubscriptions()
	if err != nil {
		return
	}
	for _, sub := range subs {
		if !sub.Enabled {
			continue
		}
		// 距上次更新不足自动间隔则跳过
		if !sub.LastUpdateAt.IsZero() && time.Since(sub.LastUpdateAt) < time.Duration(s.settings.AutoUpdateMinutes)*time.Minute {
			continue
		}
		n, err := s.ImportSubscription(sub)
		if err != nil {
			s.audit.Warn(sub.Name, "subscription_update", "更新失败: "+err.Error())
			continue
		}
		s.audit.Info(sub.Name, "subscription_update", fmt.Sprintf("自动更新完成，新增 %d 个节点", n))
	}
}

// ============ 清理任务 ============

// cleanupOnce 清理过期会话与超期审计日志
func (s *Service) cleanupOnce() {
	// 会话过期回收
	cut := time.Now().Add(-time.Duration(s.settings.SessionExpireHours) * time.Hour)
	n, err := s.store.DeleteStaleSessions(cut.UTC().Format(time.RFC3339Nano))
	if err == nil && n > 0 {
		s.audit.Info("system", "session_cleanup", fmt.Sprintf("回收 %d 个过期会话", n))
		s.ScheduleRebuild()
	}
	// 审计日志滚动清理
	logCut := time.Now().Add(-time.Duration(s.settings.LogRetentionDays) * 24 * time.Hour)
	_, _ = s.store.DeleteAuditLogsBefore(logCut.UTC().Format(time.RFC3339Nano))
}

// ============ 订阅解析辅助 ============

// fetchURL 下载订阅内容。
// 部分机场订阅按 User-Agent 区分返回格式且对异常 UA 返回 Cloudflare 拦截页，
// 因此依次尝试多组 UA，直到拿到非 HTML 内容。
func fetchURL(url string) ([]byte, error) {
	uas := []string{
		"clash-verge/v2.0.2",
		"mihomo/1.19.9",
		"v2rayN/6.0.0",
		"gateway-subscription/1.0",
	}
	var lastErr error
	for _, ua := range uas {
		body, err := fetchURLWithUA(url, ua)
		if err != nil {
			lastErr = err
			continue
		}
		// Cloudflare 拦截页特征：HTML 且非订阅内容
		if looksLikeHTML(body) {
			lastErr = fmt.Errorf("订阅返回拦截页（UA %s）", ua)
			continue
		}
		return body, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("订阅拉取失败")
}

// fetchURLWithUA 以指定 UA 拉取一次
func fetchURLWithUA(rawURL string, ua string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/x-yaml, text/plain, */*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 10<<20))
}

// looksLikeHTML 粗判响应是否为 HTML 拦截页
func looksLikeHTML(body []byte) bool {
	s := strings.ToLower(strings.TrimSpace(string(body[:min(len(body), 512)])))
	return strings.HasPrefix(s, "<!doctype html") || strings.HasPrefix(s, "<html")
}

// parseClashProxies 解析订阅内容为 Clash proxy 条目列表。
// 支持三种形态：base64（解码后可能为 Clash YAML 或 URI 列表）、Clash YAML、URI 列表。
func parseClashProxies(body []byte) ([]map[string]any, error) {
	data := body
	// base64 探测（去除空白后按 base64 尝试解码）
	trimmed := strings.TrimSpace(string(body))
	if looksLikeBase64(trimmed) {
		if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
			data = decoded
		}
	}
	// 形态一：Clash YAML
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &doc); err == nil && len(doc.Proxies) > 0 {
		return doc.Proxies, nil
	}
	// 形态二：URI 列表（vless:// vmess:// ss:// trojan:// 等，逐行）
	var entries []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		entry, err := proxyuri.ParseURI(line)
		if err != nil {
			continue // 跳过无法解析的行
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("订阅内容无法解析（非 Clash YAML 且无可用 URI）")
	}
	return entries, nil
}

// looksLikeBase64 粗判是否为 base64 文本（无冒号与空格的长字符）
func looksLikeBase64(s string) bool {
	if len(s) < 16 || strings.ContainsAny(s, ": {}\n") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '+' || r == '/' || r == '=') {
			return false
		}
	}
	return true
}

// toInt 将 yaml 数字转为 int
func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	case string:
		var n int
		if _, err := fmt.Sscanf(t, "%d", &n); err == nil {
			return n, true
		}
	}
	return 0, false
}

// detectGatewayIP 探测网关自身内网 IPv4（用于直连白名单与页面注入）。
// 优先 RFC1918 私网段，跳过 fake-ip 保留段（198.18.0.0/15）与回环。
func detectGatewayIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	best := ""
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.To4() == nil {
				continue
			}
			ip4 := ip.To4()
			// 跳过 fake-ip / 保留段
			if ip4[0] == 198 && ip4[1] == 18 {
				continue
			}
			if isPrivate(ip4) {
				return ip.String()
			}
			if best == "" {
				best = ip.String()
			}
		}
	}
	return best
}

// isPrivate 判断是否为 RFC1918 私网地址
func isPrivate(ip net.IP) bool {
	return ip[0] == 10 ||
		(ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31) ||
		(ip[0] == 192 && ip[1] == 168)
}
