// Package config 负责加载 config.yaml 并提供默认值。
// 所有字段均有默认值，缺失时回退到默认配置。
package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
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
	Outbound     OutboundConfig     `yaml:"outbound"`
}

type ServerConfig struct {
	Listen            string   `yaml:"listen"`
	WebPort           int      `yaml:"web_port"`
	HTTPSEnabled      bool     `yaml:"https_enabled"`
	CertFile          string   `yaml:"cert_file"`
	KeyFile           string   `yaml:"key_file"`
	CertNames         []string `yaml:"cert_names"`
	AdminCIDRs        []string `yaml:"admin_cidrs"`
	TrustedProxyCIDRs []string `yaml:"trusted_proxy_cidrs"`
}

type ProxyConfig struct {
	Listen        string   `yaml:"listen"`
	Port          int      `yaml:"port"`
	ClientCIDRs   []string `yaml:"client_cidrs"`
	DirectCIDRs   []string `yaml:"direct_cidrs"`
	PublicAddress string   `yaml:"public_address"`
	AllowUDP      bool     `yaml:"allow_udp"`
	Username      string   `yaml:"username"`
	Password      string   `yaml:"password"`
	// Accepted when loading pre-existing configurations. The gateway uses in-process APIs.
	ControllerAddr   string `yaml:"controller_addr"`
	ControllerSecret string `yaml:"controller_secret"`
}

type OutboundConfig struct {
	AllowHTTP         bool     `yaml:"allow_http"`
	PrivateCIDRs      []string `yaml:"private_cidrs"`
	SubscriptionHosts []string `yaml:"subscription_hosts"`
}

type AdminConfig struct {
	InitialUsername string `yaml:"initial_username"`
	InitialPassword string `yaml:"initial_password"`
}

type BalancerConfig struct {
	Alpha                 float64 `yaml:"alpha"`
	Beta                  float64 `yaml:"beta"`
	Gamma                 float64 `yaml:"gamma"`
	SwitchCooldownSeconds int     `yaml:"switch_cooldown_seconds"`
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
	ExpireHours      int `yaml:"expire_hours"`
	AdminExpireHours int `yaml:"admin_expire_hours"`
}

type LogConfig struct {
	Level         string `yaml:"level"`
	RetentionDays int    `yaml:"retention_days"`
}

