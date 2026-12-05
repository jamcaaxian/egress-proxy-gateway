package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/netpolicy"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/proxyuri"
	"go.yaml.in/yaml/v3"
)

type ImportResult struct {
	Added    int      `json:"added"`
	Updated  int      `json:"updated"`
	Removed  int      `json:"removed"`
	Skipped  int      `json:"skipped"`
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Service) ValidateSubscription(sub *db.Subscription) error {
	if err := s.validateSubscriptionURL(sub.URL); err != nil {
		return err
	}
	if sub.Name == "" || len(sub.Name) > 256 {
		return errors.New("订阅名称为空或过长")
	}
	switch sub.Format {
	case "auto", "clash", "uri":
	default:
		return errors.New("订阅格式无效")
	}
	if sub.AutoUpdateMinute < 0 || sub.AutoUpdateMinute > 10080 {
		return errors.New("订阅间隔必须在 0 到 10080 分钟之间")
	}
	return nil
}

func (s *Service) validateSubscriptionURL(raw string) error {
	u, err := netpolicy.ValidateURL(raw, s.cfg.Outbound.AllowHTTP, s.cfg.Outbound.SubscriptionHosts)
	if err != nil {
		return err
	}
	if ip := config.RemoteIP(u.Hostname()); ip.IsValid() && !s.outbound.Allowed(ip) {
		return netpolicy.ErrDestination
	}
	return nil
}

