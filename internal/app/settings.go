package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/netpolicy"
)

// Settings is validated before publication and kept immutable by the service.
type Settings struct {
	Alpha                 float64  `json:"alpha"`
	Beta                  float64  `json:"beta"`
	Gamma                 float64  `json:"gamma"`
	SwitchCooldownSeconds int      `json:"switchCooldownSeconds"`
	HealthIntervalSeconds int      `json:"healthIntervalSeconds"`
	HealthTimeoutSeconds  int      `json:"healthTimeoutSeconds"`
	FailThreshold         int      `json:"failThreshold"`
	HealthURL             string   `json:"healthUrl"`
	ProbeTargets          []string `json:"probeTargets"`
	TestTargets           []string `json:"testTargets"`
	AutoUpdateMinutes     int      `json:"autoUpdateMinutes"`
	SessionExpireHours    int      `json:"sessionExpireHours"`
	LogRetentionDays      int      `json:"logRetentionDays"`
	Fallback              string   `json:"fallback"`
}

const settingsKey = "system"

func defaultSettings(c *config.Config) Settings {
	return Settings{
		Alpha: c.Balancer.Alpha, Beta: c.Balancer.Beta, Gamma: c.Balancer.Gamma,
		SwitchCooldownSeconds: c.Balancer.SwitchCooldownSeconds,
		HealthIntervalSeconds: c.Health.IntervalSeconds, HealthTimeoutSeconds: c.Health.TimeoutSeconds,
		FailThreshold: c.Health.FailThreshold, HealthURL: c.Health.HealthURL,
		ProbeTargets:      append([]string{}, c.Health.ProbeTargets...),
		TestTargets:       append([]string{}, c.Health.TestTargets...),
		AutoUpdateMinutes: c.Subscription.AutoUpdateMinutes, SessionExpireHours: c.Session.ExpireHours,
		LogRetentionDays: c.Log.RetentionDays, Fallback: "GLOBAL",
	}
}

func (s Settings) validate(allowHTTP bool) error {
	for _, weight := range []float64{s.Alpha, s.Beta, s.Gamma} {
		if math.IsNaN(weight) || weight < 0 || weight > 10 {
			return errors.New("评分权重必须在 0 到 10 之间")
		}
	}
	if s.Alpha+s.Beta+s.Gamma == 0 {
		return errors.New("至少需要一个非零评分权重")
	}
	for _, field := range []struct {
		name            string
		value, min, max int
	}{
		{"切换冷却", s.SwitchCooldownSeconds, 0, 3600},
		{"健康检查间隔", s.HealthIntervalSeconds, 1, 3600},
		{"健康检查超时", s.HealthTimeoutSeconds, 1, 30},
		{"故障阈值", s.FailThreshold, 1, 20},
		{"订阅更新间隔", s.AutoUpdateMinutes, 1, 10080},
		{"员工会话有效期", s.SessionExpireHours, 1, 8760},
		{"日志保留天数", s.LogRetentionDays, 1, 3650},
	} {
		if field.value < field.min || field.value > field.max {
			return fmt.Errorf("%s必须在 %d 到 %d 之间", field.name, field.min, field.max)
		}
	}
	switch s.Fallback {
	case "GLOBAL", "DIRECT", "REJECT":
	default:
		return errors.New("兜底策略无效")
	}
	if len(s.ProbeTargets) > 8 || len(s.TestTargets) > 8 {
		return errors.New("每组探测地址最多允许 8 个")
	}
	addresses := append([]string{s.HealthURL}, s.ProbeTargets...)
	addresses = append(addresses, s.TestTargets...)
	for _, address := range addresses {
		if _, err := netpolicy.ValidateURL(address, allowHTTP, nil); err != nil {
			return fmt.Errorf("探测地址无效: %w", err)
		}
	}
	return nil
}

func loadSettings(store *db.Store, cfg *config.Config) (Settings, error) {
	defaults := defaultSettings(cfg)
	if err := defaults.validate(cfg.Outbound.AllowHTTP); err != nil {
		return Settings{}, fmt.Errorf("启动设置无效: %w", err)
	}
	raw, err := store.GetSetting(settingsKey)
	if err != nil {
		return Settings{}, err
	}
	if raw != nil {
		saved := defaultSettings(cfg)
		err := json.Unmarshal(raw, &saved)
		// The old default was an HTTP probe even for HTTPS-only deployments.
		if saved.HealthURL == "http://www.gstatic.com/generate_204" {
			saved.HealthURL = "https://www.gstatic.com/generate_204"
		}
		if err == nil {
			err = saved.validate(cfg.Outbound.AllowHTTP)
		}
		if err == nil {
			return saved, nil
		}
		_ = store.AddAuditLog("warn", "system", "settings_load", "旧版系统设置无效，已载入配置文件中的默认值", "warning")
	}
	return defaults, nil
}

func (s *Service) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.settings.clone()
}

func (s Settings) clone() Settings {
	s.ProbeTargets = append([]string{}, s.ProbeTargets...)
	s.TestTargets = append([]string{}, s.TestTargets...)
	return s
}

func (s *Service) UpdateSettings(ctx context.Context, actor string, change func(*Settings) error) error {
	if err := s.saveSettings(ctx, change); err != nil {
		return err
	}
	s.audit.Info(actor, "settings_update", "系统设置已生效")
	signal(s.healthWake)
	signal(s.exitWake)
	signal(s.subWake)
	return nil
}

func (s *Service) saveSettings(ctx context.Context, change func(*Settings) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ns := s.state.settings.clone()
	if err := change(&ns); err != nil {
		return err
	}
	if err := ns.validate(s.cfg.Outbound.AllowHTTP); err != nil {
		return err
	}
	data, err := json.Marshal(ns)
	if err != nil {
		return err
	}
	return s.applyLocked(ctx, &ns, func(tx *db.Store) error {
		return tx.SetSetting(settingsKey, data)
	})
}

func (s Settings) timeout() time.Duration {
	return time.Duration(s.HealthTimeoutSeconds) * time.Second
}
