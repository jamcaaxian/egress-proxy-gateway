package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store SQLite 存储层：读操作直接使用连接池；
// 写操作全部串行通过单写者队列执行，避免 SQLite 写锁冲突。
type Store struct {
	db *sql.DB
	wq chan writeJob
}

// writeJob 一个写事务任务（由 Exec 构造，负责事务提交）
type writeJob func() error

// Open 打开（必要时创建）数据库并执行迁移。
// dataDir 存放 gateway.db。
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	path := filepath.Join(dataDir, "gateway.db")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", path)
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	raw.SetMaxOpenConns(8)
	s := &Store{db: raw, wq: make(chan writeJob, 256)}
	go s.writerLoop()
	if err := s.migrate(); err != nil {
		raw.Close()
		return nil, err
	}
	return s, nil
}

// writerLoop 单写者：串行消费写任务
func (s *Store) writerLoop() {
	for job := range s.wq {
		if err := job(); err != nil {
			fmt.Fprintf(os.Stderr, "[db] write job error: %v\n", err)
		}
	}
}

// Exec 提交一个写事务任务（串行执行）。
// 注意：done 信号在事务提交之后才发出，保证调用方读到的是已提交数据。
func (s *Store) Exec(fn func(tx *sql.Tx) error) error {
	done := make(chan error, 1)
	s.wq <- func() error {
		tx, err := s.db.Begin()
		if err != nil {
			done <- err
			return err
		}
		if err := fn(tx); err != nil {
			_ = tx.Rollback()
			done <- err
			return err
		}
		if err := tx.Commit(); err != nil {
			done <- err
			return err
		}
		done <- nil
		return nil
	}
	return <-done
}

// DB 返回底层连接（只读查询使用）
func (s *Store) DB() *sql.DB { return s.db }

// Close 关闭数据库
func (s *Store) Close() error {
	close(s.wq)
	return s.db.Close()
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
		// 当前 schema 版本为 1
		if v < 1 {
			if _, err := tx.Exec(`INSERT INTO schema_version(version) VALUES (1)`); err != nil {
				return err
			}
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
