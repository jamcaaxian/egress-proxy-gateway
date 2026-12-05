// Package app coordinates persistent configuration, routing, probes and administration.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/adminauth"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/audit"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/balancer"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/kernel"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/netpolicy"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/rules"
	C "github.com/metacubex/mihomo/constant"
)

var (
	ErrNoNode        = errors.New("当前没有可用节点")
	ErrCooldown      = errors.New("切换过于频繁，请稍后再试")
	ErrNoAlternative = errors.New("没有其他可用节点")
	ErrNotFound      = errors.New("记录不存在")
	ErrHealthRunning = errors.New("一轮健康检查正在进行")
)

type Service struct {
	cfg      *config.Config
	store    *db.Store
	kernel   *kernel.Kernel
	audit    *audit.Logger
	outbound *netpolicy.Policy

	mu          sync.Mutex // Serializes configuration commits with assignment and routing.
	state       *routingState
	employees   map[netip.Addr]*db.Session
	touched     map[string]time.Time
	lastSwitch  map[netip.Addr]time.Time
	reserved    map[int64]int
	healthWake  chan struct{}
	exitWake    chan struct{}
	subWake     chan struct{}
	healthRun   chan struct{}
	healthRound atomic.Uint64
	importMu    sync.Mutex
	metrics     atomic.Pointer[Metrics]

	cancel   context.CancelFunc
	wg       sync.WaitGroup
	stopOnce sync.Once
}

type routingState struct {
	settings   Settings
	nodes      []*db.Node
	byID       map[int64]*db.Node
	byName     map[string]*db.Node
	online     []*db.Node
	onlineUDP  []*db.Node
	adapters   map[int64]C.Proxy
	rules      []C.Rule
	ruleText   string
	ruleError  error
	nodeErrors map[int64]string
}

func New(cfg *config.Config) (*Service, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	store, err := db.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	svc, err := newService(cfg, store)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	return svc, nil
}

func newService(cfg *config.Config, store *db.Store) (*Service, error) {
	destinations, err := netpolicy.New(cfg.Proxy.DirectCIDRs)
	if err != nil {
		return nil, err
	}
	upstream, err := netpolicy.New(cfg.Outbound.PrivateCIDRs)
	if err != nil {
		return nil, err
	}
	s := &Service{
		cfg: cfg, store: store, audit: audit.New(store), outbound: upstream,
		lastSwitch: make(map[netip.Addr]time.Time), touched: make(map[string]time.Time),
		healthRun: make(chan struct{}, 1), healthWake: make(chan struct{}, 1), exitWake: make(chan struct{}, 1), subWake: make(chan struct{}, 1),
	}
	settings, err := loadSettings(store, cfg)
	if err != nil {
		return nil, err
	}
	if err := s.seedAdmin(); err != nil {
		return nil, err
	}
	s.kernel = kernel.New(cfg.Proxy, destinations, upstream, cfg.Log.Level, s.route)
	state, err := s.prepareState(store, settings, nil)
	if err != nil {
		return nil, err
	}
	if state.ruleError != nil {
		s.audit.Warn("system", "rules_load", "旧版规则无效，代理拒绝流量直到管理员修正规则")
	}
	for _, detail := range state.nodeErrors {
		s.audit.Warn("system", "node_load", detail)
	}
	employees, err := store.ListSessions()
	if err != nil {
		return nil, err
	}
	s.state = state
	s.employees = mapEmployees(employees)
	s.reserved = assignmentCounts(s.employees)
	return s, nil
}

func (s *Service) Store() *db.Store       { return s.store }
func (s *Service) Kernel() *kernel.Kernel { return s.kernel }
func (s *Service) Audit() *audit.Logger   { return s.audit }
func (s *Service) GatewayIP() string      { return s.cfg.AdvertisedProxyHost() }
func (s *Service) ProxyPort() int         { return s.cfg.Proxy.Port }
func (s *Service) AdminTTL() time.Duration {
	return time.Duration(s.cfg.Session.AdminExpireHours) * time.Hour
}
func (s *Service) LogRetentionDays() int { return s.Settings().LogRetentionDays }
func (s *Service) AllowsAdmin(ip netip.Addr) bool {
	return config.InPrefixes(ip, s.cfg.Server.AdminCIDRs)
}
func (s *Service) AllowsEmployee(ip netip.Addr) bool {
	// A local operator can use the setup page before opening the client network.
	return ip.IsLoopback() || s.kernel.Accepts(ip)
}
func (s *Service) TrustsProxy(ip netip.Addr) bool {
	return config.InPrefixes(ip, s.cfg.Server.TrustedProxyCIDRs)
}
func (s *Service) AllowsHTTPProbes() bool { return s.cfg.Outbound.AllowHTTP }

