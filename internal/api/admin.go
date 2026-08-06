package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/app"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"

	"golang.org/x/crypto/bcrypt"
)

// ============ 登录与会话（FR-ADM-01） ============

type loginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体非法")
		return
	}
	admin, err := s.svc.Store().GetAdminByUsername(req.Username)
	if err != nil || admin == nil || !admin.Enabled {
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(req.Password)) != nil {
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	token := s.sessions.create(admin.ID, 8*time.Hour)
	http.SetCookie(w, &http.Cookie{
		Name:     "gw_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		MaxAge:   8 * 3600,
	})
	s.svc.Audit().Info(admin.Username, "admin_login", "管理员登录")
	writeJSON(w, http.StatusOK, map[string]any{"admin": adminView(admin)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("gw_session"); err == nil {
		s.sessions.revoke(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: "gw_session", Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	admin := s.currentAdmin(r)
	if admin == nil {
		writeErr(w, http.StatusUnauthorized, "未登录")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"admin": adminView(admin)})
}

func adminView(a *db.Admin) map[string]any {
	return map[string]any{"id": a.ID, "username": a.Username, "role": a.Role}
}

// ============ 概览统计（FR-ADM-02） ============

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	store := s.svc.Store()
	nodes, _ := store.ListNodes("")
	nodeCount, onlineCount, downCount, maintainCount := 0, 0, 0, 0
	for _, n := range nodes {
		nodeCount++
		if n.Status == db.NodeOnline && n.Enabled {
			onlineCount++
		}
		if n.Status == db.NodeDown && n.Enabled {
			downCount++
		}
		if n.Maintain {
			maintainCount++
		}
	}
	sess, _ := store.ListSessions()
	snap := s.svc.Kernel().Snapshot()
	up, down := s.svc.Kernel().TrafficTotal()

	writeJSON(w, http.StatusOK, map[string]any{
		"nodeCount":      nodeCount,
		"onlineNodes":    onlineCount,
		"downNodes":      downCount,
		"maintainNodes":  maintainCount,
		"activeSessions": len(sess),
		"connections":    len(snap.Connections),
		"traffic": map[string]any{
			"uploadTotal":   snap.UploadTotal,
			"downloadTotal": snap.DownloadTotal,
			"upRate":        up,
			"downRate":      down,
		},
	})
}

// ============ 订阅管理（FR-ADM-03） ============

func (s *Server) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs, err := s.svc.Store().ListSubscriptions()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询订阅失败")
		return
	}
	out := make([]map[string]any, 0, len(subs))
	for _, sub := range subs {
		nodes, _ := s.svc.Store().ListNodesBySubscription(sub.ID)
		out = append(out, map[string]any{
			"id":                sub.ID,
			"name":              sub.Name,
			"url":               sub.URL,
			"format":            sub.Format,
			"enabled":           sub.Enabled,
			"autoUpdateMinutes": sub.AutoUpdateMinute,
			"lastUpdateAt":      sub.LastUpdateAt,
			"nodeCount":         len(nodes),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name             string `json:"name"`
		URL              string `json:"url"`
		Format           string `json:"format"`
		Enabled          bool   `json:"enabled"`
		AutoUpdateMinute int    `json:"autoUpdateMinutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.URL == "" {
		writeErr(w, http.StatusBadRequest, "参数非法")
		return
	}
	sub := &db.Subscription{
		Name:             req.Name,
		URL:              req.URL,
		Format:           req.Format,
		Enabled:          true,
		AutoUpdateMinute: req.AutoUpdateMinute,
	}
	if sub.Name == "" {
		sub.Name = "订阅-" + strconv.FormatInt(time.Now().Unix(), 10)
	}
	if sub.Format == "" {
		sub.Format = "clash"
	}
	if sub.AutoUpdateMinute == 0 {
		sub.AutoUpdateMinute = 360
	}
	if err := s.svc.Store().CreateSubscription(sub); err != nil {
		writeErr(w, http.StatusInternalServerError, "创建订阅失败")
		return
	}
	s.svc.Audit().Info(s.currentAdmin(r).Username, "subscription_add", "新增订阅 "+sub.Name)
	writeJSON(w, http.StatusOK, map[string]any{"id": sub.ID})
}

func (s *Server) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ID 非法")
		return
	}
	sub, err := s.svc.Store().GetSubscription(id)
	if err != nil || sub == nil {
		writeErr(w, http.StatusNotFound, "订阅不存在")
		return
	}
	var req struct {
		Name             *string `json:"name"`
		URL              *string `json:"url"`
		Enabled          *bool   `json:"enabled"`
		AutoUpdateMinute *int    `json:"autoUpdateMinutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数非法")
		return
	}
	if req.Name != nil {
		sub.Name = *req.Name
	}
	if req.URL != nil {
		sub.URL = *req.URL
	}
	if req.Enabled != nil {
		sub.Enabled = *req.Enabled
	}
	if req.AutoUpdateMinute != nil {
		sub.AutoUpdateMinute = *req.AutoUpdateMinute
	}
	if err := s.svc.Store().UpdateSubscription(sub); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新订阅失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ID 非法")
		return
	}
	// 先迁移该订阅下节点的员工，再删除节点与订阅
	nodes, _ := s.svc.Store().ListNodesBySubscription(id)
	for _, n := range nodes {
		_ = s.svc.Store().DeleteNode(n.ID)
	}
	if err := s.svc.Store().DeleteSubscription(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除订阅失败")
		return
	}
	s.svc.ScheduleRebuild()
	s.svc.Audit().Info(s.currentAdmin(r).Username, "subscription_delete", fmt.Sprintf("删除订阅 #%d", id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUpdateSubscriptionNow(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ID 非法")
		return
	}
	sub, err := s.svc.Store().GetSubscription(id)
	if err != nil || sub == nil {
		writeErr(w, http.StatusNotFound, "订阅不存在")
		return
	}
	added, err := s.svc.ImportSubscription(sub)
	if err != nil {
		s.svc.Audit().Fail(s.currentAdmin(r).Username, "subscription_update", err.Error())
		writeErr(w, http.StatusBadGateway, "更新失败: "+err.Error())
		return
	}
	s.svc.Audit().Info(s.currentAdmin(r).Username, "subscription_update", fmt.Sprintf("订阅 %s 更新完成，新增 %d 节点", sub.Name, added))
	writeJSON(w, http.StatusOK, map[string]any{"added": added})
}

// ============ 节点管理（FR-ADM-04） ============

func (s *Server) handleAdminNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.svc.Store().ListNodes("")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败")
		return
	}
	conns := s.svc.ConnCounts()
	out := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, map[string]any{
			"id":              n.ID,
			"name":            n.Name,
			"server":          n.Server,
			"port":            n.Port,
			"protocol":        n.Protocol,
			"weight":          n.Weight,
			"enabled":         n.Enabled,
			"maintain":        n.Maintain,
			"status":          string(n.Status),
			"latencyMs":       n.LatencyMS,
			"exitIp":          n.ExitIP,
			"failCount":       n.FailCount,
			"source":          string(n.Source),
			"remark":          n.Remark,
			"connectionCount": conns[n.ID],
			"lastCheckAt":     n.LastCheckAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string         `json:"name"`
		Server   string         `json:"server"`
		Port     int            `json:"port"`
		Protocol string         `json:"protocol"`
		Params   map[string]any `json:"params"`
		Weight   float64        `json:"weight"`
		Remark   string         `json:"remark"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Server == "" || req.Port <= 0 {
		writeErr(w, http.StatusBadRequest, "参数非法")
		return
	}
	if req.Protocol == "" {
		req.Protocol = "ss"
	}
	if req.Name == "" {
		req.Name = fmt.Sprintf("%s-%d", req.Server, req.Port)
	}
	params := map[string]any{}
	for k, v := range req.Params {
		params[k] = v
	}
	params["server"] = req.Server
	params["port"] = req.Port
	raw, _ := json.Marshal(params)
	node := &db.Node{
		Name:       req.Name,
		Server:     req.Server,
		Port:       req.Port,
		Protocol:   req.Protocol,
		ParamsJSON: string(raw),
		Weight:     req.Weight,
		Enabled:    true,
		Status:     db.NodeProbing,
		Source:     db.SourceManual,
		Remark:     req.Remark,
	}
	if node.Weight <= 0 {
		node.Weight = 1.0
	}
	if err := s.svc.AddNode(node); err != nil {
		writeErr(w, http.StatusInternalServerError, "添加节点失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": node.ID})
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ID 非法")
		return
	}
	node, err := s.svc.Store().GetNode(id)
	if err != nil || node == nil {
		writeErr(w, http.StatusNotFound, "节点不存在")
		return
	}
	var req struct {
		Name     *string         `json:"name"`
		Weight   *float64        `json:"weight"`
		Remark   *string         `json:"remark"`
		Enabled  *bool           `json:"enabled"`
		Maintain *bool           `json:"maintain"`
		Params   *map[string]any `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数非法")
		return
	}
	if req.Name != nil {
		node.Name = *req.Name
	}
	if req.Weight != nil {
		node.Weight = *req.Weight
	}
	if req.Remark != nil {
		node.Remark = *req.Remark
	}
	if req.Enabled != nil {
		node.Enabled = *req.Enabled
	}
	if req.Maintain != nil {
		node.Maintain = *req.Maintain
	}
	if req.Params != nil {
		params := *req.Params
		params["server"] = node.Server
		params["port"] = node.Port
		raw, _ := json.Marshal(params)
		node.ParamsJSON = string(raw)
	}
	if err := s.svc.UpdateNode(node); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新节点失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ID 非法")
		return
	}
	if err := s.svc.DeleteNode(id); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleSpeedTest 手动触发一轮全节点测速（健康检查 + 延迟/出口 IP 刷新）
