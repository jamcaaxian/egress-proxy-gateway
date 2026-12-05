package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ============ 订阅 ============

const subCols = `id, name, url, format, enabled, auto_update_minutes, last_update_at, created_at`

func scanSubscription(row interface{ Scan(...any) error }) (*Subscription, error) {
	var s Subscription
	var enabled int
	var lastUpdate, createdAt sql.NullString
	err := row.Scan(&s.ID, &s.Name, &s.URL, &s.Format, &enabled, &s.AutoUpdateMinute, &lastUpdate, &createdAt)
	if err != nil {
		return nil, err
	}
	s.Enabled = enabled == 1
	s.CreatedAt = parseTime(createdAt.String)
	if lastUpdate.Valid {
		s.LastUpdateAt = parseTime(lastUpdate.String)
	}
	return &s, nil
}

// CreateSubscription 新增订阅
func (s *Store) CreateSubscription(sub *Subscription) error {
	return s.Exec(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO subscriptions
			(name, url, format, enabled, auto_update_minutes, created_at)
			VALUES (?,?,?,?,?,?)`,
			sub.Name, sub.URL, sub.Format, boolToInt(sub.Enabled), sub.AutoUpdateMinute, formatTime(now()))
		if err != nil {
			return err
		}
		sub.ID, err = res.LastInsertId()
		return err
	})
}

// ListSubscriptions 查询全部订阅
func (s *Store) ListSubscriptions() ([]*Subscription, error) {
	rows, err := s.db.Query(`SELECT ` + subCols + ` FROM subscriptions ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Subscription
	for rows.Next() {
		sub, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// GetSubscription 按 ID 查询订阅
func (s *Store) GetSubscription(id int64) (*Subscription, error) {
	row := s.db.QueryRow(`SELECT `+subCols+` FROM subscriptions WHERE id = ?`, id)
	return scanSubscription(row)
}

// UpdateSubscription 更新订阅字段
func (s *Store) UpdateSubscription(sub *Subscription) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE subscriptions SET name=?, url=?, format=?, enabled=?, auto_update_minutes=?, last_update_at=? WHERE id=?`,
			sub.Name, sub.URL, sub.Format, boolToInt(sub.Enabled), sub.AutoUpdateMinute, nullableTime(sub.LastUpdateAt), sub.ID)
		return err
	})
}

// MarkSubscriptionUpdated 记录订阅最近更新时间
func (s *Store) MarkSubscriptionUpdated(id int64) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE subscriptions SET last_update_at=? WHERE id=?`, formatTime(now()), id)
		return err
	})
}

// DeleteSubscription 删除订阅
func (s *Store) DeleteSubscription(id int64) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM subscriptions WHERE id=?`, id)
		return err
	})
}

// ============ 会话 ============

// GetSession 按源 IP 查询会话
func (s *Store) GetSession(clientIP string) (*Session, error) {
	row := s.db.QueryRow(`SELECT client_ip, node_id, assigned_at, last_seen_at, switch_count
		FROM sessions WHERE client_ip = ?`, clientIP)
	var sess Session
	var assigned, lastSeen string
	err := row.Scan(&sess.ClientIP, &sess.NodeID, &assigned, &lastSeen, &sess.SwitchCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sess.AssignedAt = parseTime(assigned)
	sess.LastSeenAt = parseTime(lastSeen)
	return &sess, nil
}

// UpsertSession 写入或更新会话（分配节点）
func (s *Store) UpsertSession(clientIP string, nodeID int64, isSwitch bool) error {
	return s.Exec(func(tx *sql.Tx) error {
		t := formatTime(now())
		if isSwitch {
			_, err := tx.Exec(`UPDATE sessions SET node_id=?, assigned_at=?, last_seen_at=?, switch_count=switch_count+1
				WHERE client_ip=?`, nodeID, t, t, clientIP)
			if err != nil {
				return err
			}
			var cnt int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM sessions WHERE client_ip=?`, clientIP).Scan(&cnt); err != nil {
				return err
			}
			if cnt == 0 {
				_, err = tx.Exec(`INSERT INTO sessions (client_ip, node_id, assigned_at, last_seen_at, switch_count)
					VALUES (?,?,?,?,1)`, clientIP, nodeID, t, t)
				return err
			}
			return nil
		}
		_, err := tx.Exec(`INSERT INTO sessions (client_ip, node_id, assigned_at, last_seen_at, switch_count)
			VALUES (?,?,?,?,0)
			ON CONFLICT(client_ip) DO UPDATE SET node_id=excluded.node_id, assigned_at=excluded.assigned_at, last_seen_at=excluded.last_seen_at`,
			clientIP, nodeID, t, t)
		return err
	})
}

