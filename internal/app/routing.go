package app

import (
	"context"
	"net/netip"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/balancer"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/kernel"
	C "github.com/metacubex/mihomo/constant"
)

func (s *Service) route(ctx context.Context, meta *C.Metadata, trustedDirect bool) (C.Proxy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state
	if current.ruleError != nil {
		return kernel.Reject(), nil
	}
	if trustedDirect {
		return kernel.Direct(), nil
	}
	match := C.RuleMatchHelper{ResolveIP: func() {}, FindProcess: func() {}, CheckPassRule: func(string) bool { return false }}
	for _, rule := range current.rules {
		if matched, name := rule.Match(meta, match); matched {
			switch name {
			case "DIRECT":
				return kernel.Direct(), nil
			case "REJECT":
				return kernel.Reject(), nil
			case "GLOBAL":
				if n := current.pick(s.loads(current, s.reserved), 0, meta.NetWork == C.UDP); n != nil {
					return current.adapters[n.ID], nil
				}
				return kernel.Reject(), nil
			default:
				if n := current.byName[name]; current.available(n) {
					return current.adapters[n.ID], nil
				}
				return kernel.Reject(), nil
			}
		}
	}
	if !meta.SrcIP.IsValid() {
		return kernel.Reject(), nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	node, err := s.assign(meta.SrcIP, 0, false, false)
	if err == ErrNoNode {
		if current.settings.Fallback == "DIRECT" {
			return kernel.Direct(), nil
		}
		return kernel.Reject(), nil
	}
	if err != nil {
		return nil, err
	}
	proxy := current.adapters[node.ID]
	if meta.NetWork == C.UDP && !proxy.SupportUDP() {
		if alternate := current.pick(s.loads(current, s.reserved), 0, true); alternate != nil {
			proxy = current.adapters[alternate.ID]
		} else {
			proxy = kernel.Reject()
		}
	}
	return proxy, nil
}

func (state *routingState) available(node *db.Node) bool {
	return node != nil && node.Enabled && !node.Maintain && node.Status == db.NodeOnline && state.adapters[node.ID] != nil
}

func (state *routingState) pool(udp bool) []*db.Node {
	if udp {
		return state.onlineUDP
	}
	return state.online
}

func (state *routingState) pick(load map[int64]int, exclude int64, udp bool) *db.Node {
	opts := balancer.Options{Alpha: state.settings.Alpha, Beta: state.settings.Beta, Gamma: state.settings.Gamma}
	return balancer.PickBest(state.pool(udp), load, exclude, opts)
}

func assignmentCounts(employees map[netip.Addr]*db.Session) map[int64]int {
	counts := make(map[int64]int)
	for _, employee := range employees {
		counts[employee.NodeID]++
	}
	return counts
}

func (s *Service) loads(state *routingState, reservations map[int64]int) map[int64]int {
	load := make(map[int64]int, len(state.nodes))
	if stats := s.metrics.Load(); stats != nil {
		for name, count := range stats.Counts {
			if node := state.byName[name]; node != nil {
				load[node.ID] = count
			}
		}
	}
	for id, count := range reservations {
		load[id] += count
	}
	return load
}

func (s *Service) CurrentEmployee(ip netip.Addr) *db.Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	if session := s.employees[ip]; session != nil && s.state.available(s.state.byID[session.NodeID]) {
		return s.state.byID[session.NodeID]
	}
	return nil
}

func (s *Service) SessionCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.employees)
}

func (s *Service) EnsureEmployee(clientIP string) (*db.Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.assign(config.RemoteIP(clientIP), 0, false, false)
}

func (s *Service) SwitchEmployee(ip netip.Addr) (*db.Node, error) {
	s.mu.Lock()
	cooldown := time.Duration(s.state.settings.SwitchCooldownSeconds) * time.Second
	if time.Since(s.lastSwitch[ip]) < cooldown {
		s.mu.Unlock()
		return nil, ErrCooldown
	}
	node, err := s.assign(ip, 0, true, true)
	if err == nil {
		s.lastSwitch[ip] = time.Now()
	}
	s.mu.Unlock()
	if err == nil {
		s.audit.Info(ip.String(), "employee_switch", "员工切换节点 → "+node.Name)
	}
	return node, err
}

