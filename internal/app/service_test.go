package app

import (
	"testing"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/config"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// newTestService 构造一个带临时数据库、未启动内核的服务
func newTestService(t *testing.T) *Service {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { svc.Stop() })
	return svc
}

// addNode 便捷建节点
func addNode(t *testing.T, svc *Service, name string, status db.NodeStatus) *db.Node {
	t.Helper()
	n := &db.Node{
		Name: name, Server: "1.2.3.4", Port: 443, Protocol: "vless",
		ParamsJSON: `{"uuid":"x","tls":true}`, Weight: 1.0,
		Enabled: true, Status: status, Source: db.SourceManual,
	}
	if err := svc.Store().CreateNode(n); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	return n
}

// TestMigrateFromNode 节点失效 → 其上会话迁移到其他在线节点
func TestMigrateFromNode(t *testing.T) {
	svc := newTestService(t)
	nodeA := addNode(t, svc, "node-a", db.NodeOnline)
	nodeB := addNode(t, svc, "node-b", db.NodeOnline)

	// 员工 1 在 A，员工 2 在 A
	if err := svc.Sessions().Assign("10.0.0.1", nodeA.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sessions().Assign("10.0.0.2", nodeA.ID, false); err != nil {
		t.Fatal(err)
	}

	// 迁移：A 失效
	if err := svc.migrateFromNode(nodeA.ID, "node-a", "test"); err != nil {
		t.Fatalf("migrateFromNode: %v", err)
	}

	for _, ip := range []string{"10.0.0.1", "10.0.0.2"} {
		sess, err := svc.Sessions().Get(ip)
		if err != nil || sess == nil {
			t.Fatalf("会话 %s 丢失", ip)
		}
		if sess.NodeID != nodeB.ID {
			t.Fatalf("会话 %s 应迁移到 node-b，实际 node=%d", ip, sess.NodeID)
		}
	}
}

// TestMigrateNoAvailable 无其他可用节点时保留会话
func TestMigrateNoAvailable(t *testing.T) {
	svc := newTestService(t)
	nodeA := addNode(t, svc, "node-a", db.NodeOnline)
	// node-b 处于 down，不在候选池
	addNode(t, svc, "node-b", db.NodeDown)

	if err := svc.Sessions().Assign("10.0.0.1", nodeA.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.migrateFromNode(nodeA.ID, "node-a", "test"); err != nil {
		t.Fatalf("migrateFromNode: %v", err)
	}
	sess, _ := svc.Sessions().Get("10.0.0.1")
	if sess == nil || sess.NodeID != nodeA.ID {
		t.Fatalf("无可用节点时应保留原会话")
	}
}

// TestEnsureEmployee 新员工自动分配 + 粘性
func TestEnsureEmployee(t *testing.T) {
	svc := newTestService(t)
	nodeA := addNode(t, svc, "node-a", db.NodeOnline)
	_ = nodeA
	n1, err := svc.EnsureEmployee("10.0.0.9")
	if err != nil {
		t.Fatalf("EnsureEmployee: %v", err)
	}
	n2, err := svc.EnsureEmployee("10.0.0.9")
	if err != nil {
		t.Fatalf("EnsureEmployee2: %v", err)
	}
	if n1.ID != n2.ID {
		t.Fatalf("粘性会话应保持同一节点")
	}
}

// TestRuleRebuild 规则重建不因会话缺失而失败
func TestRuleRebuild(t *testing.T) {
	svc := newTestService(t)
	addNode(t, svc, "node-a", db.NodeOnline)
	// 内核未启动，RebuildConfig 应在 kernel.Apply 处报错但不应 panic
	_ = svc.RebuildConfig()
}
