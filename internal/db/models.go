// Package db 提供 SQLite 存储层：连接管理（WAL + 单写者队列）、
// 版本化迁移与各实体的仓储方法。领域模型与 PRD §7 数据模型一一对应。
package db

import (
	"encoding/json"
	"strings"
	"time"
)

// NodeStatus 节点健康状态
type NodeStatus string

const (
	NodeOnline  NodeStatus = "online"  // 在线（最近一次探测成功）
	NodeProbing NodeStatus = "probing" // 测试中（刚加入/探测进行中）
	NodeDown    NodeStatus = "down"    // 失效（连续失败达阈值）
)

// NodeSource 节点来源
type NodeSource string

const (
	SourceSubscription NodeSource = "subscription" // 来自订阅
	SourceManual       NodeSource = "manual"       // 手动添加
)

// Admin 管理员账号
type Admin struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	AuthVersion  int64     `json:"-"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	Enabled      bool      `json:"enabled"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// Subscription 订阅源
type Subscription struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	URL              string    `json:"url"`
	Format           string    `json:"format"`
	Enabled          bool      `json:"enabled"`
	AutoUpdateMinute int       `json:"autoUpdateMinutes"`
	LastUpdateAt     time.Time `json:"lastUpdateAt"`
	CreatedAt        time.Time `json:"createdAt"`
}

// Node 代理节点
type Node struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	Server         string     `json:"server"`
	Port           int        `json:"port"`
	Protocol       string     `json:"protocol"` // shadowsocks / vmess / trojan ...
	ParamsJSON     string     `json:"-"`        // 协议参数（uuid/cipher/password/...），永不下发员工端
	Weight         float64    `json:"weight"`
	Enabled        bool       `json:"enabled"`
	Maintain       bool       `json:"maintain"`
	Status         NodeStatus `json:"status"`
	LatencyMS      int        `json:"latencyMs"`
	ExitIP         string     `json:"exitIp"`
	FailCount      int        `json:"failCount"`
	Source         NodeSource `json:"source"`
	RemoteKey      string     `json:"-"`
	SubscriptionID *int64     `json:"subscriptionId"`
	Remark         string     `json:"remark"`
	LastCheckAt    time.Time  `json:"lastCheckAt"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// Session 会话（源 IP → 分配节点）
type Session struct {
	ClientIP    string    `json:"clientIp"`
	NodeID      int64     `json:"nodeId"`
	AssignedAt  time.Time `json:"assignedAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	SwitchCount int       `json:"switchCount"`
}

// Rule 规则（Clash 风格 rules 文本）
type Rule struct {
	ID        int64     `json:"id"`
	Content   string    `json:"content"`
	UpdatedBy string    `json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AuditLog 审计日志
type AuditLog struct {
	ID     int64     `json:"id"`
	TS     time.Time `json:"ts"`
	Level  string    `json:"level"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
	Result string    `json:"result"`
}

// Settings 键值设置（value 为 JSON）
type Settings struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// now 统一时间源（便于测试注入）
var now = time.Now

func ReservedNodeName(name string) bool {
	switch strings.ToUpper(name) {
	case "DIRECT", "REJECT", "REJECT-DROP", "GLOBAL", "COMPATIBLE", "PASS", "PASS-RULE", "EGRESS-GATEWAY":
		return true
	default:
		return false
	}
}