func (s *Service) UpdateSubscription(ctx context.Context, id int64, actor string, edit func(*db.Subscription)) error {
	err := s.store.Transaction(ctx, func(tx *db.Store) error {
		sub, err := tx.GetSubscription(id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		edit(sub)
		if err := s.ValidateSubscription(sub); err != nil {
			return err
		}
		return tx.UpdateSubscription(sub)
	})
	if err == nil {
		s.audit.Info(actor, "subscription_update_config", fmt.Sprintf("修改订阅 #%d", id))
		signal(s.subWake)
	}
	return err
}

func (s *Service) DeleteSubscription(ctx context.Context, id int64, actor string) error {
	err := s.apply(ctx, nil, func(tx *db.Store) error {
		if _, err := tx.GetSubscription(id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.DeleteNodesBySubscription(id); err != nil {
			return err
		}
		return tx.DeleteSubscription(id)
	})
	if err == nil {
		s.audit.Info(actor, "subscription_delete", fmt.Sprintf("删除订阅 #%d", id))
	}
	return err
}

func (s *Service) ImportSubscription(ctx context.Context, id int64, actor string) (ImportResult, error) {
	var report ImportResult
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if !s.importMu.TryLock() {
		return report, errors.New("订阅更新正在进行")
	}
	defer s.importMu.Unlock()
	sub, err := s.store.GetSubscription(id)
	if errors.Is(err, sql.ErrNoRows) {
		return report, ErrNotFound
	}
	if err != nil {
		return report, err
	}
	if !sub.Enabled {
		return report, errors.New("请先启用订阅")
	}
	body, err := s.fetchSubscription(ctx, sub.URL)
	if err != nil {
		s.audit.Fail(actor, "subscription_refresh", fmt.Sprintf("订阅 #%d 拉取失败", id))
		return report, err
	}
	entries, skipped, err := parseProxies(body, sub.Format, &report.Warnings)
	if err != nil {
		return report, err
	}
	report.Skipped = skipped
	candidates, moreSkipped := subscriptionNodes(entries, sub, &report.Warnings)
	report.Skipped += moreSkipped
	if len(candidates) == 0 && report.Skipped > 0 {
		return report, errors.New("订阅响应没有可用节点，已保留旧节点")
	}
	err = s.apply(ctx, nil, func(tx *db.Store) error {
		latest, err := tx.GetSubscription(id)
		if err != nil || latest.URL != sub.URL || latest.Format != sub.Format || !latest.Enabled {
			return errors.New("订阅在更新期间发生变化，请重试")
		}
		if err := s.syncSubscription(tx, id, candidates, &report); err != nil {
			return err
		}
		return tx.MarkSubscriptionUpdated(id)
	})
	if err != nil {
		s.audit.Fail(actor, "subscription_refresh", fmt.Sprintf("订阅 #%d 校验或应用失败", id))
		return ImportResult{}, err
	}
	s.audit.Info(actor, "subscription_refresh", fmt.Sprintf("订阅 #%d 已更新，新增 %d，更新 %d，移除 %d，跳过 %d", id, report.Added, report.Updated, report.Removed, report.Skipped))
	signal(s.healthWake)
	return report, nil
}

func (s *Service) syncSubscription(tx *db.Store, id int64, candidates []*db.Node, report *ImportResult) error {
	owned, err := tx.ListNodesBySubscription(id)
	if err != nil {
		return err
	}
	all, err := tx.ListNodes("")
	if err != nil {
		return err
	}
	usedNames := make(map[string]bool, len(all))
	byKey := make(map[string]*db.Node, len(owned))
	for _, node := range all {
		usedNames[node.Name] = true
	}
	for _, node := range owned {
		if node.RemoteKey != "" {
			byKey[node.RemoteKey] = node
		}
	}
	// Give stable subscription identities priority over endpoint-based matches.
	reserved := make(map[int64]bool, len(owned))
	for _, candidate := range candidates {
		if node := byKey[candidate.RemoteKey]; node != nil {
			reserved[node.ID] = true
		}
	}
	type endpoint struct {
		protocol, host, params string
		port                   int
	}
	endpointOf := func(node *db.Node) endpoint {
		return endpoint{node.Protocol, node.Server, node.ParamsJSON, node.Port}
	}
	byEndpoint := make(map[endpoint][]*db.Node)
	legacyByName := make(map[string]*db.Node)
	for _, node := range owned {
		if reserved[node.ID] {
			continue
		}
		key := endpointOf(node)
		byEndpoint[key] = append(byEndpoint[key], node)
		if node.RemoteKey == "" {
			legacyByName[node.Name] = node
		}
	}
	seen := make(map[int64]bool, len(owned))
	for _, candidate := range candidates {
		candidate.SubscriptionID = &id
		previous := byKey[candidate.RemoteKey]
		if previous == nil {
			key := endpointOf(candidate)
			matches := byEndpoint[key]
			for len(matches) > 0 && seen[matches[0].ID] {
				matches = matches[1:]
			}
			if len(matches) > 0 {
				previous = matches[0]
				matches = matches[1:]
			}
			byEndpoint[key] = matches
		}
		if previous == nil {
			// Schema v1 had no provider identity. Match the old name and host
			// even if the provider now uses different credentials.
			if legacy := legacyByName[candidate.Name]; legacy != nil && !seen[legacy.ID] &&
				legacy.Server == candidate.Server && legacy.Port == candidate.Port && legacy.Protocol == candidate.Protocol {
				previous = legacy
			}
		}
		if previous == nil {
			name := candidate.Name
			for suffix := 2; usedNames[candidate.Name]; suffix++ {
				tail := fmt.Sprintf(" (%d)", suffix)
				base := name[:min(len(name), 256-len(tail))]
				candidate.Name = strings.ToValidUTF8(base, "") + tail
			}
			if err := tx.CreateNode(candidate); err != nil {
				return err
			}
			usedNames[candidate.Name] = true
			report.Added++
			continue
		}
		seen[previous.ID] = true
		if !sameEndpoint(candidate, previous) || previous.RemoteKey != candidate.RemoteKey {
			next := *previous
			next.Server, next.Port, next.Protocol, next.ParamsJSON, next.RemoteKey = candidate.Server, candidate.Port, candidate.Protocol, candidate.ParamsJSON, candidate.RemoteKey
			if err := tx.UpdateNode(&next); err != nil {
				return err
			}
			if !sameEndpoint(&next, previous) {
				if err := tx.UpdateNodeHealth(next.ID, db.NodeProbing, 0, "", 0); err != nil {
					return err
				}
			}
			report.Updated++
		}
	}
	if report.Skipped == 0 {
		for _, node := range owned {
			if !seen[node.ID] {
				if err := tx.DeleteNode(node.ID); err != nil {
					return err
				}
				report.Removed++
			}
		}
	}
	return nil
}

func subscriptionNodes(entries []map[string]any, sub *db.Subscription, warnings *[]string) ([]*db.Node, int) {
	nameCounts := make(map[string]int)
	for _, e := range entries {
		if name, ok := e["name"].(string); ok {
			nameCounts[strings.TrimSpace(name)]++
		}
	}
	nodes := make([]*db.Node, 0, len(entries))
	seen := make(map[string]bool)
	skipped := 0
	for index, e := range entries {
		name, _ := e["name"].(string)
		server, _ := e["server"].(string)
		protocol, _ := e["type"].(string)
		port, _ := strconv.Atoi(fmt.Sprint(e["port"]))
		originalName := strings.TrimSpace(name)
		if originalName == "" {
			name = fmt.Sprintf("%s-%d", server, port)
		}
		name = strings.NewReplacer(",", "，", "\n", " ", "\r", " ").Replace(strings.TrimSpace(name))
		if db.ReservedNodeName(name) {
			name = "订阅 " + name
		}
		node := &db.Node{Name: name, Server: server, Port: port, Protocol: protocol, Weight: 1,
			Enabled: true, Status: db.NodeProbing, Source: db.SourceSubscription, Remark: "来自订阅 " + sub.Name}
		if err := normalizeNode(node); err != nil {
			addImportWarning(warnings, fmt.Sprintf("节点条目 %d：%v", index+1, err))
			skipped++
			continue
		}
		delete(e, "name")
		delete(e, "type")
		delete(e, "server")
		delete(e, "port")
		raw, err := json.Marshal(e)
		if err != nil {
			addImportWarning(warnings, fmt.Sprintf("节点条目 %d 的协议参数无法读取", index+1))
			skipped++
			continue
		}
		node.ParamsJSON = string(raw)
		key := originalName
		if key == "" || nameCounts[key] > 1 {
			key = fmt.Sprintf("%s\n%s\n%s\n%d\n%s", originalName, node.Protocol, node.Server, node.Port, raw)
		}
		node.RemoteKey = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
		if !seen[node.RemoteKey] {
			nodes = append(nodes, node)
			seen[node.RemoteKey] = true
		}
	}
	return nodes, skipped
}

func (s *Service) fetchSubscription(ctx context.Context, rawURL string) ([]byte, error) {
	if err := s.validateSubscriptionURL(rawURL); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	transport := &http.Transport{DialContext: s.outbound.DialContext, MaxResponseHeaderBytes: 64 << 10, TLSHandshakeTimeout: 8 * time.Second}
	client := &http.Client{Transport: transport, CheckRedirect: netpolicy.Redirects(s.cfg.Outbound.AllowHTTP, s.cfg.Outbound.SubscriptionHosts)}
	defer client.CloseIdleConnections()
	for _, ua := range []string{"mihomo", "gateway-subscription/1.0"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, errors.New("订阅 URL 无效")
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "application/x-yaml, text/plain, */*")
		resp, err := client.Do(req)
		if err != nil {
			return nil, errors.New("订阅连接失败，请检查地址和出站策略")
		}
		if resp.StatusCode == 403 || strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
			resp.Body.Close()
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			return nil, fmt.Errorf("订阅返回 HTTP %d", resp.StatusCode)
		}
		const maxBody = 10 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		resp.Body.Close()
		if err != nil {
			return nil, errors.New("读取订阅响应失败")
		}
		if len(data) > maxBody {
			return nil, errors.New("订阅响应超过 10 MiB")
		}
		prefix := strings.ToLower(strings.TrimSpace(string(data[:min(512, len(data))])))
		if strings.HasPrefix(prefix, "<!doctype html") || strings.HasPrefix(prefix, "<html") {
			continue
		}
		return data, nil
	}
	return nil, errors.New("订阅服务器返回拦截页面")
}

