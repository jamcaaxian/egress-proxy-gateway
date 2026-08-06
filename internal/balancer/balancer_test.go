package balancer

import (
	"testing"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

func mkNode(id int64, lat int, weight float64) *db.Node {
	return &db.Node{ID: id, LatencyMS: lat, Weight: weight, Enabled: true, Status: db.NodeOnline}
}

func TestScore(t *testing.T) {
	opts := DefaultOptions()
	pool := []*db.Node{mkNode(1, 100, 1.0), mkNode(2, 200, 1.0)}
	conn := map[int64]int{1: 5, 2: 5}
	s1 := Score(pool[0], conn, pool, opts)
	s2 := Score(pool[1], conn, pool, opts)
	if s1 <= s2 {
		t.Fatalf("延迟更低应得分更高: s1=%v s2=%v", s1, s2)
	}
	// 连接数惩罚
	conn2 := map[int64]int{1: 50, 2: 5}
	s1b := Score(pool[0], conn2, pool, opts)
	if s1b >= s1 {
		t.Fatalf("连接数更多应得分更低: s1b=%v s1=%v", s1b, s1)
	}
	// 权重加成
	heavy := mkNode(3, 300, 5.0)
	pool3 := append(pool, heavy)
	conn3 := map[int64]int{1: 5, 2: 5, 3: 5}
	s3 := Score(heavy, conn3, pool3, opts)
	s1c := Score(pool[0], conn3, pool3, opts)
	if s3 <= s1c {
		t.Fatalf("高权重应得分更高: s3=%v s1=%v", s3, s1c)
	}
}

func TestEligiblePool(t *testing.T) {
	nodes := []*db.Node{
		{ID: 1, Enabled: true, Maintain: false, Status: db.NodeOnline},
		{ID: 2, Enabled: true, Maintain: true, Status: db.NodeOnline},
		{ID: 3, Enabled: false, Maintain: false, Status: db.NodeOnline},
		{ID: 4, Enabled: true, Maintain: false, Status: db.NodeDown},
		{ID: 5, Enabled: true, Maintain: false, Status: db.NodeProbing},
	}
	pool := EligiblePool(nodes)
	if len(pool) != 1 || pool[0].ID != 1 {
		t.Fatalf("候选池过滤错误: %+v", pool)
	}
}

func TestPickBestExclude(t *testing.T) {
	opts := DefaultOptions()
	pool := []*db.Node{mkNode(1, 100, 1.0), mkNode(2, 100, 1.0), mkNode(3, 500, 1.0)}
	conn := map[int64]int{1: 1, 2: 1, 3: 1}
	// 避开 1：应选 2（与 1 同分但被排除后池中 2 最优）
	best := PickBest(pool, conn, 1, opts)
	if best == nil || best.ID != 2 {
		t.Fatalf("应避开节点1选节点2: %+v", best)
	}
	// 唯一可用时回退
	single := []*db.Node{mkNode(7, 50, 1.0)}
	best2 := PickBest(single, map[int64]int{7: 1}, 7, opts)
	if best2 == nil || best2.ID != 7 {
		t.Fatalf("唯一节点应回退: %+v", best2)
	}
	// 空池
	if PickBest(nil, conn, 0, opts) != nil {
		t.Fatal("空池应返回 nil")
	}
}

func TestCooldown(t *testing.T) {
	a := New(DefaultOptions(), 30*time.Second)
	now := time.Now()
	if !a.CanSwitch("1.1.1.1", now) {
		t.Fatal("首次切换应允许")
	}
	a.RecordSwitch("1.1.1.1", now)
	if a.CanSwitch("1.1.1.1", now.Add(10*time.Second)) {
		t.Fatal("冷却期内应禁止")
	}
	if !a.CanSwitch("1.1.1.1", now.Add(31*time.Second)) {
		t.Fatal("冷却期后应允许")
	}
	// 不同 IP 互不影响
	if !a.CanSwitch("2.2.2.2", now) {
		t.Fatal("不同 IP 不应受限")
	}
}