// NodeStates returns the published node and configuration state together.
func (s *Service) NodeStates() ([]*db.Node, map[int64]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.nodes, s.state.nodeErrors
}

func (s *Service) seedAdmin() error {
	admins, err := s.store.ListAdmins()
	if err != nil {
		return err
	}
	if len(admins) == 0 {
		if err := recoverAdmin(s.store, s.cfg.Admin); err != nil {
			return fmt.Errorf("首次启动需要设置 EGRESS_GATEWAY_ADMIN_PASSWORD: %w", err)
		}
		return nil
	}
	strong := 0
	var legacy []*db.Admin
	for _, admin := range admins {
		if !admin.Enabled || admin.Role != "admin" {
			continue
		}
		if adminauth.LegacyDefault(admin.PasswordHash) {
			legacy = append(legacy, admin)
		} else {
			strong++
		}
	}
	if strong == 0 {
		if len(legacy) != 0 && s.cfg.Admin.InitialPassword != "" {
			for _, account := range legacy {
				if account.Username == s.cfg.Admin.InitialUsername {
					if err := recoverAdmin(s.store, s.cfg.Admin); err != nil {
						return err
					}
					strong++
					break
				}
			}
		}
		if strong == 0 {
			return errors.New("没有安全且启用的管理员，请使用 -reset-admin 恢复")
		}
	}
	for _, account := range legacy {
		current, err := s.store.GetAdmin(account.ID)
		if err != nil {
			return err
		}
		if current.AuthVersion == account.AuthVersion {
			disabled := false
			if err := s.store.ChangeAdmin(context.Background(), account.ID, nil, &disabled, false); err != nil {
				return err
			}
			s.audit.Warn("system", "admin_legacy_disabled", "已停用仍使用旧版默认口令的管理员 "+account.Username)
		}
	}
	return nil
}

func RecoverAdmin(cfg *config.Config) error {
	store, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := recoverAdmin(store, cfg.Admin); err != nil {
		return err
	}
	return store.AddAuditLog("warn", "local", "admin_recover", "本机恢复管理员 "+cfg.Admin.InitialUsername, "success")
}

func recoverAdmin(store *db.Store, setup config.AdminConfig) error {
	if !adminauth.ValidUsername(setup.InitialUsername) {
		return errors.New("管理员用户名必须为 1 到 64 字节且不含空白或控制字符")
	}
	hash, err := adminauth.Hash(setup.InitialPassword)
	if err != nil {
		return err
	}
	return store.RecoverAdmin(setup.InitialUsername, hash)
}

func (s *Service) Start() error {
	if err := s.kernel.Start(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Go(func() { s.runHealth(ctx) })
	s.wg.Go(func() { s.runExitProbes(ctx) })
	s.wg.Go(func() { s.runSubscriptions(ctx) })
	s.wg.Go(func() { s.runMaintenance(ctx) })
	s.audit.Info("system", "service_start", fmt.Sprintf("网关开始监听代理端口 %d", s.cfg.Proxy.Port))
	return nil
}

func (s *Service) Stop() {
	s.stopOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		s.kernel.Stop()
		s.wg.Wait()
		s.mu.Lock()
		if err := s.flushTouches(); err != nil {
			log.Printf("保存员工活跃时间失败: %v", err)
		}
		s.mu.Unlock()
		_ = s.store.Close()
	})
}

func (s *Service) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kernel.Started() && s.state.ruleError == nil
}

