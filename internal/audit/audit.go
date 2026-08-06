// Package audit 提供审计日志写入（对应 PRD FR-ADM-09 / FR-CORE-07）。
package audit

import "github.com/jamcaaxian/intranet-proxy-gateway/internal/db"

// Logger 审计日志写入器
type Logger struct {
	store *db.Store
}

// New 创建审计日志器
func New(store *db.Store) *Logger {
	return &Logger{store: store}
}

// Info 记录 info 级审计事件
func (l *Logger) Info(actor, action, detail string) {
	_ = l.store.AddAuditLog("info", actor, action, detail, "success")
}

// Warn 记录 warn 级审计事件
func (l *Logger) Warn(actor, action, detail string) {
	_ = l.store.AddAuditLog("warn", actor, action, detail, "warning")
}

// Fail 记录失败审计事件
func (l *Logger) Fail(actor, action, detail string) {
	_ = l.store.AddAuditLog("error", actor, action, detail, "failed")
}
