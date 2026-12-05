package app

import (
	"fmt"
	"testing"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
)

func TestEnsureEmployeeMulti(t *testing.T) {
	svc := newTestService(t)
	for i := range 5 {
		addNode(t, svc, fmt.Sprintf("node-%d", i), db.NodeOnline)
	}
	assigned := map[string]int64{}
	distribution := map[int64]int{}
	for i := range 50 {
		ip := fmt.Sprintf("10.0.0.%d", i+1)
		node, err := svc.EnsureEmployee(ip)
		if err != nil {
			t.Fatal(err)
		}
		assigned[ip] = node.ID
		distribution[node.ID]++
	}
	if len(distribution) != 5 {
		t.Fatalf("node distribution: %v", distribution)
	}
	for _, count := range distribution {
		if count != 10 {
			t.Fatalf("expected balanced reservations: %v", distribution)
		}
	}
	for ip, id := range assigned {
		node, err := svc.EnsureEmployee(ip)
		if err != nil || node.ID != id {
			t.Fatalf("sticky route for %s changed: %v %v", ip, node, err)
		}
	}
}