// Default 返回带默认值的配置。
func Default() *Config {
	return &Config{
		Server: ServerConfig{
			Listen:     "127.0.0.1",
			WebPort:    18080,
			CertFile:   "data/cert.pem",
			KeyFile:    "data/key.pem",
			AdminCIDRs: []string{"127.0.0.0/8", "::1/128"},
		},
		Proxy: ProxyConfig{
			Listen: "127.0.0.1",
			Port:   7890,
		},
		DataDir: "data",
		Admin: AdminConfig{
			InitialUsername: "admin",
		},
		Balancer: BalancerConfig{
			Alpha:                 0.40,
			Beta:                  0.35,
			Gamma:                 0.25,
			SwitchCooldownSeconds: 30,
		},
		Health: HealthConfig{
			IntervalSeconds: 8,
			TimeoutSeconds:  4,
			FailThreshold:   3,
			HealthURL:       "https://www.gstatic.com/generate_204",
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
		Session:      SessionConfig{ExpireHours: 24, AdminExpireHours: 8},
		Log:          LogConfig{Level: "info", RetentionDays: 30},
	}
}

// Load loads an explicit configuration. File paths are relative to that file.
func Load(path string) (*Config, error) {
	cfg := Default()
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	defer file.Close()
	const maxConfigBytes = 256 << 10
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigBytes {
		return nil, errors.New("配置文件必须为不超过 256 KiB 的普通文件")
	}
	decoder := yaml.NewDecoder(io.LimitReader(file, maxConfigBytes))
	decoder.KnownFields(true)
	if err := decoder.Decode(cfg); err != nil {
		return nil, fmt.Errorf("解析配置文件 %s 失败，请检查 YAML 和字段名称", path)
	}
	if !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return nil, errors.New("配置文件只允许包含一份 YAML 文档")
	}
	base := filepath.Dir(path)
	takeAbsolutePath := func(value string) string {
		if value == "" || filepath.IsAbs(value) {
			return value
		}
		return filepath.Join(base, value)
	}
	cfg.DataDir = takeAbsolutePath(cfg.DataDir)
	cfg.Server.CertFile = takeAbsolutePath(cfg.Server.CertFile)
	cfg.Server.KeyFile = takeAbsolutePath(cfg.Server.KeyFile)
	if password, ok := os.LookupEnv("EGRESS_GATEWAY_ADMIN_PASSWORD"); ok {
		cfg.Admin.InitialPassword = password
	}
	if password, ok := os.LookupEnv("EGRESS_GATEWAY_PROXY_PASSWORD"); ok {
		cfg.Proxy.Password = password
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	webIP, webErr := netip.ParseAddr(c.Server.Listen)
	proxyIP, proxyErr := netip.ParseAddr(c.Proxy.Listen)
	if webErr != nil || proxyErr != nil {
		return errors.New("server.listen 与 proxy.listen 必须为有效 IP 地址")
	}
	if !validPort(c.Server.WebPort) || !validPort(c.Proxy.Port) {
		return errors.New("Web 与代理端口必须在 1 到 65535 之间")
	}
	if !webIP.IsLoopback() && !c.Server.HTTPSEnabled {
		return errors.New("Web 监听非回环地址时必须启用 HTTPS")
	}
	if c.Server.HTTPSEnabled && (c.Server.CertFile == "" || c.Server.KeyFile == "" || c.Server.CertFile == c.Server.KeyFile) {
		return errors.New("HTTPS 需要独立的证书和密钥文件")
	}
	if !proxyIP.IsLoopback() && len(c.Proxy.ClientCIDRs) == 0 {
		return errors.New("代理监听非回环地址时必须配置 proxy.client_cidrs")
	}
	for _, values := range [][]string{c.Proxy.ClientCIDRs, c.Proxy.DirectCIDRs, c.Server.AdminCIDRs, c.Server.TrustedProxyCIDRs, c.Outbound.PrivateCIDRs} {
		for _, value := range values {
			prefix, err := netip.ParsePrefix(value)
			if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() {
				return fmt.Errorf("无效或过宽的 CIDR %q", value)
			}
		}
	}
	if (c.Proxy.Username == "") != (c.Proxy.Password == "") ||
		len(c.Proxy.Username) > 255 || len(c.Proxy.Password) > 255 {
		return errors.New("代理用户名和密码必须成对设置且分别不超过 255 字节")
	}
	if c.Proxy.PublicAddress != "" && !ValidHost(c.Proxy.PublicAddress) {
		return errors.New("proxy.public_address 必须为 IP 地址或主机名")
	}
	if proxyIP.IsUnspecified() && c.Proxy.PublicAddress == "" {
		return errors.New("代理监听通配地址时必须设置 proxy.public_address")
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return errors.New("data_dir 不能为空")
	}
	if c.Session.AdminExpireHours < 1 || c.Session.AdminExpireHours > 24 {
		return errors.New("session.admin_expire_hours 必须在 1 到 24 之间")
	}
	for _, host := range append(append([]string{}, c.Server.CertNames...), c.Outbound.SubscriptionHosts...) {
		if !ValidHost(host) {
			return errors.New("证书 SAN 和订阅白名单只支持 IP 地址或完整主机名")
		}
	}
	switch c.Log.Level {
	case "debug", "info", "warning", "error", "silent":
	default:
		return errors.New("无效的 log.level")
	}
	return nil
}

func validPort(port int) bool { return port >= 1 && port <= 65535 }

func ValidHost(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Zone() == ""
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 || host == "" {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		if strings.IndexFunc(label, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-')
		}) >= 0 {
			return false
		}
	}
	return true
}

func (c *Config) AdvertisedProxyHost() string {
	if c.Proxy.PublicAddress != "" {
		return c.Proxy.PublicAddress
	}
	return c.Proxy.Listen
}

func InPrefixes(address netip.Addr, prefixes []string) bool {
	for _, value := range prefixes {
		if prefix, err := netip.ParsePrefix(value); err == nil && prefix.Contains(address.Unmap()) {
			return true
		}
	}
	return false
}

func RemoteIP(address string) netip.Addr {
	if host, _, err := net.SplitHostPort(address); err == nil {
		address = host
	}
	ip, _ := netip.ParseAddr(address)
	return ip.WithZone("").Unmap()
}
