package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// scanNode 从一行结果扫描 Node
func scanNode(row interface{ Scan(...any) error }) (*Node, error) {
	var n Node
	var enabled, maintain int
	var subID sql.NullInt64
	var lastCheck sql.NullString
	var createdAt, updatedAt string
	err := row.Scan(
		&n.ID, &n.Name, &n.Server, &n.Port, &n.Protocol, &n.ParamsJSON,
		&n.Weight, &enabled, &maintain, &n.Status, &n.LatencyMS, &n.ExitIP,
		&n.FailCount, &n.Source, &subID, &n.RemoteKey, &n.Remark, &lastCheck, &createdAt, &updatedAt,
	)
	if err != nil {
		return nil, err
	}
	n.Enabled = enabled == 1
	n.Maintain = maintain == 1
	n.LastCheckAt = parseTime(lastCheck.String)
	n.CreatedAt = parseTime(createdAt)
	n.UpdatedAt = parseTime(updatedAt)
	if subID.Valid {
		id := subID.Int64
		n.SubscriptionID = &id
	}
	return &n, nil
}

const nodeCols = `id, name, server, port, protocol, params_json, weight, enabled, maintain,
	status, latency_ms, exit_ip, fail_count, source, subscription_id, remote_key, remark, last_check_at, created_at, updated_at`

// CreateNode 新增节点
func (s *Store) CreateNode(n *Node) error {
	return s.Exec(func(tx *sql.Tx) error {
		nowT := now()
		res, err := tx.Exec(`INSERT INTO nodes
			(name, server, port, protocol, params_json, weight, enabled, maintain, status,
			 latency_ms, exit_ip, fail_count, source, subscription_id, remote_key, remark, last_check_at, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			n.Name, n.Server, n.Port, n.Protocol, n.ParamsJSON, n.Weight,
			boolToInt(n.Enabled), boolToInt(n.Maintain), n.Status,
			n.LatencyMS, n.ExitIP, n.FailCount, n.Source, n.SubscriptionID, n.RemoteKey,
			n.Remark, nil, formatTime(nowT), formatTime(nowT))
		if err != nil {
			return err
		}
		n.ID, err = res.LastInsertId()
		return err
	})
}

// GetNode 按 ID 查询节点
func (s *Store) GetNode(id int64) (*Node, error) {
	row := s.db.QueryRow(`SELECT `+nodeCols+` FROM nodes WHERE id = ?`, id)
	return scanNode(row)
}

// GetNodeByName 按名称查询节点
func (s *Store) GetNodeByName(name string) (*Node, error) {
	row := s.db.QueryRow(`SELECT `+nodeCols+` FROM nodes WHERE name = ?`, name)
	return scanNode(row)
}

// ListNodes 查询全部节点，可按状态过滤
func (s *Store) ListNodes(status string) ([]*Node, error) {
	var rows *sql.Rows
	var err error
	if status != "" {
		rows, err = s.db.Query(`SELECT `+nodeCols+` FROM nodes WHERE status = ? ORDER BY id`, status)
	} else {
		rows, err = s.db.Query(`SELECT ` + nodeCols + ` FROM nodes ORDER BY id`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ListEnabledNodes 返回启用且非维护模式的节点
func (s *Store) ListEnabledNodes() ([]*Node, error) {
	rows, err := s.db.Query(`SELECT ` + nodeCols + ` FROM nodes WHERE enabled = 1 AND maintain = 0 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ListNodesBySubscription 查询某订阅下的节点
func (s *Store) ListNodesBySubscription(subID int64) ([]*Node, error) {
	rows, err := s.db.Query(`SELECT `+nodeCols+` FROM nodes WHERE subscription_id = ?`, subID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// FindNodeByEndpoint 按 server:port:protocol 查找（订阅去重键）
func (s *Store) FindNodeByEndpoint(server string, port int, protocol string) (*Node, error) {
	row := s.db.QueryRow(`SELECT `+nodeCols+` FROM nodes WHERE server = ? AND port = ? AND protocol = ?`,
		server, port, protocol)
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return n, err
}

// UpdateNode 更新节点的可编辑字段（权重/备注/启停/维护/协议参数/名称）
func (s *Store) UpdateNode(n *Node) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE nodes SET
			name=?, server=?, port=?, protocol=?, params_json=?, weight=?, enabled=?, maintain=?, remark=?, subscription_id=?, remote_key=?, updated_at=?
			WHERE id=?`,
			n.Name, n.Server, n.Port, n.Protocol, n.ParamsJSON, n.Weight,
			boolToInt(n.Enabled), boolToInt(n.Maintain), n.Remark, n.SubscriptionID, n.RemoteKey, formatTime(now()), n.ID)
		return err
	})
}

// UpdateNodeHealth 更新节点健康检查结果（状态/延迟/出口IP/失败计数）
func (s *Store) UpdateNodeHealth(id int64, status NodeStatus, latencyMS int, exitIP string, failCount int) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE nodes SET status=?, latency_ms=?, exit_ip=?, fail_count=?, last_check_at=?, updated_at=?
			WHERE id=?`,
			status, latencyMS, exitIP, failCount, formatTime(now()), formatTime(now()), id)
		return err
	})
}

func (s *Store) UpdateNodeExitIP(id int64, exitIP string) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE nodes SET exit_ip=? WHERE id=?", exitIP, id)
		return err
	})
}

// SetNodeMaintain 设置维护模式
func (s *Store) SetNodeMaintain(id int64, maintain bool) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE nodes SET maintain=?, updated_at=? WHERE id=?`,
			boolToInt(maintain), formatTime(now()), id)
		return err
	})
}

// SetNodeEnabled 启停节点
func (s *Store) SetNodeEnabled(id int64, enabled bool) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE nodes SET enabled=?, updated_at=? WHERE id=?`,
			boolToInt(enabled), formatTime(now()), id)
		return err
	})
}

// DeleteNode 删除节点
func (s *Store) DeleteNode(id int64) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM nodes WHERE id=?`, id)
		return err
	})
}

// DeleteNodesBySubscription 删除某订阅下全部节点（订阅更新同步用）
func (s *Store) DeleteNodesBySubscription(subID int64) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM nodes WHERE subscription_id=?`, subID)
		return err
	})
}

// NodeParams 解析节点协议参数为 map
func NodeParams(n *Node) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(n.ParamsJSON), &m); err != nil {
		return nil, fmt.Errorf("节点 %s 参数解析失败: %w", n.Name, err)
	}
	return m, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
