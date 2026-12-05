// Package audit 提供审计日志写入（对应 PRD FR-ADM-09 / FR-CORE-07）。
package audit

import (
	"log"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
)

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
	l.write("info", actor, action, detail, "success")
}

// Warn 记录 warn 级审计事件
func (l *Logger) Warn(actor, action, detail string) {
	l.write("warn", actor, action, detail, "warning")
}

// Fail 记录失败审计事件
func (l *Logger) Fail(actor, action, detail string) {
	l.write("error", actor, action, detail, "failed")
}

func (l *Logger) write(level, actor, action, detail, result string) {
	if err := l.store.AddAuditLog(level, actor, action, detail, result); err != nil {
		log.Printf("审计事件 %s 写入失败: %v", action, err)
	}
}