func (s *Service) prepareState(tx *db.Store, settings Settings, prev *routingState) (*routingState, error) {
	nodes, err := tx.ListNodes("")
	if err != nil {
		return nil, err
	}
	next := &routingState{
		settings: settings, nodes: nodes, byID: make(map[int64]*db.Node, len(nodes)),
		byName: make(map[string]*db.Node, len(nodes)), adapters: make(map[int64]C.Proxy, len(nodes)),
		nodeErrors: make(map[int64]string),
	}
	targets := map[string]bool{"DIRECT": true, "REJECT": true, "GLOBAL": true}
	for _, node := range nodes {
		next.byID[node.ID], next.byName[node.Name] = node, node
		targets[node.Name] = true
		if !node.Enabled || node.Maintain {
			continue
		}
		if prev != nil && sameDefinition(node, prev.byID[node.ID]) {
			if cached := prev.adapters[node.ID]; cached != nil {
				next.adapters[node.ID] = cached
				continue
			}
			if detail := prev.nodeErrors[node.ID]; detail != "" {
				next.nodeErrors[node.ID] = detail
				continue
			}
		}
		proxy, err := s.kernel.CompileNode(node)
		if err != nil {
			if prev != nil {
				return nil, err
			}
			next.nodeErrors[node.ID] = err.Error()
			continue
		}
		next.adapters[node.ID] = proxy
	}
	for _, node := range balancer.EligiblePool(next.nodes) {
		if proxy := next.adapters[node.ID]; proxy != nil {
			next.online = append(next.online, node)
			if proxy.SupportUDP() {
				next.onlineUDP = append(next.onlineUDP, node)
			}
		}
	}
	adminRule, err := tx.GetRule()
	if err != nil {
		return nil, err
	}
	if adminRule != nil {
		next.ruleText = adminRule.Content
	}
	if prev != nil && next.ruleText == prev.ruleText && sameNames(next.byName, prev.byName) {
		next.rules, next.ruleError = prev.rules, prev.ruleError
		return next, nil
	}
	next.rules, next.ruleError = rules.Compile(next.ruleText, targets)
	if next.ruleError != nil && prev != nil && (prev.ruleError == nil || next.ruleText != prev.ruleText) {
		return nil, next.ruleError
	}
	return next, nil
}

func sameNames(a, b map[string]*db.Node) bool {
	if len(a) != len(b) {
		return false
	}
	for name := range a {
		if b[name] == nil {
			return false
		}
	}
	return true
}

func sameEndpoint(a, b *db.Node) bool {
	return a != nil && b != nil && a.Protocol == b.Protocol &&
		a.Server == b.Server && a.Port == b.Port && a.ParamsJSON == b.ParamsJSON
}

func sameDefinition(a, b *db.Node) bool {
	return sameEndpoint(a, b) && a.Name == b.Name
}

// apply commits the data and its validated route table as one operation.
// Requests issued before publication keep their already-selected adapter.
func (s *Service) apply(ctx context.Context, settings *Settings, change func(*db.Store) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyLocked(ctx, settings, change)
}

func (s *Service) applyLocked(ctx context.Context, settings *Settings, change func(*db.Store) error) error {
	current := s.state
	nextSettings := current.settings
	if settings != nil {
		nextSettings = *settings
	}
	var next *routingState
	var nextEmployees map[netip.Addr]*db.Session
	err := s.store.Transaction(ctx, func(tx *db.Store) error {
		if err := change(tx); err != nil {
			return err
		}
		var err error
		next, err = s.prepareState(tx, nextSettings, current)
		if err != nil {
			return err
		}
		nextEmployees, err = s.reconcile(tx, next)
		return err
	})
	if err != nil {
		return err
	}
	s.state, s.employees = next, nextEmployees
	s.reserved = assignmentCounts(nextEmployees)
	return nil
}

func mapEmployees(records []*db.Session) map[netip.Addr]*db.Session {
	out := make(map[netip.Addr]*db.Session, len(records))
	for _, session := range records {
		if ip := config.RemoteIP(session.ClientIP); ip.IsValid() {
			if other := out[ip]; other == nil || other.LastSeenAt.Before(session.LastSeenAt) {
				out[ip] = session
			}
		}
	}
	return out
}

func signal(target chan struct{}) {
	select {
	case target <- struct{}{}:
	default:
	}
}

func NodeEnabled(n *db.Node) bool { return n.Enabled && !n.Maintain }

// normalizeNode validates identity fields before an edit is written.
func normalizeNode(node *db.Node) error {
	node.Name = strings.TrimSpace(node.Name)
	node.Server = strings.TrimSpace(node.Server)
	node.Protocol = strings.ToLower(strings.TrimSpace(node.Protocol))
	switch node.Protocol {
	case "shadowsocks":
		node.Protocol = "ss"
	case "hy2":
		node.Protocol = "hysteria2"
	case "socks":
		node.Protocol = "socks5"
	}
	if node.Name == "" || len(node.Name) > 256 || strings.ContainsAny(node.Name, ",\r\n") || db.ReservedNodeName(node.Name) {
		return errors.New("节点名称为空、过长、含分隔符或与内置策略重名")
	}
	if !config.ValidHost(node.Server) || node.Port < 1 || node.Port > 65535 {
		return errors.New("节点服务器名或端口无效")
	}
	if !(node.Weight > 0 && node.Weight <= 100) {
		return errors.New("节点权重必须大于 0 且不超过 100")
	}
	return nil
}