func (s *Service) AdminSwitchEmployee(ip netip.Addr, nodeID int64, actor string) (*db.Node, error) {
	s.mu.Lock()
	node, err := s.assign(ip, nodeID, true, true)
	s.mu.Unlock()
	if err == nil {
		s.audit.Info(actor, "admin_switch", "员工 "+ip.String()+" 已切换至 "+node.Name)
	}
	return node, err
}

// assign is called with mu held. It reserves load immediately and persists
// a newly allocated route before any traffic can use it.
func (s *Service) assign(ip netip.Addr, requested int64, force, countSwitch bool) (*db.Node, error) {
	if !ip.IsValid() {
		return nil, ErrNotFound
	}
	ip = ip.WithZone("").Unmap()
	current := s.employees[ip]
	var exclude int64
	if current != nil {
		exclude = current.NodeID
		if !force {
			if node := s.state.byID[exclude]; s.state.available(node) {
				s.touched[current.ClientIP] = time.Now()
				return node, nil
			}
		}
	}
	var next *db.Node
	if requested != 0 {
		next = s.state.byID[requested]
		if !s.state.available(next) {
			return nil, ErrNoNode
		}
	} else {
		next = s.state.pick(s.loads(s.state, s.reserved), exclude, false)
		if next == nil {
			return nil, ErrNoNode
		}
	}
	if next.ID == exclude {
		return nil, ErrNoAlternative
	}
	key := ip.String()
	if current != nil {
		key = current.ClientIP // preserves pre-upgrade addresses until they are cleaned up.
	}
	if err := s.store.UpsertSession(key, next.ID, countSwitch); err != nil {
		return nil, err
	}
	if current != nil {
		s.reserved[current.NodeID]--
	}
	s.reserved[next.ID]++
	now := time.Now()
	s.employees[ip] = &db.Session{ClientIP: key, NodeID: next.ID, AssignedAt: now, LastSeenAt: now}
	delete(s.touched, key)
	return next, nil
}

func (s *Service) reconcile(tx *db.Store, next *routingState) (map[netip.Addr]*db.Session, error) {
	rows, err := tx.ListSessions()
	if err != nil {
		return nil, err
	}
	employees := mapEmployees(rows)
	for ip, employee := range s.employees {
		// A removed node's database trigger removed its old row. Use the
		// previous assignment to migrate it in the same transaction.
		if employees[ip] == nil && next.byID[employee.NodeID] == nil {
			employees[ip] = employee
		}
	}
	pool := next.pool(false)
	load := s.loads(next, assignmentCounts(employees))
	options := balancer.Options{Alpha: next.settings.Alpha, Beta: next.settings.Beta, Gamma: next.settings.Gamma}
	for ip, employee := range employees {
		if next.available(next.byID[employee.NodeID]) {
			continue
		}
		best := balancer.PickBest(pool, load, employee.NodeID, options)
		if best == nil {
			if next.byID[employee.NodeID] == nil {
				delete(employees, ip)
			}
			continue
		}
		if err := tx.UpsertSession(employee.ClientIP, best.ID, true); err != nil {
			return nil, err
		}
		moved := *employee
		moved.NodeID, moved.AssignedAt, moved.LastSeenAt = best.ID, time.Now(), time.Now()
		employees[ip] = &moved
		load[best.ID]++
		load[employee.NodeID]--
		if err := tx.AddAuditLog("warn", employee.ClientIP, "auto_migrate", "会话迁移至 "+best.Name, "success"); err != nil {
			return nil, err
		}
	}
	return employees, nil
}

func (s *Service) flushTouches() error {
	if len(s.touched) == 0 {
		return nil
	}
	if err := s.store.TouchSessions(s.touched); err != nil {
		return err
	}
	clear(s.touched)
	return nil
}
