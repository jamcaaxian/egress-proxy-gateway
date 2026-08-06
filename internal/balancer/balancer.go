// Package balancer 实现智能分配引擎（PRD §4.4）：
//
//	score_i = α·weight_i − β·(lat_i / lat_max) − γ·(conn_i / conn_avg)
//
// 候选池 = 启用 & 非维护 & 在线；选最高分节点；手动切换时避开当前节点
// （仅当当前节点是唯一可用时才保留）。
package balancer

import (
	"math"
	"sync"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// Options 评分权重
type Options struct {
	Alpha float64
	Beta  float64
	Gamma float64
}

// DefaultOptions 默认权重（对应 config.yaml 默认值）
func DefaultOptions() Options {
	return Options{Alpha: 0.40, Beta: 0.35, Gamma: 0.25}
}

// Score 计算单个节点得分。pool 为候选池，connCount 为各节点当前连接数。
// 纯函数，便于单测。
func Score(n *db.Node, connCount map[int64]int, pool []*db.Node, opts Options) float64 {
	latMax := 1.0
	for _, p := range pool {
		if l := float64(p.LatencyMS); l > latMax {
			latMax = l
		}
	}
	connAvg := 1.0
	if len(pool) > 0 {
		total := 0
		for _, p := range pool {
			total += connCount[p.ID]
		}
		if avg := float64(total) / float64(len(pool)); avg > 0 {
			connAvg = avg
		}
	}
	latNorm := 0.0
	if latMax > 0 {
		latNorm = float64(n.LatencyMS) / latMax
	}
	connNorm := float64(connCount[n.ID]) / connAvg

	w := n.Weight
	if w <= 0 {
		w = 1.0
	}
	return opts.Alpha*w - opts.Beta*latNorm - opts.Gamma*connNorm
}

// Assigner 分配器：评分选优 + 手动切换避让 + 切换冷却
type Assigner struct {
	opts       Options
	cooldown   time.Duration
	mu         sync.Mutex
	lastSwitch map[string]time.Time
}

// New 创建分配器
func New(opts Options, cooldown time.Duration) *Assigner {
	return &Assigner{
		opts:       opts,
		cooldown:   cooldown,
		lastSwitch: make(map[string]time.Time),
	}
}

// SetOptions 更新权重
func (a *Assigner) SetOptions(opts Options) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.opts = opts
}

// Options 返回当前权重
func (a *Assigner) Options() Options {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.opts
}

// EligiblePool 过滤候选池：启用 & 非维护 & 在线
func EligiblePool(nodes []*db.Node) []*db.Node {
	var out []*db.Node
	for _, n := range nodes {
		if n.Enabled && !n.Maintain && n.Status == db.NodeOnline {
			out = append(out, n)
		}
	}
	return out
}

// PickBest 在候选池中选最高分节点；excludeID 非 0 时尽量避开该节点
// （仅当池中只有 excludeID 一个可用节点时才返回它）。
func PickBest(pool []*db.Node, connCount map[int64]int, excludeID int64, opts Options) *db.Node {
	if len(pool) == 0 {
		return nil
	}
	others := make([]*db.Node, 0, len(pool))
	for _, n := range pool {
		if n.ID != excludeID {
			others = append(others, n)
		}
	}
	target := pool
	if len(others) > 0 {
		target = others
	}
	var best *db.Node
	bestScore := math.Inf(-1)
	for _, n := range target {
		s := Score(n, connCount, pool, opts)
		if s > bestScore {
			bestScore = s
			best = n
		}
	}
	return best
}

// CanSwitch 判断某源 IP 是否处于冷却期
func (a *Assigner) CanSwitch(clientIP string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.lastSwitch[clientIP]
	if !ok {
		return true
	}
	return now.Sub(t) >= a.cooldown
}

// RecordSwitch 记录切换时间
func (a *Assigner) RecordSwitch(clientIP string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastSwitch[clientIP] = now
}
