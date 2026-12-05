package app

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/kernel"
	C "github.com/metacubex/mihomo/constant"
)

const healthWorkers = 16

func (s *Service) runHealth(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.healthWake:
			timer.Stop()
		case <-timer.C:
		}
		start := time.Now()
		err := s.RunHealthCheck(ctx)
		if err != nil && !errors.Is(err, ErrHealthRunning) && ctx.Err() == nil {
			s.audit.Warn("system", "health_check", "更新健康状态失败")
		}
		interval := time.Duration(s.Settings().HealthIntervalSeconds) * time.Second
		timer.Reset(max(100*time.Millisecond, interval-time.Since(start)))
	}
}

func (s *Service) RequestHealthCheck(actor string) {
	signal(s.healthWake)
	signal(s.exitWake)
	s.audit.Info(actor, "node_speedtest", "已请求节点测速")
}

type probeTask struct {
	nodeID int64
	proxy  C.Proxy
	target string
}

type probeResult struct {
	task probeTask
	data kernel.ProbeResult
	err  error
}

func (s *Service) probeBatch(ctx context.Context, tasks []probeTask, timeout time.Duration) []probeResult {
	jobs := make(chan probeTask, len(tasks))
	results := make(chan probeResult, len(tasks))
	for _, task := range tasks {
		jobs <- task
	}
	close(jobs)
	var workers sync.WaitGroup
	for range min(healthWorkers, len(tasks)) {
		workers.Go(func() {
			for task := range jobs {
				if ctx.Err() != nil {
					return
				}
				value, err := kernel.Probe(ctx, task.proxy, s.outbound, task.target, timeout, s.cfg.Outbound.AllowHTTP)
				results <- probeResult{task, value, err}
			}
		})
	}
	workers.Wait()
	close(results)
	out := make([]probeResult, 0, len(results))
	for result := range results {
		out = append(out, result)
	}
	return out
}

func (s *Service) RunHealthCheck(ctx context.Context) error {
	select {
	case s.healthRun <- struct{}{}:
		defer func() { <-s.healthRun }()
	default:
		return ErrHealthRunning
	}
	s.mu.Lock()
	state := s.state
	s.mu.Unlock()
	ns := state.settings
	tasks := make([]probeTask, 0, len(state.adapters))
	for id, proxy := range state.adapters {
		tasks = append(tasks, probeTask{id, proxy, ns.HealthURL})
	}
	results := s.probeBatch(ctx, tasks, ns.timeout())
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(results) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.settings.HealthURL != ns.HealthURL || s.state.settings.HealthTimeoutSeconds != ns.HealthTimeoutSeconds {
		return nil
	}
	probeSoon := false
	err := s.applyLocked(ctx, nil, func(tx *db.Store) error {
		for _, result := range results {
			id := result.task.nodeID
			if s.state.adapters[id] != result.task.proxy {
				continue
			}
			current := s.state.byID[id]
			status, latency, failures := current.Status, current.LatencyMS, current.FailCount
			ok := result.err == nil && (ns.HealthURL != "https://www.gstatic.com/generate_204" || result.data.Status == 204)
			if ok {
				status, latency, failures = db.NodeOnline, result.data.LatencyMS, 0
				probeSoon = probeSoon || current.ExitIP == ""
			} else {
				failures++
				if failures >= s.state.settings.FailThreshold {
					status = db.NodeDown
				}
			}
			if err := tx.UpdateNodeHealth(id, status, latency, current.ExitIP, failures); err != nil {
				return err
			}
			if status == db.NodeOnline && current.Status != status {
				if err := tx.AddAuditLog("info", current.Name, "node_recovered", "节点恢复在线", "success"); err != nil {
					return err
				}
			}
			if status == db.NodeDown && current.Status != status {
				if err := tx.AddAuditLog("warn", current.Name, "node_down", fmt.Sprintf("节点连续 %d 次探测失败", failures), "warning"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil && probeSoon {
		signal(s.exitWake)
	}
	return err
}

func (s *Service) runExitProbes(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.exitWake:
		}
		if err := s.refreshExitIPs(ctx); err != nil && ctx.Err() == nil {
			s.audit.Warn("system", "exit_probe", "保存节点出口 IP 失败")
		}
	}
}

func (s *Service) refreshExitIPs(ctx context.Context) error {
	s.mu.Lock()
	state := s.state
	s.mu.Unlock()
	targets := state.settings.ProbeTargets
	if len(targets) == 0 {
		return nil
	}
	round := s.healthRound.Add(1)
	tasks := make([]probeTask, 0, len(state.online))
	for _, node := range state.online {
		index := (round + uint64(node.ID)) % uint64(len(targets))
		tasks = append(tasks, probeTask{node.ID, state.adapters[node.ID], targets[index]})
	}
	results := s.probeBatch(ctx, tasks, state.settings.timeout())
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updates := make(map[int64]string)
	for _, result := range results {
		id := result.task.nodeID
		if result.err == nil && result.data.ExitIP != "" && s.state.adapters[id] == result.task.proxy &&
			s.state.available(s.state.byID[id]) && s.state.byID[id].ExitIP != result.data.ExitIP {
			updates[id] = result.data.ExitIP
		}
	}
	if len(updates) == 0 {
		return nil
	}
	return s.applyLocked(ctx, nil, func(tx *db.Store) error {
		for id, ip := range updates {
			if err := tx.UpdateNodeExitIP(id, ip); err != nil {
				return err
			}
		}
		return nil
	})
}

type ConnectivityResult struct {
	URL    string `json:"url"`
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	MS     int    `json:"ms"`
}

func (s *Service) TestConnectivity(ctx context.Context, ip netip.Addr) ([]ConnectivityResult, error) {
	s.mu.Lock()
	current := s.employees[ip]
	state := s.state
	s.mu.Unlock()
	if current == nil || !state.available(state.byID[current.NodeID]) {
		return nil, ErrNoNode
	}
	// Run the configured destinations concurrently. The employee endpoint
	// separately bounds how often this can be requested.
	results := make([]ConnectivityResult, len(state.settings.TestTargets))
	var probes sync.WaitGroup
	for i, target := range state.settings.TestTargets {
		probes.Go(func() {
			probe, err := kernel.Probe(ctx, state.adapters[current.NodeID], s.outbound, target, state.settings.timeout(), s.cfg.Outbound.AllowHTTP)
			results[i] = ConnectivityResult{target, err == nil, probe.Status, probe.LatencyMS}
		})
	}
	probes.Wait()
	return results, ctx.Err()
}
