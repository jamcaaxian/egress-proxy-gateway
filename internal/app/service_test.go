package app

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Admin.InitialPassword = "fixture-owner-password"
	svc, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(svc.Stop)
	return svc
}

func addNode(t *testing.T, svc *Service, name string, status db.NodeStatus) *db.Node {
	t.Helper()
	n := &db.Node{
		Name: name, Server: "upstream.example.net", Port: 443, Protocol: "http",
		ParamsJSON: `{"tls":true}`, Weight: 1, Enabled: true, Status: status, Source: db.SourceManual,
	}
	if err := svc.AddNode(t.Context(), n, "test"); err != nil {
		t.Fatalf("AddNode: %v", err)
	}
	return n
}

func setHealth(t *testing.T, svc *Service, node *db.Node, status db.NodeStatus) {
	t.Helper()
	if err := svc.apply(t.Context(), nil, func(tx *db.Store) error {
		return tx.UpdateNodeHealth(node.ID, status, 25, "", 0)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFailoverMigratesWithoutEmployeeRequest(t *testing.T) {
	svc := newTestService(t)
	a := addNode(t, svc, "node-a", db.NodeOnline)
	b := addNode(t, svc, "node-b", db.NodeOnline)
	ip := netip.MustParseAddr("10.0.0.11")
	if node, err := svc.EnsureEmployee(ip.String()); err != nil || node.ID != a.ID {
		t.Fatalf("initial route %v, %v", node, err)
	}
	setHealth(t, svc, a, db.NodeDown)
	if node := svc.CurrentEmployee(ip); node == nil || node.ID != b.ID {
		t.Fatalf("failover route %v", node)
	}
	setHealth(t, svc, b, db.NodeDown)
	if svc.CurrentEmployee(ip) != nil {
		t.Fatal("unhealthy route remains available")
	}
	retained, err := svc.Store().GetSession(ip.String())
	if err != nil || retained == nil || retained.NodeID != b.ID {
		t.Fatalf("lost persisted assignment: %v %v", retained, err)
	}
	setHealth(t, svc, a, db.NodeOnline)
	if node := svc.CurrentEmployee(ip); node == nil || node.ID != a.ID {
		t.Fatalf("recovery route %v", node)
	}
	persisted, err := svc.Store().GetSession(ip.String())
	if err != nil || persisted.NodeID != a.ID {
		t.Fatalf("recovery not persisted: %v %v", persisted, err)
	}
}

func TestRuleAndNodeChangesAreAtomic(t *testing.T) {
	svc := newTestService(t)
	node := addNode(t, svc, "fixture", db.NodeOnline)
	if err := svc.SaveRule(t.Context(), "DOMAIN,fixture.example,fixture", "test"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteNode(t.Context(), node.ID, "test"); err == nil {
		t.Fatal("deleted a node referenced by an active rule")
	}
	if _, err := svc.Store().GetNode(node.ID); err != nil {
		t.Fatalf("node disappeared after failed commit: %v", err)
	}
	bad := &db.Node{Name: "other", Server: "fixture.example", Port: 443, Protocol: "invalid", ParamsJSON: "{}", Weight: 1, Enabled: true}
	if err := svc.AddNode(t.Context(), bad, "test"); err == nil {
		t.Fatal("invalid node accepted")
	}
	if _, err := svc.Store().GetNodeByName("other"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("invalid node persisted: %v", err)
	}
	if err := svc.SaveRule(t.Context(), "", "test"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteNode(t.Context(), node.ID, "test"); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchCooldownIsAtomic(t *testing.T) {
	svc := newTestService(t)
	addNode(t, svc, "one", db.NodeOnline)
	ip := netip.MustParseAddr("2001:db8::123")
	if _, err := svc.EnsureEmployee(ip.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SwitchEmployee(ip); !errors.Is(err, ErrNoAlternative) {
		t.Fatalf("only node: %v", err)
	}
	addNode(t, svc, "two", db.NodeOnline)
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { _, err := svc.SwitchEmployee(ip); results <- err })
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrCooldown) {
			t.Fatalf("switch: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful switches: %d", successes)
	}
	if node := svc.CurrentEmployee(netip.MustParseAddr("2001:db8::124")); node != nil {
		t.Fatal("IPv6 employees share a prefix assignment")
	}
}

func TestInvalidIntervalsAreNeverPersisted(t *testing.T) {
	svc := newTestService(t)
	if err := svc.UpdateSettings(t.Context(), "fixture", func(ns *Settings) error {
		ns.AutoUpdateMinutes = 0
		return nil
	}); err == nil {
		t.Fatal("invalid interval accepted")
	}
	raw, err := svc.Store().GetSetting(settingsKey)
	if err != nil || raw != nil {
		t.Fatalf("invalid settings were stored: %s %v", raw, err)
	}
}

func TestConcurrentSettingsUpdatesKeepBothChanges(t *testing.T) {
	svc := newTestService(t)
	updates := []func(*Settings) error{
		func(ns *Settings) error { ns.AutoUpdateMinutes = 173; return nil },
		func(ns *Settings) error { ns.SessionExpireHours = 19; return nil },
	}
	errs := make(chan error, len(updates))
	for _, update := range updates {
		go func() { errs <- svc.UpdateSettings(t.Context(), "fixture", update) }()
	}
	for range updates {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	settings := svc.Settings()
	if settings.AutoUpdateMinutes != 173 || settings.SessionExpireHours != 19 {
		t.Fatalf("one update was lost: %+v", settings)
	}
}

func TestSubscriptionDiffPreservesManualNodesAndOverrides(t *testing.T) {
	svc := newTestService(t)
	manual := addNode(t, svc, "shared", db.NodeOnline)
	sub := &db.Subscription{Name: "fixture", Enabled: true, Format: "auto", URL: "https://sub.example.net/config"}
	if err := svc.Store().CreateSubscription(sub); err != nil {
		t.Fatal(err)
	}
	apply := func(body string) ImportResult {
		t.Helper()
		var r ImportResult
		entries, skipped, err := parseProxies([]byte(body), "clash", &r.Warnings)
		if err != nil {
			t.Fatal(err)
		}
		nodes, invalid := subscriptionNodes(entries, sub, &r.Warnings)
		r.Skipped = skipped + invalid
		err = svc.apply(context.Background(), nil, func(tx *db.Store) error { return svc.syncSubscription(tx, sub.ID, nodes, &r) })
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := `proxies:
  - {name: shared, type: http, server: upstream.example.net, port: 443, username: alpha}
  - {name: spare, type: http, server: upstream.example.net, port: 443, username: beta}
`
	if r := apply(first); r.Added != 2 {
		t.Fatalf("first update: %+v", r)
	}
	owned, err := svc.Store().ListNodesBySubscription(sub.ID)
	if err != nil || len(owned) != 2 {
		t.Fatalf("owned: %v %v", owned, err)
	}
	var edited *db.Node
	for _, node := range owned {
		if strings.HasPrefix(node.Name, "shared") {
			edited = node
		}
	}
	if edited == nil {
		t.Fatal("same-name source node missing")
	}
	if err := svc.UpdateNode(t.Context(), edited.ID, "test", func(n *db.Node) error { n.Enabled = false; n.Weight = 3; return nil }); err != nil {
		t.Fatal(err)
	}
	second := `proxies:
  - {name: shared, type: http, server: upstream.example.net, port: 443, username: rotated}
`
	if r := apply(second); r.Updated != 1 || r.Removed != 1 {
		t.Fatalf("second update: %+v", r)
	}
	n, err := svc.Store().GetNode(edited.ID)
	if err != nil || n.Enabled || n.Weight != 3 || !strings.Contains(n.ParamsJSON, "rotated") {
		t.Fatalf("node overrides were not preserved: %+v %v", n, err)
	}
	m, err := svc.Store().GetNode(manual.ID)
	if err != nil || m.SubscriptionID != nil || m.Name != "shared" {
		t.Fatalf("manual node was overwritten: %+v %v", m, err)
	}
	third := `proxies:
  - {name: alias, type: http, server: upstream.example.net, port: 443, username: rotated}
  - {name: shared, type: http, server: upstream.example.net, port: 443, username: rotated}
  - {name: invalid, type: http, server: upstream.example.net, port: -1}
`
	if r := apply(third); r.Added != 1 || r.Updated != 0 || r.Removed != 0 || r.Skipped != 1 || len(r.Warnings) != 1 {
		t.Fatalf("alias should not replace the existing key: %+v", r)
	}
	n, err = svc.Store().GetNode(edited.ID)
	if err != nil || n.RemoteKey == "" || n.Enabled || n.Weight != 3 {
		t.Fatalf("existing node was replaced: %+v %v", n, err)
	}
}
