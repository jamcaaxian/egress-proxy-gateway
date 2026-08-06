package balancer

import (
	"testing"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// TestPickBestBalances 相同延迟节点，连接数维度应选最空闲节点
func TestPickBestBalances(t *testing.T) {
	nodes := []*db.Node{
		{ID: 1, Name: "n1", LatencyMS: 100, Weight: 1.0},
		{ID: 2, Name: "n2", LatencyMS: 100, Weight: 1.0},
		{ID: 3, Name: "n3", LatencyMS: 100, Weight: 1.0},
	}
	// n1 已 10 连接，n2 已 5 连接，n3 已 0 连接 → 应选 n3
	conn := map[int64]int{1: 10, 2: 5, 3: 0}
	best := PickBest(nodes, conn, 0, DefaultOptions())
	if best == nil || best.ID != 3 {
		t.Fatalf("应选最空闲节点 n3(0连接)，实际 %v", best)
	}
	// n3 也加到 5 后，应选 n2/n3 中更空闲的（n2=5, n3=5 平分时连接更少的）
	conn[3] = 5
	best = PickBest(nodes, conn, 0, DefaultOptions())
	if best == nil || (best.ID != 2 && best.ID != 3) {
		t.Fatalf("连接数相同时应在 n2/n3 间选择，实际 %v", best)
	}
	// 权重维度：n1 权重高到足以抵消连接数劣势时应选 n1
	nodes[0].Weight = 10.0
	conn[1] = 20
	best = PickBest(nodes, conn, 0, DefaultOptions())
	if best == nil || best.ID != 1 {
		t.Fatalf("高权重节点应被优先选择，实际 %v", best)
	}
}

// TestPickBestTies 全空池返回 nil
func TestPickBestEmpty(t *testing.T) {
	if got := PickBest(nil, map[int64]int{}, 0, DefaultOptions()); got != nil {
		t.Fatalf("空池应返回 nil")
	}
}
