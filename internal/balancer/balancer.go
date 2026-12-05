// Package balancer 实现智能分配引擎（PRD §4.4）：
//
//	score_i = α·weight_i − β·(lat_i / lat_max) − γ·(conn_i / conn_avg)
//
// 候选池 = 启用 & 非维护 & 在线；选最高分节点；手动切换时避开当前节点
// （仅当当前节点是唯一可用时才保留）。
package balancer

import (
	"math"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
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
	latMax, connAvg := poolStats(pool, connCount)
	return score(n, connCount[n.ID], opts, latMax, connAvg)
}

func poolStats(pool []*db.Node, connCount map[int64]int) (float64, float64) {
	latMax := 1.0
	total := 0
	for _, node := range pool {
		latMax = max(latMax, float64(node.LatencyMS))
		total += connCount[node.ID]
	}
	connAvg := 1.0
	if len(pool) > 0 && total > 0 {
		connAvg = float64(total) / float64(len(pool))
	}
	return latMax, connAvg
}

func score(n *db.Node, connections int, opts Options, latMax, connAvg float64) float64 {
	latNorm := 0.0
	if latMax > 0 {
		latNorm = float64(n.LatencyMS) / latMax
	}
	connNorm := float64(connections) / connAvg

	w := n.Weight
	if w <= 0 {
		w = 1.0
	}
	return opts.Alpha*w - opts.Beta*latNorm - opts.Gamma*connNorm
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
	latMax, connAvg := poolStats(pool, connCount)
	for _, n := range target {
		s := score(n, connCount[n.ID], opts, latMax, connAvg)
		if s > bestScore {
			bestScore = s
			best = n
		}
	}
	return best
}
