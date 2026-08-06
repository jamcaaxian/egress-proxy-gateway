package app

import (
	"fmt"
	"testing"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// TestEnsureEmployeeMulti 多源 IP 分配：50 个员工在 5 个节点上均衡分布 + 粘性
func TestEnsureEmployeeMulti(t *testing.T) {
	svc := newTestService(t)

	// 5 个相同延迟/权重的在线节点
	nodeIDs := make([]int64, 0, 5)
	for i := 0; i < 5; i++ {
		n := addNode(t, svc, fmt.Sprintf("node-%d", i), db.NodeOnline)
		// 同延迟保证连接数维度主导
		if err := svc.Store().UpdateNodeHealth(n.ID, db.NodeOnline, 100, "1.2.3.4", 0); err != nil {
			t.Fatal(err)
		}
		nodeIDs = append(nodeIDs, n.ID)
	}

	// 初始化连接数（内核未启动，手动维护模拟连接计数）
	svc.connMu.Lock()
	svc.connCounts = map[int64]int{}
	svc.connMu.Unlock()

	const employees = 50
	assigned := map[string]int64{} // ip -> nodeID

	for i := 0; i < employees; i++ {
		ip := fmt.Sprintf("10.0.0.%d", i+1)
		node, err := svc.EnsureEmployee(ip)
		if err != nil {
			t.Fatalf("员工 %s 分配失败: %v", ip, err)
		}
		assigned[ip] = node.ID
		// 模拟该连接计入节点负载
		svc.connMu.Lock()
		svc.connCounts[node.ID]++
		svc.connMu.Unlock()
	}

	// 1) 全部员工都分配成功且节点有效
	if len(assigned) != employees {
		t.Fatalf("应有 %d 个员工分配，实际 %d", employees, len(assigned))
	}
	valid := map[int64]bool{}
	for _, id := range nodeIDs {
		valid[id] = true
	}
	for ip, id := range assigned {
		if !valid[id] {
			t.Fatalf("员工 %s 分配到无效节点 %d", ip, id)
		}
	}

	// 2) 粘性：同一 IP 再次访问保持同节点
	for i := 0; i < employees; i += 7 {
		ip := fmt.Sprintf("10.0.0.%d", i+1)
		node, err := svc.EnsureEmployee(ip)
		if err != nil {
			t.Fatalf("粘性检查 %s: %v", ip, err)
		}
		if node.ID != assigned[ip] {
			t.Fatalf("粘性失效：%s 应保持 node=%d，实际 %d", ip, assigned[ip], node.ID)
		}
	}

	// 3) 负载均衡：连接数维度应使分布相对均匀（每节点承载 ≤ ceil(50/5)+2）
	dist := map[int64]int{}
	for _, id := range assigned {
		dist[id]++
	}
	t.Logf("分配分布: %v", dist)
	per := employees/len(nodeIDs) + 2
	for _, id := range nodeIDs {
		if dist[id] > per {
			t.Fatalf("节点 %d 承载 %d 超过均匀上限 %d，均衡性不足", id, dist[id], per)
		}
		if dist[id] == 0 {
			t.Fatalf("节点 %d 未被使用，负载失衡", id)
		}
	}
}

// TestEnsureEmployeeNodeDownReassign 节点失效后新员工不分配该节点，存量员工迁移
func TestEnsureEmployeeNodeDownReassign(t *testing.T) {
	svc := newTestService(t)
	nodeA := addNode(t, svc, "node-a", db.NodeOnline)
	nodeB := addNode(t, svc, "node-b", db.NodeOnline)

	svc.connMu.Lock()
	svc.connCounts = map[int64]int{}
	svc.connMu.Unlock()

	if _, err := svc.EnsureEmployee("10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	// A 失效
	if err := svc.Store().UpdateNodeHealth(nodeA.ID, db.NodeDown, 0, "", 3); err != nil {
		t.Fatal(err)
	}
	// 存量员工 A 上的应被迁移（migrateFromNode 在健康检查中触发，这里直接验证新分配绕过 A）
	node, err := svc.EnsureEmployee("10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	if node.ID == nodeA.ID {
		t.Fatalf("新员工不应分配到已失效节点 A")
	}
	_ = nodeB
}
