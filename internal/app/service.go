// Package app 是控制面编排层：把 config / db / kernel / balancer / session /
// rules / audit 组装为可运行的服务，并承载后台调度（健康检查、订阅更新、
// 会话与日志清理、连接计数刷新）与规则热重载。
package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/audit"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/balancer"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/config"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/kernel"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/rules"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/session"

	"golang.org/x/crypto/bcrypt"
)

// Service 控制面主服务
type Service struct {
	cfg      *config.Config
	store    *db.Store
	kernel   *kernel.Kernel
	balancer *balancer.Assigner
	sessions *session.Manager
	audit    *audit.Logger
	settings *Settings

	gatewayIP  string
	rebuildMu  sync.Mutex
	rebuildDeb *time.Timer

	connMu     sync.RWMutex
	connCounts map[int64]int // nodeID → 当前连接数（每 2s 刷新）

	probeRotate int // 探测目标轮换游标

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New 组装服务（打开数据库、初始化内核与分配器、播种初始管理员）
func New(cfg *config.Config) (*Service, error) {
	// data 目录绝对化，避免受工作目录影响
	if abs, err := filepath.Abs(cfg.DataDir); err == nil {
		cfg.DataDir = abs
	}
	store, err := db.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	svc := &Service{
		cfg:        cfg,
		store:      store,
		kernel:     kernel.New(cfg.Proxy.ControllerAddr, cfg.Proxy.ControllerSecret, cfg.DataDir),
		audit:      audit.New(store),
		sessions:   session.New(store),
		connCounts: make(map[int64]int),
	}
	svc.balancer = balancer.New(balancer.Options{
		Alpha: cfg.Balancer.Alpha,
		Beta:  cfg.Balancer.Beta,
		Gamma: cfg.Balancer.Gamma,
	}, time.Duration(cfg.Balancer.SwitchCooldownSeconds)*time.Second)

	// 系统设置（DB 覆盖默认值）
	svc.settings, err = loadSettings(store, cfg)
	if err != nil {
		store.Close()
		return nil, err
	}
	svc.applySettingsToBalancer()

	if err := svc.seedAdmin(); err != nil {
		store.Close()
		return nil, err
	}
	return svc, nil
}

// Store 暴露存储（供 API 层使用）
func (s *Service) Store() *db.Store { return s.store }

// Kernel 暴露内核
func (s *Service) Kernel() *kernel.Kernel { return s.kernel }

// Sessions 暴露会话管理器
func (s *Service) Sessions() *session.Manager { return s.sessions }

// Audit 暴露审计日志器
func (s *Service) Audit() *audit.Logger { return s.audit }

// Settings 暴露系统设置
func (s *Service) Settings() *Settings { return s.settings }

// GatewayIP 网关自身内网 IP（供前端注入与直连白名单）
func (s *Service) GatewayIP() string { return s.gatewayIP }

// ProxyPort 代理监听端口
func (s *Service) ProxyPort() int { return s.cfg.Proxy.Port }

// seedAdmin 首次启动播种初始管理员
func (s *Service) seedAdmin() error {
	n, err := s.store.CountEnabledAdmins()
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(s.cfg.Admin.InitialPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.store.CreateAdmin(&db.Admin{
		Username:     s.cfg.Admin.InitialUsername,
		PasswordHash: string(hash),
		Role:         "admin",
		Enabled:      true,
	})
}

// Start 启动服务：解析网关 IP → 生成并启动内核 → 启动调度器
func (s *Service) Start() error {
	s.gatewayIP = detectGatewayIP()

	yaml, err := s.buildConfigYAML()
	if err != nil {
		return fmt.Errorf("生成初始配置失败: %w", err)
	}
	if err := s.kernel.Start(yaml); err != nil {
		return err
	}
	s.audit.Info("system", "service_start", fmt.Sprintf("网关启动，代理端口 %d", s.cfg.Proxy.Port))

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go s.runSchedulers(ctx)
	return nil
}

// Stop 停止服务
func (s *Service) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
	// 停止未触发的定时重建；若重建已在执行，等其完成后再关库
	s.rebuildMu.Lock()
	if s.rebuildDeb != nil {
		s.rebuildDeb.Stop()
	}
	s.rebuildMu.Unlock()
	s.kernel.Stop()
	_ = s.store.Close()
}

// runSchedulers 后台调度：连接计数、健康检查、订阅更新、清理
func (s *Service) runSchedulers(ctx context.Context) {
	defer s.wg.Done()

	connTicker := time.NewTicker(2 * time.Second)
	healthTicker := time.NewTicker(s.healthInterval())
	subTicker := time.NewTicker(time.Duration(s.settings.AutoUpdateMinutes) * time.Minute)
	cleanTicker := time.NewTicker(1 * time.Hour)
	defer connTicker.Stop()
	defer healthTicker.Stop()
	defer subTicker.Stop()
	defer cleanTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-connTicker.C:
			s.refreshConnCounts()
		case <-healthTicker.C:
			s.healthCheckOnce(ctx)
		case <-subTicker.C:
			s.autoUpdateSubscriptions()
		case <-cleanTicker.C:
			s.cleanupOnce()
		}
	}
}

