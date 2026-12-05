package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/adminauth"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/app"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
)

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	nodes, nodeErrors := s.svc.NodeStates()
	online, down, maintain := 0, 0, 0
	for _, node := range nodes {
		switch {
		case node.Maintain:
			maintain++
		case node.Enabled && nodeErrors[node.ID] != "":
			down++
		case node.Enabled && node.Status == db.NodeOnline:
			online++
		case node.Enabled && node.Status == db.NodeDown:
			down++
		}
	}
	m := s.svc.Metrics()
	writeJSON(w, http.StatusOK, map[string]any{
		"nodeCount": len(nodes), "onlineNodes": online, "downNodes": down, "maintainNodes": maintain,
		"activeSessions": s.svc.SessionCount(), "connections": len(m.Connections), "ready": s.svc.Ready(), "connectionCounts": m.Counts,
		"traffic": map[string]int64{"uploadTotal": m.UploadTotal, "downloadTotal": m.DownloadTotal, "upRate": m.UpPerSecond, "downRate": m.DownPerSecond},
	})
}

func (s *Server) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs, err := s.svc.Store().ListSubscriptions()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "订阅暂时不可用")
		return
	}
	counts, err := s.svc.Store().SubscriptionNodeCounts()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "订阅节点暂时不可用")
		return
	}
	out := make([]map[string]any, 0, len(subs))
	for _, sub := range subs {
		var lastUpdate *time.Time
		if !sub.LastUpdateAt.IsZero() {
			lastUpdate = &sub.LastUpdateAt
		}
		var host string
		if u, err := url.Parse(sub.URL); err == nil {
			host = u.Hostname()
		}
		out = append(out, map[string]any{"id": sub.ID, "name": sub.Name, "host": host, "format": sub.Format, "enabled": sub.Enabled,
			"autoUpdateMinutes": sub.AutoUpdateMinute, "lastUpdateAt": lastUpdate, "nodeCount": counts[sub.ID]})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name              string `json:"name"`
		URL               string `json:"url"`
		Format            string `json:"format"`
		Enabled           *bool  `json:"enabled"`
		AutoUpdateMinutes int    `json:"autoUpdateMinutes"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	sub := &db.Subscription{Name: strings.TrimSpace(input.Name), URL: strings.TrimSpace(input.URL), Format: input.Format,
		Enabled: input.Enabled == nil || *input.Enabled, AutoUpdateMinute: input.AutoUpdateMinutes}
	if sub.Name == "" {
		sub.Name = "订阅-" + time.Now().Format("20060102-150405")
	}
	if sub.Format == "" {
		sub.Format = "auto"
	}
	if err := s.svc.ValidateSubscription(sub); err != nil {
		appError(w, err)
		return
	}
	if err := s.svc.Store().CreateSubscription(sub); err != nil {
		writeErr(w, http.StatusInternalServerError, "创建订阅失败")
		return
	}
	s.svc.Audit().Info(currentAdmin(r).Username, "subscription_add", "新增订阅 "+sub.Name)
	writeJSON(w, http.StatusCreated, map[string]int64{"id": sub.ID})
}

func (s *Server) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := idValue(w, r)
	if !ok {
		return
	}
	var input struct {
		Name              *string `json:"name"`
		URL               *string `json:"url"`
		Format            *string `json:"format"`
		Enabled           *bool   `json:"enabled"`
		AutoUpdateMinutes *int    `json:"autoUpdateMinutes"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	err := s.svc.UpdateSubscription(r.Context(), id, currentAdmin(r).Username, func(sub *db.Subscription) {
		if input.Name != nil {
			sub.Name = strings.TrimSpace(*input.Name)
		}
		if input.URL != nil {
			sub.URL = strings.TrimSpace(*input.URL)
			sub.LastUpdateAt = time.Time{}
		}
		if input.Format != nil && sub.Format != *input.Format {
			sub.Format = *input.Format
			sub.LastUpdateAt = time.Time{}
		}
		if input.Enabled != nil {
			sub.Enabled = *input.Enabled
		}
		if input.AutoUpdateMinutes != nil {
			sub.AutoUpdateMinute = *input.AutoUpdateMinutes
		}
	})
	if err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := idValue(w, r)
	if !ok {
		return
	}
	if err := s.svc.DeleteSubscription(r.Context(), id, currentAdmin(r).Username); err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUpdateSubscriptionNow(w http.ResponseWriter, r *http.Request) {
	id, ok := idValue(w, r)
	if !ok {
		return
	}
	result, err := s.svc.ImportSubscription(r.Context(), id, currentAdmin(r).Username)
	if err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAdminNodes(w http.ResponseWriter, r *http.Request) {
	nodes, nodeErrors := s.svc.NodeStates()
	counts := s.svc.Metrics().Counts
	out := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		var checked *time.Time
		if !n.LastCheckAt.IsZero() {
			checked = &n.LastCheckAt
		}
		out = append(out, map[string]any{
			"id": n.ID, "name": n.Name, "server": n.Server, "port": n.Port, "protocol": n.Protocol, "weight": n.Weight,
			"enabled": n.Enabled, "maintain": n.Maintain, "status": n.Status, "latencyMs": n.LatencyMS, "exitIp": n.ExitIP,
			"failCount": n.FailCount, "source": n.Source, "remark": n.Remark, "configError": nodeErrors[n.ID], "connectionCount": counts[n.Name], "lastCheckAt": checked,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name     string         `json:"name"`
		Server   string         `json:"server"`
		Port     int            `json:"port"`
		Protocol string         `json:"protocol"`
		Params   map[string]any `json:"params"`
		Weight   *float64       `json:"weight"`
		Remark   string         `json:"remark"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	weight := 1.0
	if input.Weight != nil {
		weight = *input.Weight
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = fmt.Sprintf("%s-%d", input.Server, input.Port)
	}
	raw, err := json.Marshal(input.Params)
	if err != nil {
		appError(w, err)
		return
	}
	node := &db.Node{Name: name, Server: input.Server, Port: input.Port, Protocol: input.Protocol, ParamsJSON: string(raw),
		Weight: weight, Enabled: true, Status: db.NodeProbing, Source: db.SourceManual, Remark: input.Remark}
	if err := s.svc.AddNode(r.Context(), node, currentAdmin(r).Username); err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": node.ID})
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id, ok := idValue(w, r)
	if !ok {
		return
	}
	var input struct {
		Name     *string        `json:"name"`
		Server   *string        `json:"server"`
		Port     *int           `json:"port"`
		Protocol *string        `json:"protocol"`
		Weight   *float64       `json:"weight"`
		Remark   *string        `json:"remark"`
		Enabled  *bool          `json:"enabled"`
		Maintain *bool          `json:"maintain"`
		Params   map[string]any `json:"params"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	err := s.svc.UpdateNode(r.Context(), id, currentAdmin(r).Username, func(n *db.Node) error {
		if n.Source == db.SourceSubscription && (input.Server != nil || input.Port != nil || input.Protocol != nil || input.Params != nil) {
			return errors.New("订阅节点的连接参数由订阅源提供")
		}
		if input.Name != nil {
			n.Name = *input.Name
		}
		if input.Server != nil {
			n.Server = *input.Server
		}
		if input.Port != nil {
			n.Port = *input.Port
		}
		if input.Weight != nil {
			n.Weight = *input.Weight
		}
		if input.Remark != nil {
			n.Remark = *input.Remark
		}
		if input.Enabled != nil {
			n.Enabled = *input.Enabled
		}
		if input.Maintain != nil {
			n.Maintain = *input.Maintain
		}
		protocolChange := input.Protocol != nil && *input.Protocol != n.Protocol
		if input.Protocol != nil {
			n.Protocol = *input.Protocol
		}
		if input.Params != nil || protocolChange {
			params := map[string]any{}
			if !protocolChange {
				existing, err := db.NodeParams(n)
				if err != nil {
					// A replacement can also repair a legacy invalid node.
					existing = nil
				}
				for k, v := range existing {
					params[k] = v
				}
			}
			for k, v := range input.Params {
				if v == nil {
					delete(params, k)
				} else {
					params[k] = v
				}
			}
			raw, err := json.Marshal(params)
			if err != nil {
				return err
			}
			n.ParamsJSON = string(raw)
		}
		return nil
	})
	if err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id, ok := idValue(w, r)
	if !ok {
		return
	}
	if err := s.svc.DeleteNode(r.Context(), id, currentAdmin(r).Username); err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSpeedTest(w http.ResponseWriter, r *http.Request) {
	s.svc.RequestHealthCheck(currentAdmin(r).Username)
	writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
}

func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	ip := strings.TrimSpace(r.URL.Query().Get("ip"))
	if ip != "" {
		addr, err := netip.ParseAddr(ip)
		if err != nil || addr.Zone() != "" {
			writeErr(w, http.StatusBadRequest, "源 IP 无效")
			return
		}
		ip = addr.Unmap().String()
	}
	node := r.URL.Query().Get("node_id")
	type connRow struct {
		app.Connection
		Duration string `json:"duration"`
	}
	out := make([]connRow, 0)
	for _, c := range s.svc.Metrics().Connections {
		if (ip == "" || ip == c.SourceIP) && (node == "" || node == c.Node) {
			out = append(out, connRow{c, formatDuration(time.Since(c.Start))})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAdminSwitch(w http.ResponseWriter, r *http.Request) {
	ip, err := netip.ParseAddr(r.PathValue("ip"))
	if err != nil || ip.Zone() != "" {
		writeErr(w, http.StatusBadRequest, "源 IP 无效")
		return
	}
	var input struct {
		NodeID int64 `json:"nodeId"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.NodeID < 0 {
		writeErr(w, http.StatusBadRequest, "节点 ID 无效")
		return
	}
	node, err := s.svc.AdminSwitchEmployee(ip.Unmap(), input.NodeID, currentAdmin(r).Username)
	if err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": nodePublic(node, true)})
}

func (s *Server) handleGetRules(w http.ResponseWriter, r *http.Request) {
	rule, err := s.svc.Store().GetRule()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "规则暂时不可用")
		return
	}
	if rule == nil {
		writeJSON(w, http.StatusOK, map[string]any{"content": "", "updatedBy": "", "updatedAt": nil})
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleSaveRules(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Content *string `json:"content"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Content == nil || len(*input.Content) > 256<<10 {
		writeErr(w, http.StatusBadRequest, "规则文本缺失或过长")
		return
	}
	if err := s.svc.SaveRule(r.Context(), *input.Content, currentAdmin(r).Username); err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Settings())
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	if !readJSON(w, r, &data) {
		return
	}
	if len(data) == 0 || data[0] != '{' {
		writeErr(w, http.StatusBadRequest, "系统设置必须是 JSON 对象")
		return
	}
	err := s.svc.UpdateSettings(r.Context(), currentAdmin(r).Username, func(settings *app.Settings) error {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(settings); err != nil {
			return errors.New("设置字段的名称或类型不正确")
		}
		return nil
	})
	if err != nil {
		appError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	page = min(max(1, page), 1_000_000)
	logs, total, err := s.svc.Store().ListAuditLogs(q.Get("level"), q.Get("actor"), q.Get("keyword"), pageSize, (page-1)*pageSize)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "日志暂时不可用")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs, "total": total, "page": page, "retentionDays": s.svc.LogRetentionDays()})
}

func (s *Server) handleListAdmins(w http.ResponseWriter, r *http.Request) {
	admins, err := s.svc.Store().ListAdmins()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "管理员账号暂时不可用")
		return
	}
	out := make([]map[string]any, 0, len(admins))
	for _, a := range admins {
		row := adminView(a)
		row["enabled"] = a.Enabled
		row["self"] = currentAdmin(r).ID == a.ID
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var input struct{ Username, Password string }
	if !readJSON(w, r, &input) {
		return
	}
	if !adminauth.ValidUsername(input.Username) {
		writeErr(w, http.StatusBadRequest, "账号名长度无效或含空白字符")
		return
	}
	hash, err := adminauth.Hash(input.Password)
	if err != nil {
		appError(w, err)
		return
	}
	err = s.svc.Store().Transaction(r.Context(), func(tx *db.Store) error {
		if _, err := tx.GetAdminByUsername(input.Username); err == nil {
			return errors.New("用户名已存在")
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return tx.CreateAdmin(&db.Admin{Username: input.Username, PasswordHash: hash, Role: "admin", Enabled: true})
	})
	if err != nil {
		appError(w, err)
		return
	}
	s.svc.Audit().Info(currentAdmin(r).Username, "admin_create", "新增管理员 "+input.Username)
	writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (s *Server) handleUpdateAdmin(w http.ResponseWriter, r *http.Request) {
	id, ok := idValue(w, r)
	if !ok {
		return
	}
	var input struct {
		Password *string `json:"password"`
		Enabled  *bool   `json:"enabled"`
		Role     *string `json:"role"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Role != nil && *input.Role != "admin" {
		writeErr(w, http.StatusBadRequest, "未知的管理员角色")
		return
	}
	if input.Password == nil && input.Enabled == nil {
		writeErr(w, http.StatusBadRequest, "没有账号变更")
		return
	}
	var hashed *string
	if input.Password != nil {
		hash, err := adminauth.Hash(*input.Password)
		if err != nil {
			appError(w, err)
			return
		}
		hashed = &hash
	}
	if err := s.svc.Store().ChangeAdmin(r.Context(), id, hashed, input.Enabled, false); err != nil {
		appError(w, err)
		return
	}
	s.sessions.revokeAdmin(id)
	s.svc.Audit().Info(currentAdmin(r).Username, "admin_update", fmt.Sprintf("更新管理员 #%d", id))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteAdmin(w http.ResponseWriter, r *http.Request) {
	id, ok := idValue(w, r)
	if !ok {
		return
	}
	admin := currentAdmin(r)
	if admin.ID == id {
		writeErr(w, http.StatusBadRequest, "不能删除当前账号")
		return
	}
	if err := s.svc.Store().ChangeAdmin(r.Context(), id, nil, nil, true); err != nil {
		appError(w, err)
		return
	}
	s.sessions.revokeAdmin(id)
	s.svc.Audit().Info(admin.Username, "admin_delete", fmt.Sprintf("删除管理员 #%d", id))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
