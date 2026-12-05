package app

import (
	"context"
	"log"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/kernel"
)

type Connection struct {
	kernel.ConnInfo
	Node     string `json:"node"`
	UpRate   int64  `json:"upRate"`
	DownRate int64  `json:"downRate"`
}

type Metrics struct {
	Connections   []Connection
	Counts        map[string]int
	UpPerSecond   int64
	DownPerSecond int64
	UploadTotal   int64
	DownloadTotal int64
	sampled       time.Time
}

func (s *Service) Metrics() *Metrics {
	if m := s.metrics.Load(); m != nil {
		return m
	}
	return &Metrics{Counts: map[string]int{}, Connections: []Connection{}}
}

func (s *Service) runMaintenance(ctx context.Context) {
	metrics := time.NewTicker(2 * time.Second)
	clean := time.NewTicker(time.Hour)
	defer metrics.Stop()
	defer clean.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-metrics.C:
			s.sampleConnections()
		case <-clean.C:
			if err := s.cleanup(ctx); err != nil {
				log.Printf("清理过期数据失败: %v", err)
			}
		}
	}
}

func (s *Service) sampleConnections() {
	snap := s.kernel.Snapshot()
	now := time.Now()
	next := &Metrics{
		Counts: make(map[string]int), sampled: now,
		Connections: make([]Connection, 0, len(snap.Connections)),
		UploadTotal: snap.UploadTotal, DownloadTotal: snap.DownloadTotal,
	}
	next.UpPerSecond, next.DownPerSecond = s.kernel.TrafficNow()
	prev := s.Metrics()
	elapsed := now.Sub(prev.sampled).Seconds()
	prevByID := make(map[string]Connection, len(prev.Connections))
	for _, c := range prev.Connections {
		prevByID[c.ID] = c
	}
	for _, c := range snap.Connections {
		row := Connection{ConnInfo: c}
		if len(c.Chains) != 0 {
			row.Node = c.Chains[0]
			next.Counts[row.Node]++
		}
		if before, ok := prevByID[c.ID]; ok && elapsed > 0 {
			row.UpRate = int64(float64(max(0, c.Upload-before.Upload)) / elapsed)
			row.DownRate = int64(float64(max(0, c.Download-before.Download)) / elapsed)
		}
		next.Connections = append(next.Connections, row)
	}
	s.metrics.Store(next)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range snap.Connections {
		if session := s.employees[config.RemoteIP(c.SourceIP)]; session != nil {
			s.touched[session.ClientIP] = now
		}
	}
	if err := s.flushTouches(); err != nil {
		log.Printf("更新员工活跃时间失败: %v", err)
	}
}

func (s *Service) cleanup(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.flushTouches(); err != nil {
		return err
	}
	now := time.Now()
	settings := s.state.settings
	for ip, last := range s.lastSwitch {
		if now.Sub(last) > time.Hour {
			delete(s.lastSwitch, ip)
		}
	}
	var records []*db.Session
	if err := s.store.Transaction(ctx, func(tx *db.Store) error {
		if _, err := tx.DeleteStaleSessions(now.Add(-time.Duration(settings.SessionExpireHours) * time.Hour).Format(time.RFC3339Nano)); err != nil {
			return err
		}
		if _, err := tx.DeleteAuditLogsBefore(now.Add(-time.Duration(settings.LogRetentionDays) * 24 * time.Hour).Format(time.RFC3339Nano)); err != nil {
			return err
		}
		var err error
		records, err = tx.ListSessions()
		return err
	}); err != nil {
		return err
	}
	s.employees = mapEmployees(records)
	s.reserved = assignmentCounts(s.employees)
	return nil
}