// ============ 规则构建与热重载 ============

// buildConfigYAML 从当前 DB 状态生成完整 Clash 配置
func (s *Service) buildConfigYAML() ([]byte, error) {
	nodes, err := s.store.ListEnabledNodes()
	if err != nil {
		return nil, err
	}
	rule, _ := s.store.GetRule()
	adminText := ""
	if rule != nil {
		adminText = rule.Content
	}
	sess, err := s.store.ListSessions()
	if err != nil {
		return nil, err
	}
	sessionRules := make([]rules.SessionRule, 0, len(sess))
	for _, ss := range sess {
		node, err := s.store.GetNode(ss.NodeID)
		if err != nil || node == nil {
			continue
		}
		if !node.Enabled || node.Maintain {
			continue
		}
		sessionRules = append(sessionRules, rules.SessionRule{ClientIP: ss.ClientIP, NodeName: node.Name})
	}
	b := &rules.Builder{
		MixedPort:     s.cfg.Proxy.Port,
		LogLevel:      s.cfg.Log.Level,
		AllowLan:      true,
		Nodes:         nodes,
		AdminRuleText: adminText,
		SessionRules:  sessionRules,
		Fallback:      s.settings.Fallback,
		GatewayIP:     s.gatewayIP,
	}
	return b.Build()
}

// RebuildConfig 立即重建配置并热重载（force=false）
func (s *Service) RebuildConfig() error {
	s.rebuildMu.Lock()
	defer s.rebuildMu.Unlock()
	yaml, err := s.buildConfigYAML()
	if err != nil {
		return err
	}
	return s.kernel.Apply(yaml, false)
}

// ScheduleRebuild 合并短时间内的多次变更，去抖后重建
func (s *Service) ScheduleRebuild() {
	s.rebuildMu.Lock()
	defer s.rebuildMu.Unlock()
	if s.rebuildDeb != nil {
		s.rebuildDeb.Stop()
	}
	s.rebuildDeb = time.AfterFunc(500*time.Millisecond, func() {
		if err := s.RebuildConfig(); err != nil {
			s.audit.Warn("system", "config_reload", "热重载失败: "+err.Error())
		}
	})
}

// ============ 连接计数 ============

// refreshConnCounts 从内核快照 + 会话表计算各节点连接数；
// 同时为新出现的源 IP 自动分配节点（PRD「新员工首次访问网关 → 自动分配」）。
func (s *Service) refreshConnCounts() {
	snap := s.kernel.Snapshot()
	counts := make(map[int64]int)
	seen := make(map[string]bool)
	for _, c := range snap.Connections {
		if c.SourceIP == "" {
			continue
		}
		sess, err := s.store.GetSession(c.SourceIP)
		if err != nil {
			continue
		}
		if sess != nil {
			counts[sess.NodeID]++
			_ = s.sessions.Touch(c.SourceIP)
			continue
		}
		// 新员工：自动分配（去重，同一周期内只处理一次）
		if seen[c.SourceIP] {
			continue
		}
		seen[c.SourceIP] = true
		if node, err := s.assignNew(c.SourceIP, 0, "auto_assign"); err == nil && node != nil {
			counts[node.ID]++
			s.audit.Info(c.SourceIP, "auto_assign", "新员工自动分配 → "+node.Name)
		}
	}
	s.connMu.Lock()
	s.connCounts = counts
	s.connMu.Unlock()
}