func (s *Server) handleSpeedTest(w http.ResponseWriter, r *http.Request) {
	s.svc.RunHealthCheck(r.Context())
	s.svc.Audit().Info(s.currentAdmin(r).Username, "node_speedtest", "手动触发全节点测速")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ============ 连接监控（FR-ADM-05） ============

func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	filterIP := r.URL.Query().Get("ip")
	filterNode := r.URL.Query().Get("node_id")

	snap := s.svc.Kernel().Snapshot()
	// 源 IP → 节点名
	nodeOf := map[string]string{}
	sess, _ := s.svc.Store().ListSessions()
	for _, ss := range sess {
		if n, err := s.svc.Store().GetNode(ss.NodeID); err == nil && n != nil {
			nodeOf[ss.ClientIP] = n.Name
		}
	}

	now := time.Now()
	s.rateMu.Lock()
	defer s.rateMu.Unlock()

	out := make([]map[string]any, 0)
	for _, c := range snap.Connections {
		if filterIP != "" && c.SourceIP != filterIP {
			continue
		}
		nodeName := nodeOf[c.SourceIP]
		if filterNode != "" && nodeName != filterNode {
			continue
		}
		// 速率（相对上次轮询）
		var upRate, downRate int64
		if prev, ok := s.connPrev[c.ID]; ok {
			dt := now.Sub(prev.t).Seconds()
			if dt > 0 {
				upRate = int64(float64(c.Upload-prev.up) / dt)
				downRate = int64(float64(c.Download-prev.down) / dt)
			}
		}
		s.connPrev[c.ID] = connPoint{t: now, up: c.Upload, down: c.Download}
		out = append(out, map[string]any{
			"id":          c.ID,
			"sourceIP":    c.SourceIP,
			"destHost":    c.DestHost,
			"destPort":    c.DestPort,
			"node":        nodeName,
			"duration":    formatDuration(now.Sub(c.Start)),
			"upload":      c.Upload,
			"download":    c.Download,
			"upRate":      upRate,
			"downRate":    downRate,
			"rule":        c.Rule,
			"rulePayload": c.RulePayload,
		})
	}
	// 清理已断开的连接缓存
	if len(s.connPrev) > len(snap.Connections)*2 {
		live := map[string]bool{}
		for _, c := range snap.Connections {
			live[c.ID] = true
		}
		for id := range s.connPrev {
			if !live[id] {
				delete(s.connPrev, id)
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ============ 手动干预（FR-ADM-06） ============

func (s *Server) handleAdminSwitch(w http.ResponseWriter, r *http.Request) {
	ip := r.PathValue("ip")
	var req struct {
		NodeID int64 `json:"nodeId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	node, err := s.svc.AdminSwitchEmployee(ip, req.NodeID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": nodePublic(node, true)})
}

// ============ 规则（FR-ADM-07） ============

func (s *Server) handleGetRules(w http.ResponseWriter, r *http.Request) {
	rule, _ := s.svc.Store().GetRule()
	if rule == nil {
		writeJSON(w, http.StatusOK, map[string]any{"content": "", "updatedBy": "", "updatedAt": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"content":   rule.Content,
		"updatedBy": rule.UpdatedBy,
		"updatedAt": rule.UpdatedAt,
	})
}

func (s *Server) handleSaveRules(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数非法")
		return
	}
	admin := s.currentAdmin(r)
	if err := s.svc.SaveRule(req.Content, admin.Username); err != nil {
		writeErr(w, http.StatusBadRequest, "规则校验失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ============ 系统设置（FR-ADM-08） ============

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Settings())
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var ns app.Settings
	if err := json.NewDecoder(r.Body).Decode(&ns); err != nil {
		writeErr(w, http.StatusBadRequest, "参数非法")
		return
	}
	if err := s.svc.UpdateSettings(&ns); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ============ 日志（FR-ADM-09） ============

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	level := r.URL.Query().Get("level")
	actor := r.URL.Query().Get("actor")
	keyword := r.URL.Query().Get("keyword")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	logs, total, err := s.svc.Store().ListAuditLogs(level, actor, keyword, pageSize, (page-1)*pageSize)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询日志失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs, "total": total, "page": page})
}

// ============ 管理员账号（FR-ADM-10） ============

func (s *Server) handleListAdmins(w http.ResponseWriter, r *http.Request) {
	admins, err := s.svc.Store().ListAdmins()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	out := make([]map[string]any, 0, len(admins))
	for _, a := range admins {
		out = append(out, map[string]any{
			"id": a.ID, "username": a.Username, "role": a.Role, "enabled": a.Enabled,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" || len(req.Password) < 6 {
		writeErr(w, http.StatusBadRequest, "用户名不能为空，密码至少 6 位")
		return
	}
	if _, err := s.svc.Store().GetAdminByUsername(req.Username); err == nil {
		// 已存在
		if a, _ := s.svc.Store().GetAdminByUsername(req.Username); a != nil {
			writeErr(w, http.StatusBadRequest, "用户名已存在")
			return
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "密码处理失败")
		return
	}
	if err := s.svc.Store().CreateAdmin(&db.Admin{
		Username: req.Username, PasswordHash: string(hash), Role: "admin", Enabled: true,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "创建失败")
		return
	}
	s.svc.Audit().Info(s.currentAdmin(r).Username, "admin_create", "新增管理员 "+req.Username)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUpdateAdmin(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ID 非法")
		return
	}
	var req struct {
		Password *string `json:"password"`
		Enabled  *bool   `json:"enabled"`
		Role     *string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数非法")
		return
	}
	if req.Password != nil && *req.Password != "" {
		hash, _ := bcrypt.GenerateFromPassword([]byte(*req.Password), bcrypt.DefaultCost)
		if err := s.svc.Store().UpdateAdminPassword(id, string(hash)); err != nil {
			writeErr(w, http.StatusInternalServerError, "更新失败")
			return
		}
	}
	if req.Enabled != nil {
		if err := s.svc.Store().UpdateAdminEnabled(id, *req.Enabled); err != nil {
			writeErr(w, http.StatusInternalServerError, "更新失败")
			return
		}
	}
	if req.Role != nil {
		if err := s.svc.Store().UpdateAdminRole(id, *req.Role); err != nil {
			writeErr(w, http.StatusInternalServerError, "更新失败")
			return
		}
	}
	s.svc.Audit().Info(s.currentAdmin(r).Username, "admin_update", fmt.Sprintf("更新管理员 #%d", id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteAdmin(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ID 非法")
		return
	}
	me := s.currentAdmin(r)
	if me != nil && me.ID == id {
		writeErr(w, http.StatusBadRequest, "不能删除自己")
		return
	}
	n, _ := s.svc.Store().CountEnabledAdmins()
	if n <= 1 {
		writeErr(w, http.StatusBadRequest, "至少保留一个启用账号")
		return
	}
	if err := s.svc.Store().DeleteAdmin(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.svc.Audit().Info(me.Username, "admin_delete", fmt.Sprintf("删除管理员 #%d", id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
