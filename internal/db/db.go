package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type queries interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Store serializes writes and allows related changes to share one transaction.
type Store struct {
	db     queries
	raw    *sql.DB
	tx     *sql.Tx
	writer chan struct{}
}

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	path, err := filepath.Abs(filepath.Join(dataDir, "gateway.db"))
	if err != nil {
		return nil, err
	}
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := url.URL{Scheme: "file", Path: uriPath}
	uri.RawQuery = "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	raw, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	raw.SetMaxOpenConns(8)
	s := &Store{db: raw, raw: raw, writer: make(chan struct{}, 1)}
	if err := s.migrate(); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Exec(fn func(tx *sql.Tx) error) error {
	if s.tx != nil {
		return fn(s.tx)
	}
	return s.Transaction(context.Background(), func(txStore *Store) error { return fn(txStore.tx) })
}

func (s *Store) Transaction(ctx context.Context, fn func(*Store) error) error {
	if s.tx != nil {
		return fn(s)
	}
	select {
	case s.writer <- struct{}{}:
		defer func() { <-s.writer }()
	case <-ctx.Done():
		return ctx.Err()
	}
	tx, err := s.raw.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(&Store{db: tx, raw: s.raw, tx: tx}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DB() *sql.DB { return s.raw }

func (s *Store) Close() error {
	return s.raw.Close()
}

// migrate 版本化迁移：建表与索引
func (s *Store) migrate() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS schema_version (
			version INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS admins (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'admin',
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS subscriptions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			url TEXT NOT NULL,
			format TEXT NOT NULL DEFAULT 'clash',
			enabled INTEGER NOT NULL DEFAULT 1,
			auto_update_minutes INTEGER NOT NULL DEFAULT 360,
			last_update_at TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS nodes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			server TEXT NOT NULL,
			port INTEGER NOT NULL,
			protocol TEXT NOT NULL,
			params_json TEXT NOT NULL DEFAULT '{}',
			weight REAL NOT NULL DEFAULT 1.0,
			enabled INTEGER NOT NULL DEFAULT 1,
			maintain INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'probing',
			latency_ms INTEGER NOT NULL DEFAULT 0,
			exit_ip TEXT NOT NULL DEFAULT '',
			fail_count INTEGER NOT NULL DEFAULT 0,
			source TEXT NOT NULL DEFAULT 'manual',
			subscription_id INTEGER,
			remark TEXT NOT NULL DEFAULT '',
			last_check_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			client_ip TEXT PRIMARY KEY,
			node_id INTEGER NOT NULL,
			assigned_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			switch_count INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value_json TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS rules (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			content TEXT NOT NULL DEFAULT '',
			updated_by TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts TEXT NOT NULL,
			level TEXT NOT NULL,
			actor TEXT NOT NULL,
			action TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			result TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_ts ON audit_logs(ts)`,
		`CREATE INDEX IF NOT EXISTS idx_nodes_status ON nodes(status)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_node_id ON sessions(node_id)`,
		`CREATE INDEX IF NOT EXISTS idx_nodes_subscription ON nodes(subscription_id)`,
	}
	return s.Exec(func(tx *sql.Tx) error {
		for _, stmt := range statements {
			if _, err := tx.Exec(stmt); err != nil {
				return fmt.Errorf("迁移失败: %w\n语句: %s", err, stmt)
			}
		}
		var v int
		if err := tx.QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_version`).Scan(&v); err != nil {
			return err
		}
		if v < 2 {
			for _, stmt := range []string{
				`ALTER TABLE admins ADD COLUMN auth_version INTEGER NOT NULL DEFAULT 1`,
				`ALTER TABLE nodes ADD COLUMN remote_key TEXT NOT NULL DEFAULT ''`,
				`UPDATE subscriptions SET format='auto' WHERE format='clash'`,
				`DELETE FROM sessions WHERE node_id NOT IN (SELECT id FROM nodes)`,
				`UPDATE nodes SET subscription_id=NULL WHERE subscription_id NOT IN (SELECT id FROM subscriptions)`,
			} {
				if _, err := tx.Exec(stmt); err != nil {
					return fmt.Errorf("迁移至数据库版本 2 失败: %w", err)
				}
			}
			if err := migrateNodeNames(tx); err != nil {
				return err
			}
			for _, stmt := range []string{
				`CREATE UNIQUE INDEX IF NOT EXISTS idx_nodes_name ON nodes(name)`,
				`CREATE UNIQUE INDEX IF NOT EXISTS idx_nodes_remote_key ON nodes(subscription_id, remote_key) WHERE remote_key <> ''`,
				`CREATE TRIGGER IF NOT EXISTS session_node_insert BEFORE INSERT ON sessions
					WHEN NOT EXISTS (SELECT 1 FROM nodes WHERE id=NEW.node_id)
					BEGIN SELECT RAISE(ABORT, 'unknown session node'); END`,
				`CREATE TRIGGER IF NOT EXISTS session_node_update BEFORE UPDATE OF node_id ON sessions
					WHEN NOT EXISTS (SELECT 1 FROM nodes WHERE id=NEW.node_id)
					BEGIN SELECT RAISE(ABORT, 'unknown session node'); END`,
				`CREATE TRIGGER IF NOT EXISTS node_session_delete AFTER DELETE ON nodes
					BEGIN DELETE FROM sessions WHERE node_id=OLD.id; END`,
				`CREATE TRIGGER IF NOT EXISTS node_subscription_insert BEFORE INSERT ON nodes
					WHEN NEW.subscription_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM subscriptions WHERE id=NEW.subscription_id)
					BEGIN SELECT RAISE(ABORT, 'unknown node subscription'); END`,
				`CREATE TRIGGER IF NOT EXISTS node_subscription_update BEFORE UPDATE OF subscription_id ON nodes
					WHEN NEW.subscription_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM subscriptions WHERE id=NEW.subscription_id)
					BEGIN SELECT RAISE(ABORT, 'unknown node subscription'); END`,
				`CREATE TRIGGER IF NOT EXISTS subscription_node_delete BEFORE DELETE ON subscriptions
					WHEN EXISTS (SELECT 1 FROM nodes WHERE subscription_id=OLD.id)
					BEGIN SELECT RAISE(ABORT, 'subscription still has nodes'); END`,
				`INSERT INTO schema_version(version) VALUES (2)`,
			} {
				if _, err := tx.Exec(stmt); err != nil {
					return fmt.Errorf("迁移至数据库版本 2 失败: %w", err)
				}
			}
		}
		if v > 2 {
			return errors.New("数据库版本高于程序支持的版本")
		}
		return nil
	})
}

// formatTime / parseTime 统一时间序列化（RFC3339）
func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// migrateNodeNames retains the first occurrence of each old display name so
// existing rules keep resolving to it. Later duplicates get a unique suffix.
func migrateNodeNames(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT id, name FROM nodes ORDER BY id")
	if err != nil {
		return err
	}
	type nodeName struct {
		id       int64
		original string
	}
	var nodes []nodeName
	existing := make(map[string]bool)
	for rows.Next() {
		var node nodeName
		if err := rows.Scan(&node.id, &node.original); err != nil {
			rows.Close()
			return err
		}
		nodes = append(nodes, node)
		existing[node.original] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	used := make(map[string]bool)
	for _, node := range nodes {
		name := strings.TrimSpace(strings.NewReplacer(",", "，", "\r", " ", "\n", " ").Replace(node.original))
		if name == "" || len(name) > 256 || ReservedNodeName(name) {
			name = fmt.Sprintf("节点 %d", node.id)
		}
		if used[name] || name != node.original && existing[name] {
			base := fmt.Sprintf("节点 %d · %s", node.id, name)
			if len(base) > 256 {
				base = fmt.Sprintf("节点 %d", node.id)
			}
			name = base
			for suffix := 2; existing[name] || used[name]; suffix++ {
				name = fmt.Sprintf("%s (%d)", base, suffix)
			}
		}
		used[name] = true
		if name != node.original {
			if _, err := tx.Exec("UPDATE nodes SET name=? WHERE id=?", name, node.id); err != nil {
				return err
			}
		}
	}
	return nil
}