// ConnCounts 当前各节点连接数（只读副本）
func (s *Service) ConnCounts() map[int64]int {
	s.connMu.RLock()
	defer s.connMu.RUnlock()
	out := make(map[int64]int, len(s.connCounts))
	for k, v := range s.connCounts {
		out[k] = v
	}
	return out
}

// ============ 员工分配 ============

// EnsureEmployee 确保员工有会话（首次访问时分配）；返回分配的节点
func (s *Service) EnsureEmployee(clientIP string) (*db.Node, error) {
	sess, err := s.store.GetSession(clientIP)
	if err != nil {
		return nil, err
	}
	if sess != nil {
		node, err := s.store.GetNode(sess.NodeID)
		if err != nil || node == nil {
			// 节点已不存在：重新分配
			return s.assignNew(clientIP, 0, "session_node_missing")
		}
		if !node.Enabled || node.Maintain || node.Status != db.NodeOnline {
			return s.assignNew(clientIP, node.ID, "node_unavailable")
		}
		_ = s.sessions.Touch(clientIP)
		return node, nil
	}
	return s.assignNew(clientIP, 0, "new_employee")
}

// SwitchEmployee 员工手动切换：冷却 + 避开当前节点
func (s *Service) SwitchEmployee(clientIP string) (*db.Node, error) {
	if !s.balancer.CanSwitch(clientIP, time.Now()) {
		return nil, fmt.Errorf("切换过于频繁，请稍后再试")
	}
	sess, _ := s.store.GetSession(clientIP)
	var exclude int64
	if sess != nil {
		exclude = sess.NodeID
	}
	node, err := s.assignNew(clientIP, exclude, "manual_switch")
	if err != nil {
		return nil, err
	}
	s.balancer.RecordSwitch(clientIP, time.Now())
	s.audit.Info(clientIP, "employee_switch", "员工手动切换节点 → "+node.Name)
	return node, nil
}

// assignNew 为新/切换员工选节点并落库、热重载
func (s *Service) assignNew(clientIP string, excludeID int64, reason string) (*db.Node, error) {
	pool, err := s.candidatePool()
	if err != nil {
		return nil, err
	}
	opts := s.balancer.Options()
	best := balancer.PickBest(pool, s.ConnCounts(), excludeID, opts)
	if best == nil {
		return nil, fmt.Errorf("当前没有可用节点，请联系管理员")
	}
	if err := s.sessions.Assign(clientIP, best.ID, excludeID != 0); err != nil {
		return nil, err
	}
	if excludeID != 0 {
		s.audit.Info(clientIP, "node_switch", reason+" → "+best.Name)
	}
	s.ScheduleRebuild()
	return best, nil
}

// candidatePool 候选池：启用 & 非维护 & 在线
func (s *Service) candidatePool() ([]*db.Node, error) {
	nodes, err := s.store.ListEnabledNodes()
	if err != nil {
		return nil, err
	}
	return balancer.EligiblePool(nodes), nil
}

// ============ 故障转移 ============

// migrateFromNode 将某节点上的全部会话迁移到其他在线节点
func (s *Service) migrateFromNode(nodeID int64, nodeName, reason string) error {
	sess, err := s.store.ListSessionsByNode(nodeID)
	if err != nil {
		return err
	}
	if len(sess) == 0 {
		return nil
	}
	moved := 0
	for _, ss := range sess {
		pool, err := s.candidatePool()
		if err != nil {
			return err
		}
		best := balancer.PickBest(pool, s.ConnCounts(), nodeID, s.balancer.Options())
		if best == nil {
			break // 无可用节点：保留并告警
		}
		if err := s.sessions.Assign(ss.ClientIP, best.ID, true); err != nil {
			return err
		}
		moved++
		s.audit.Warn(ss.ClientIP, "auto_migrate", fmt.Sprintf("%s：%s → %s", reason, nodeName, best.Name))
	}
	if moved > 0 {
		s.ScheduleRebuild()
	}
	return nil
}
