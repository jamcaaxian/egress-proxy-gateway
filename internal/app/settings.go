package app

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/balancer"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/config"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// Settings 系统设置（FR-ADM-08）。默认值来自 config.yaml，
// 管理端保存后持久化到 settings 表（key=system），覆盖默认值。
type Settings struct {
	Alpha                 float64  `json:"alpha"`
	Beta                  float64  `json:"beta"`
	Gamma                 float64  `json:"gamma"`
	SwitchCooldownSeconds int      `json:"switchCooldownSeconds"`
	HealthIntervalSeconds int      `json:"healthIntervalSeconds"`
	HealthTimeoutSeconds  int      `json:"healthTimeoutSeconds"`
	FailThreshold         int      `json:"failThreshold"`
	HealthURL             string   `json:"healthUrl"`    // 健康检查目标（与 mihomo url-test 对齐）
	ProbeTargets          []string `json:"probeTargets"` // 出口 IP 探测目标（多目标轮换）
	TestTargets           []string `json:"testTargets"`
	AutoUpdateMinutes     int      `json:"autoUpdateMinutes"`
	SessionExpireHours    int      `json:"sessionExpireHours"`
	LogRetentionDays      int      `json:"logRetentionDays"`
	Fallback              string   `json:"fallback"`
	RebalanceEnabled      bool     `json:"rebalanceEnabled"`
}

const settingsKey = "system"

// loadSettings 从 DB 加载设置（不存在时使用配置默认值）
func loadSettings(store *db.Store, cfg *config.Config) (*Settings, error) {
	s := &Settings{
		Alpha:                 cfg.Balancer.Alpha,
		Beta:                  cfg.Balancer.Beta,
		Gamma:                 cfg.Balancer.Gamma,
		SwitchCooldownSeconds: cfg.Balancer.SwitchCooldownSeconds,
		HealthIntervalSeconds: cfg.Health.IntervalSeconds,
		HealthTimeoutSeconds:  cfg.Health.TimeoutSeconds,
		FailThreshold:         cfg.Health.FailThreshold,
		HealthURL:             "http://www.gstatic.com/generate_204",
		ProbeTargets:          cfg.Health.ProbeTargets,
		TestTargets:           cfg.Health.TestTargets,
		AutoUpdateMinutes:     cfg.Subscription.AutoUpdateMinutes,
		SessionExpireHours:    cfg.Session.ExpireHours,
		LogRetentionDays:      cfg.Log.RetentionDays,
		Fallback:              "GLOBAL",
	}
	raw, err := store.GetSetting(settingsKey)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return s, nil
	}
	if err := json.Unmarshal(raw, s); err != nil {
		return nil, fmt.Errorf("系统设置解析失败: %w", err)
	}
	return s, nil
}

// Save 持久化设置
func (s *Settings) Save(store *db.Store) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return store.SetSetting(settingsKey, raw)
}

// applySettingsToBalancer 将设置同步到分配器
func (s *Service) applySettingsToBalancer() {
	s.balancer.SetOptions(balancer.Options{
		Alpha: s.settings.Alpha,
		Beta:  s.settings.Beta,
		Gamma: s.settings.Gamma,
	})
}

// UpdateSettings 保存新设置并即时生效
func (s *Service) UpdateSettings(ns *Settings) error {
	if err := ns.Save(s.store); err != nil {
		return err
	}
	s.settings = ns
	s.applySettingsToBalancer()
	s.audit.Info("admin", "settings_update", "系统设置已更新")
	return nil
}

// settingsTick 返回当前健康检查间隔（动态可调）
func (s *Service) healthInterval() time.Duration {
	if s.settings.HealthIntervalSeconds <= 0 {
		return 10 * time.Second
	}
	return time.Duration(s.settings.HealthIntervalSeconds) * time.Second
}