// TouchSession 更新会话最近活跃时间
func (s *Store) TouchSession(clientIP string) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE sessions SET last_seen_at=? WHERE client_ip=?`, formatTime(now()), clientIP)
		return err
	})
}

// TouchSessions batches activity updates from the data-plane sampler.
func (s *Store) TouchSessions(touches map[string]time.Time) error {
	return s.Exec(func(tx *sql.Tx) error {
		stmt, err := tx.Prepare("UPDATE sessions SET last_seen_at=? WHERE client_ip=? AND julianday(last_seen_at) <= julianday(?)")
		if err != nil {
			return err
		}
		defer stmt.Close()
		for ip, seen := range touches {
			if _, err := stmt.Exec(formatTime(seen), ip, formatTime(seen)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListSessions 查询全部会话
func (s *Store) ListSessions() ([]*Session, error) {
	rows, err := s.db.Query(`SELECT client_ip, node_id, assigned_at, last_seen_at, switch_count FROM sessions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		var sess Session
		var assigned, lastSeen string
		if err := rows.Scan(&sess.ClientIP, &sess.NodeID, &assigned, &lastSeen, &sess.SwitchCount); err != nil {
			return nil, err
		}
		sess.AssignedAt = parseTime(assigned)
		sess.LastSeenAt = parseTime(lastSeen)
		out = append(out, &sess)
	}
	return out, rows.Err()
}

// ListSessionsByNode 查询分配到某节点的全部会话
func (s *Store) ListSessionsByNode(nodeID int64) ([]*Session, error) {
	rows, err := s.db.Query(`SELECT client_ip, node_id, assigned_at, last_seen_at, switch_count
		FROM sessions WHERE node_id = ?`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		var sess Session
		var assigned, lastSeen string
		if err := rows.Scan(&sess.ClientIP, &sess.NodeID, &assigned, &lastSeen, &sess.SwitchCount); err != nil {
			return nil, err
		}
		sess.AssignedAt = parseTime(assigned)
		sess.LastSeenAt = parseTime(lastSeen)
		out = append(out, &sess)
	}
	return out, rows.Err()
}

// DeleteStaleSessions 删除早于 cutoff 未活跃的会话，返回删除条数
func (s *Store) DeleteStaleSessions(cutoffBefore string) (int64, error) {
	var n int64
	err := s.Exec(func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM sessions WHERE julianday(last_seen_at) < julianday(?)`, cutoffBefore)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// DeleteSession 删除会话
func (s *Store) DeleteSession(clientIP string) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM sessions WHERE client_ip=?`, clientIP)
		return err
	})
}

// ============ 设置 ============

// GetSetting 读取设置；不存在返回 nil
func (s *Store) GetSetting(key string) ([]byte, error) {
	var raw string
	err := s.db.QueryRow(`SELECT value_json FROM settings WHERE key=?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []byte(raw), nil
}

// SetSetting 写入设置
func (s *Store) SetSetting(key string, valueJSON []byte) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO settings (key, value_json) VALUES (?,?)
			ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json`,
			key, string(valueJSON))
		return err
	})
}

// ============ 规则 ============

// GetRule 获取规则（单条，最新）
func (s *Store) GetRule() (*Rule, error) {
	row := s.db.QueryRow(`SELECT id, content, updated_by, updated_at FROM rules ORDER BY id DESC LIMIT 1`)
	var r Rule
	var updated string
	err := row.Scan(&r.ID, &r.Content, &r.UpdatedBy, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.UpdatedAt = parseTime(updated)
	return &r, nil
}

// SaveRule 保存规则（覆盖式：删除旧规则写入新规则）
func (s *Store) SaveRule(content, updatedBy string) error {
	return s.Exec(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM rules`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO rules (content, updated_by, updated_at) VALUES (?,?,?)`,
			content, updatedBy, formatTime(now()))
		return err
	})
}

// ============ 审计日志 ============

// AddAuditLog 追加审计日志
func (s *Store) AddAuditLog(level, actor, action, detail, result string) error {
	return s.Exec(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO audit_logs (ts, level, actor, action, detail, result)
			VALUES (?,?,?,?,?,?)`, formatTime(now()), level, actor, action, detail, result)
		return err
	})
}

// ListAuditLogs 查询审计日志（分页 + 筛选）
func (s *Store) ListAuditLogs(level, actor, keyword string, limit, offset int) ([]*AuditLog, int64, error) {
	where := "1=1"
	args := []any{}
	if level != "" {
		where += " AND level=?"
		args = append(args, level)
	}
	if actor != "" {
		where += " AND actor=?"
		args = append(args, actor)
	}
	if keyword != "" {
		where += " AND (action LIKE ? OR detail LIKE ?)"
		kw := "%" + keyword + "%"
		args = append(args, kw, kw)
	}
	var total int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.db.Query(`SELECT id, ts, level, actor, action, detail, result FROM audit_logs
		WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]*AuditLog, 0)
	for rows.Next() {
		var l AuditLog
		var ts string
		if err := rows.Scan(&l.ID, &ts, &l.Level, &l.Actor, &l.Action, &l.Detail, &l.Result); err != nil {
			return nil, 0, err
		}
		l.TS = parseTime(ts)
		out = append(out, &l)
	}
	return out, total, rows.Err()
}

