package db

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestAdminRoundTrip(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	hash, _ := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
	if err := store.CreateAdmin(&Admin{
		Username: "admin", PasswordHash: string(hash), Role: "admin", Enabled: true,
	}); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}

	a, err := store.GetAdminByUsername("admin")
	if err != nil {
		t.Fatalf("GetAdminByUsername err: %v", err)
	}
	if a == nil {
		t.Fatal("admin 为 nil")
	}
	if !a.Enabled {
		t.Fatal("enabled 应为 true")
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte("admin123")) != nil {
		t.Fatal("密码不匹配")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()
	if err := store.SetSetting("system", []byte(`{"alpha":0.5}`)); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	raw, err := store.GetSetting("system")
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	if string(raw) != `{"alpha":0.5}` {
		t.Fatalf("值不一致: %s", raw)
	}
}

func TestSessionRoundTrip(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()
	first := &Node{Name: "first", Server: "a.example.net", Port: 443, Protocol: "http", ParamsJSON: "{}"}
	second := &Node{Name: "second", Server: "b.example.net", Port: 443, Protocol: "http", ParamsJSON: "{}"}
	for _, node := range []*Node{first, second} {
		if err := store.CreateNode(node); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.UpsertSession("10.0.0.5", first.ID, false); err != nil {
		t.Fatalf("UpsertSession: %v", err)
	}
	s, err := store.GetSession("10.0.0.5")
	if err != nil || s == nil {
		t.Fatalf("GetSession: %v %v", s, err)
	}
	if s.NodeID != first.ID {
		t.Fatalf("NodeID 不匹配: %d", s.NodeID)
	}
	// 切换计数
	if err := store.UpsertSession("10.0.0.5", second.ID, true); err != nil {
		t.Fatalf("UpsertSession switch: %v", err)
	}
	s2, _ := store.GetSession("10.0.0.5")
	if s2.NodeID != second.ID || s2.SwitchCount != 1 {
		t.Fatalf("切换后 node=%d count=%d", s2.NodeID, s2.SwitchCount)
	}
}

func TestAuditAndLogs(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()
	if err := store.AddAuditLog("info", "admin", "test_action", "detail", "success"); err != nil {
		t.Fatalf("AddAuditLog: %v", err)
	}
	logs, total, err := store.ListAuditLogs("", "", "", 20, 0)
	if err != nil {
		t.Fatalf("ListAuditLogs: %v", err)
	}
	if total != 1 || len(logs) != 1 {
		t.Fatalf("日志数不符: total=%d len=%d", total, len(logs))
	}
	if logs[0].Action != "test_action" {
		t.Fatalf("action 不符: %s", logs[0].Action)
	}
}