func parseProxies(body []byte, format string, warnings *[]string) ([]map[string]any, int, error) {
	data := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if !strings.ContainsAny(data, ":{}") {
		encoded := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, data)
		for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if decoded, err := encoding.DecodeString(encoded); err == nil {
				data = string(decoded)
				break
			}
		}
	}
	if format != "uri" {
		var document struct {
			Proxies *[]map[string]any `yaml:"proxies"`
		}
		if err := yaml.Unmarshal([]byte(data), &document); err == nil && document.Proxies != nil {
			return *document.Proxies, 0, nil
		}
		if format == "clash" {
			return nil, 0, errors.New("Clash 订阅缺少有效的 proxies 列表")
		}
	}
	var entries []map[string]any
	skipped := 0
	for index, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		entry, err := proxyuri.ParseURI(line)
		if err != nil {
			addImportWarning(warnings, fmt.Sprintf("URI 第 %d 行无法解析", index+1))
			skipped++
		} else {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		return nil, skipped, errors.New("订阅没有可用的节点条目")
	}
	return entries, skipped, nil
}

func addImportWarning(warnings *[]string, message string) {
	if len(*warnings) < 12 {
		*warnings = append(*warnings, message)
	}
}

func (s *Service) runSubscriptions(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	lastAttempt := make(map[int64]time.Time)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.subWake:
		case <-ticker.C:
		}
		subs, err := s.store.ListSubscriptions()
		if err != nil {
			continue
		}
		defaultInterval := s.Settings().AutoUpdateMinutes
		active := make(map[int64]bool, len(subs))
		for _, sub := range subs {
			active[sub.ID] = true
			if ctx.Err() != nil {
				return
			}
			if !sub.Enabled {
				continue
			}
			minutes := sub.AutoUpdateMinute
			if minutes <= 0 {
				minutes = defaultInterval
			}
			interval := time.Duration(minutes) * time.Minute
			if time.Since(sub.LastUpdateAt) < interval || time.Since(lastAttempt[sub.ID]) < min(interval, 5*time.Minute) {
				continue
			}
			lastAttempt[sub.ID] = time.Now()
			_, _ = s.ImportSubscription(ctx, sub.ID, "system")
		}
		for id := range lastAttempt {
			if !active[id] {
				delete(lastAttempt, id)
			}
		}
	}
}