// DeleteAuditLogsBefore 删除早于 cut 的日志，返回删除条数
func (s *Store) DeleteAuditLogsBefore(cut string) (int64, error) {
	var n int64
	err := s.Exec(func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM audit_logs WHERE julianday(ts) < julianday(?)`, cut)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// ============ 管理员 ============

// CreateAdmin 新增管理员
func (s *Store) CreateAdmin(a *Admin) error {
	return s.Exec(func(tx *sql.Tx) error {
		t := formatTime(now())
		res, err := tx.Exec(`INSERT INTO admins (username, password_hash, role, enabled, created_at, updated_at)
			VALUES (?,?,?,?,?,?)`, a.Username, a.PasswordHash, a.Role, boolToInt(a.Enabled), t, t)
		if err != nil {
			return err
		}
		a.ID, err = res.LastInsertId()
		return err
	})
}

func scanAdmin(row interface{ Scan(...any) error }) (*Admin, error) {
	var a Admin
	var enabled int
	var createdAt, updatedAt string
	err := row.Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Role, &enabled, &a.AuthVersion, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	a.Enabled = enabled == 1
	a.CreatedAt = parseTime(createdAt)
	a.UpdatedAt = parseTime(updatedAt)
	return &a, nil
}

// GetAdminByUsername 按用户名查询管理员
func (s *Store) GetAdminByUsername(username string) (*Admin, error) {
	row := s.db.QueryRow(`SELECT id, username, password_hash, role, enabled, auth_version, created_at, updated_at
		FROM admins WHERE username=?`, username)
	return scanAdmin(row)
}

// ListAdmins 查询全部管理员
func (s *Store) ListAdmins() ([]*Admin, error) {
	rows, err := s.db.Query(`SELECT id, username, password_hash, role, enabled, auth_version, created_at, updated_at FROM admins ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Admin
	for rows.Next() {
		a, err := scanAdmin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// UpdateAdminPassword 更新管理员密码哈希
func (s *Store) GetAdmin(id int64) (*Admin, error) {
	row := s.db.QueryRow(`SELECT id, username, password_hash, role, enabled, auth_version, created_at, updated_at
		FROM admins WHERE id=?`, id)
	return scanAdmin(row)
}

var ErrLastAdmin = errors.New("至少保留一个已启用的管理员")

// ChangeAdmin applies an account update and invalidates its issued sessions.
func (s *Store) ChangeAdmin(ctx context.Context, id int64, hash *string, enabled *bool, remove bool) error {
	return s.Transaction(ctx, func(tx *Store) error {
		admin, err := tx.GetAdmin(id)
		if err != nil {
			return err
		}
		if (remove || enabled != nil && !*enabled) && admin.Enabled && admin.Role == "admin" {
			active, err := tx.CountEnabledAdmins()
			if err != nil {
				return err
			}
			if active <= 1 {
				return ErrLastAdmin
			}
		}
		if remove {
			_, err := tx.tx.ExecContext(ctx, "DELETE FROM admins WHERE id=?", id)
			return err
		}
		if hash != nil {
			admin.PasswordHash = *hash
		}
		if enabled != nil {
			admin.Enabled = *enabled
		}
		_, err = tx.tx.ExecContext(ctx, `UPDATE admins SET password_hash=?, enabled=?, auth_version=auth_version+1, updated_at=? WHERE id=?`,
			admin.PasswordHash, boolToInt(admin.Enabled), formatTime(now()), id)
		return err
	})
}

func (s *Store) RecoverAdmin(username, hash string) error {
	return s.Exec(func(tx *sql.Tx) error {
		t := formatTime(now())
		_, err := tx.Exec(`INSERT INTO admins(username, password_hash, role, enabled, created_at, updated_at)
			VALUES (?, ?, 'admin', 1, ?, ?)
			ON CONFLICT(username) DO UPDATE SET password_hash=excluded.password_hash, role='admin',
			enabled=1, updated_at=excluded.updated_at, auth_version=admins.auth_version+1`, username, hash, t, t)
		return err
	})
}

func (s *Store) CountEnabledAdmins() (int64, error) {
	var n int64
	err := s.db.QueryRow(`SELECT COUNT(*) FROM admins WHERE enabled=1 AND role='admin'`).Scan(&n)
	return n, err
}

func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return formatTime(t)
}

func (s *Store) SubscriptionNodeCounts() (map[int64]int, error) {
	rows, err := s.db.Query("SELECT subscription_id, COUNT(*) FROM nodes WHERE subscription_id IS NOT NULL GROUP BY subscription_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]int)
	for rows.Next() {
		var id int64
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return nil, err
		}
		out[id] = count
	}
	return out, rows.Err()
}
