package app

import (
	"fmt"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/balancer"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/rules"
)

// ============ 管理端操作（FR-ADM） ============

// AddNode 手动添加节点并重建配置
func (s *Service) AddNode(n *db.Node) error {
	if err := s.store.CreateNode(n); err != nil {
		return err
	}
	s.ScheduleRebuild()
	s.audit.Info("admin", "node_add", "手动添加节点 "+n.Name+" ("+n.Protocol+")")
	return nil
}

// UpdateNode 更新节点并重建配置
func (s *Service) UpdateNode(n *db.Node) error {
	if err := s.store.UpdateNode(n); err != nil {
		return err
	}
	// 若节点被禁用/维护，其上员工需迁移
	if !n.Enabled || n.Maintain {
		_ = s.migrateFromNode(n.ID, n.Name, "node_disabled_or_maintain")
	}
	s.ScheduleRebuild()
	s.audit.Info("admin", "node_update", "更新节点 "+n.Name)
	return nil
}

// DeleteNode 删除节点：迁移其上员工后删除
func (s *Service) DeleteNode(id int64) error {
	node, err := s.store.GetNode(id)
	if err != nil || node == nil {
		return fmt.Errorf("节点不存在")
	}
	_ = s.migrateFromNode(id, node.Name, "node_deleted")
	if err := s.store.DeleteNode(id); err != nil {
		return err
	}
	s.ScheduleRebuild()
	s.audit.Info("admin", "node_delete", "删除节点 "+node.Name)
	return nil
}

// ToggleNodeMaintain 设置维护模式
func (s *Service) ToggleNodeMaintain(id int64, maintain bool) error {
	if err := s.store.SetNodeMaintain(id, maintain); err != nil {
		return err
	}
	if maintain {
		_ = s.migrateFromNode(id, fmt.Sprint(id), "maintain_mode")
	}
	s.ScheduleRebuild()
	s.audit.Info("admin", "node_maintain", fmt.Sprintf("节点 %d 维护模式=%v", id, maintain))
	return nil
}

// SetNodeEnabled 启停节点
func (s *Service) SetNodeEnabled(id int64, enabled bool) error {
	if err := s.store.SetNodeEnabled(id, enabled); err != nil {
		return err
	}
	if !enabled {
		_ = s.migrateFromNode(id, fmt.Sprint(id), "node_disabled")
	}
	s.ScheduleRebuild()
	return nil
}

// AdminSwitchEmployee 管理员手动切换员工节点；nodeID=0 表示按评分自动选
func (s *Service) AdminSwitchEmployee(clientIP string, nodeID int64) (*db.Node, error) {
	sess, _ := s.store.GetSession(clientIP)
	var exclude int64
	if sess != nil {
		exclude = sess.NodeID
	}
	if nodeID > 0 {
		node, err := s.store.GetNode(nodeID)
		if err != nil || node == nil {
			return nil, fmt.Errorf("节点不存在")
		}
		if !node.Enabled || node.Maintain || node.Status != db.NodeOnline {
			return nil, fmt.Errorf("节点不可用")
		}
		if err := s.sessions.Assign(clientIP, node.ID, true); err != nil {
			return nil, err
		}
		s.ScheduleRebuild()
		s.audit.Info("admin", "admin_switch", fmt.Sprintf("员工 %s 强制切换 → %s", clientIP, node.Name))
		return node, nil
	}
	pool, err := s.candidatePool()
	if err != nil {
		return nil, err
	}
	best := balancer.PickBest(pool, s.ConnCounts(), exclude, s.balancer.Options())
	if best == nil {
		return nil, fmt.Errorf("当前没有可用节点")
	}
	if err := s.sessions.Assign(clientIP, best.ID, true); err != nil {
		return nil, err
	}
	s.ScheduleRebuild()
	s.audit.Info("admin", "admin_switch", fmt.Sprintf("员工 %s 自动切换 → %s", clientIP, best.Name))
	return best, nil
}

// ValidateRuleText 校验管理员规则文本（构建临时配置并解析）
func (s *Service) ValidateRuleText(text string) error {
	nodes, err := s.store.ListEnabledNodes()
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		return fmt.Errorf("没有可用节点，无法校验规则")
	}
	b := &rules.Builder{
		MixedPort:     s.cfg.Proxy.Port,
		LogLevel:      s.cfg.Log.Level,
		AllowLan:      true,
		Nodes:         nodes,
		AdminRuleText: text,
		Fallback:      s.settings.Fallback,
		GatewayIP:     s.gatewayIP,
	}
	yaml, err := b.Build()
	if err != nil {
		return err
	}
	return s.kernel.Validate(yaml)
}

// SaveRule 保存规则并重建
func (s *Service) SaveRule(text, updatedBy string) error {
	if err := s.ValidateRuleText(text); err != nil {
		return err
	}
	if err := s.store.SaveRule(text, updatedBy); err != nil {
		return err
	}
	s.ScheduleRebuild()
	s.audit.Info(updatedBy, "rule_save", "规则已保存并热重载")
	return nil
}
