// Package config 负责加载 config.yaml 并提供默认值。
// 所有字段均有默认值，缺失时回退到默认配置。
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config 网关总配置，字段与 config.yaml.example 一一对应。
type Config struct {
	Server       ServerConfig       `yaml:"server"`
	Proxy        ProxyConfig        `yaml:"proxy"`
	DataDir      string             `yaml:"data_dir"`
	Admin        AdminConfig        `yaml:"admin"`
	Balancer     BalancerConfig     `yaml:"balancer"`
	Health       HealthConfig       `yaml:"health"`
	Subscription SubscriptionConfig `yaml:"subscription"`
	Session      SessionConfig      `yaml:"session"`
	Log          LogConfig          `yaml:"log"`
}

type ServerConfig struct {
	Listen       string `yaml:"listen"`
	WebPort      int    `yaml:"web_port"`
	HTTPSEnabled bool   `yaml:"https_enabled"`
	CertFile     string `yaml:"cert_file"`
	KeyFile      string `yaml:"key_file"`
}

type ProxyConfig struct {
	Port              int    `yaml:"port"`
	ControllerAddr    string `yaml:"controller_addr"`
	ControllerSecret  string `yaml:"controller_secret"`
}

type AdminConfig struct {
	InitialUsername string `yaml:"initial_username"`
	InitialPassword string `yaml:"initial_password"`
}

type BalancerConfig struct {
	Alpha                  float64 `yaml:"alpha"`
	Beta                   float64 `yaml:"beta"`
	Gamma                  float64 `yaml:"gamma"`
	SwitchCooldownSeconds  int     `yaml:"switch_cooldown_seconds"`
}

type HealthConfig struct {
	IntervalSeconds int      `yaml:"interval_seconds"`
	TimeoutSeconds  int      `yaml:"timeout_seconds"`
	FailThreshold   int      `yaml:"fail_threshold"`
	HealthURL       string   `yaml:"health_url"`
	ProbeTargets    []string `yaml:"probe_targets"`
	TestTargets     []string `yaml:"test_targets"`
}

type SubscriptionConfig struct {
	AutoUpdateMinutes int `yaml:"auto_update_minutes"`
}

type SessionConfig struct {
	ExpireHours int `yaml:"expire_hours"`
}

type LogConfig struct {
	Level         string `yaml:"level"`
	RetentionDays int    `yaml:"retention_days"`
}

// Default 返回带默认值的配置。
func Default() *Config {
	return &Config{
		Server: ServerConfig{
			Listen:  "0.0.0.0",
			WebPort: 80,
			CertFile: "data/cert.pem",
			KeyFile:  "data/key.pem",
		},
		Proxy: ProxyConfig{
			Port:             7890,
			ControllerAddr:   "127.0.0.1:9090",
			ControllerSecret: "change-me",
		},
		DataDir: "data",
		Admin: AdminConfig{
			InitialUsername: "admin",
			InitialPassword: "admin123",
		},
		Balancer: BalancerConfig{
			Alpha:                 0.40,
			Beta:                  0.35,
			Gamma:                 0.25,
			SwitchCooldownSeconds: 30,
		},
		Health: HealthConfig{
			IntervalSeconds: 10,
			TimeoutSeconds:  5,
			FailThreshold:   3,
			ProbeTargets: []string{
				"https://api.ipify.org?format=json",
				"https://ifconfig.me/ip",
				"https://ipinfo.io/ip",
			},
			TestTargets: []string{
				"https://www.google.com",
				"https://github.com",
				"https://www.youtube.com",
			},
		},
		Subscription: SubscriptionConfig{AutoUpdateMinutes: 360},
		Session:      SessionConfig{ExpireHours: 24},
		Log:          LogConfig{Level: "info", RetentionDays: 30},
	}
}

// Load 从 path 读取 YAML 配置；文件不存在时返回默认配置。
// 注意：YAML 反序列化会覆盖同名字段，未出现字段保持默认值。
func Load(path string) (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}
	return cfg, nil
}
