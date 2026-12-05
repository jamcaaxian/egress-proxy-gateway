package kernel

import (
	"time"

	"github.com/metacubex/mihomo/tunnel/statistic"
)

// ConnInfo 单条连接的监控快照
type ConnInfo struct {
	ID          string    `json:"id"`
	SourceIP    string    `json:"sourceIP"`
	SourcePort  uint16    `json:"sourcePort"`
	DestHost    string    `json:"destHost"`
	DestPort    uint16    `json:"destPort"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	Start       time.Time `json:"start"`
	Rule        string    `json:"rule"`
	RulePayload string    `json:"rulePayload"`
	Chains      []string  `json:"chains"`
}

// Snapshot 连接与流量快照
type Snapshot struct {
	UploadTotal   int64      `json:"uploadTotal"`
	DownloadTotal int64      `json:"downloadTotal"`
	Connections   []ConnInfo `json:"connections"`
}

// Snapshot 读取进程内连接与流量快照
func (k *Kernel) Snapshot() *Snapshot {
	if !k.Started() {
		return &Snapshot{}
	}
	stat := statistic.DefaultManager.Snapshot()
	snap := &Snapshot{
		UploadTotal:   stat.UploadTotal,
		DownloadTotal: stat.DownloadTotal,
		Connections:   make([]ConnInfo, 0, len(stat.Connections)),
	}
	for _, c := range stat.Connections {
		ci := ConnInfo{
			ID:          c.UUID.String(),
			Upload:      c.UploadTotal.Load(),
			Download:    c.DownloadTotal.Load(),
			Start:       c.Start,
			Rule:        c.Rule,
			RulePayload: c.RulePayload,
			Chains:      append([]string(nil), c.Chain...),
		}
		if m := c.Metadata; m != nil {
			ci.SourceIP = m.SrcIP.WithZone("").Unmap().String()
			ci.SourcePort = m.SrcPort
			ci.DestPort = m.DstPort
			if m.Host != "" {
				ci.DestHost = m.Host
			} else {
				ci.DestHost = m.DstIP.String()
			}
		}
		snap.Connections = append(snap.Connections, ci)
	}
	return snap
}

// TrafficNow 当前每秒上下行速率（字节/秒）
func (k *Kernel) TrafficNow() (up, down int64) {
	if !k.Started() {
		return 0, 0
	}
	return statistic.DefaultManager.Now()
}

// TrafficTotal 累计上下行流量
func (k *Kernel) TrafficTotal() (up, down int64) {
	if !k.Started() {
		return 0, 0
	}
	return statistic.DefaultManager.Total()
}
