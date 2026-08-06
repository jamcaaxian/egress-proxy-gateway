// Package session 提供会话（源 IP → 节点）的数据访问与管理。
// 分配决策由 app 编排层调用 balancer 完成；本包负责持久化与查询。
package session

import (
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// Manager 会话管理器
type Manager struct {
	store *db.Store
}

// New 创建会话管理器
func New(store *db.Store) *Manager {
	return &Manager{store: store}
}

// Get 查询会话；不存在返回 nil
func (m *Manager) Get(clientIP string) (*db.Session, error) {
	return m.store.GetSession(clientIP)
}

// Assign 分配节点（新员工或切换）
func (m *Manager) Assign(clientIP string, nodeID int64, isSwitch bool) error {
	return m.store.UpsertSession(clientIP, nodeID, isSwitch)
}

// Touch 更新最近活跃时间
func (m *Manager) Touch(clientIP string) error {
	return m.store.TouchSession(clientIP)
}

// List 全部会话
func (m *Manager) List() ([]*db.Session, error) {
	return m.store.ListSessions()
}

// ListByNode 某节点上的全部会话
func (m *Manager) ListByNode(nodeID int64) ([]*db.Session, error) {
	return m.store.ListSessionsByNode(nodeID)
}

// Delete 删除会话
func (m *Manager) Delete(clientIP string) error {
	return m.store.DeleteSession(clientIP)
}
