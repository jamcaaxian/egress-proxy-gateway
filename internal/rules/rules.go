// Package rules 负责把「节点 + 管理员规则 + 会话分配」渲染为完整的 Clash YAML 配置，
// 供内核热重载。规则顺序遵循 PRD §4.3：
//
//	① 系统直连白名单（内网/本地）→ DIRECT
//	② 管理员规则（在线编辑）
//	③ 员工分配规则（SRC-IP-CIDR → 具体节点）
//	④ 兜底（MATCH → GLOBAL / DIRECT）
package rules

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/db"
)

// SessionRule 一条员工分配规则
type SessionRule struct {
	ClientIP string // 源 IP
	NodeName string // 分配的节点名（须与配置中 proxies 的 name 一致）
}

// Builder 规则链构建器
type Builder struct {
	MixedPort     int    // 代理监听端口
	LogLevel      string // info / debug / warning
	AllowLan      bool
	Nodes         []*db.Node // 启用的节点（生成 proxies）
	AdminRuleText string     // 管理员规则文本（rules 表中的 content）
	SessionRules  []SessionRule
	Fallback      string   // 兜底目标：GLOBAL 或 DIRECT
	GatewayIP     string   // 网关自身 IP（加入直连白名单）
	ExtraDirect   []string // 额外直连规则（如自定义内网段）
}

// Build 生成完整 Clash YAML 配置字节
func (b *Builder) Build() ([]byte, error) {
	cfg := make(map[string]any)

	cfg["mixed-port"] = b.MixedPort
	cfg["mode"] = "rule"
	if b.LogLevel == "" {
		b.LogLevel = "info"
	}
	cfg["log-level"] = b.LogLevel
	cfg["allow-lan"] = b.AllowLan
	cfg["ipv6"] = false
	// 关闭 DNS 增强，避免 fake-ip 引入额外复杂度；直连解析由系统完成
	cfg["dns"] = map[string]any{
		"enable":        false,
		"enhanced-mode": "fake-ip",
		"fake-ip-range": "198.18.0.1/16",
	}

	// proxies（零节点时为引导配置：内核可启动，待添加节点后重建）
	proxies := make([]map[string]any, 0, len(b.Nodes))
	groupMembers := make([]string, 0, len(b.Nodes)+1)
	for _, n := range b.Nodes {
		p, err := proxyEntry(n)
		if err != nil {
			return nil, err
		}
		proxies = append(proxies, p)
		groupMembers = append(groupMembers, n.Name)
	}
	cfg["proxies"] = proxies

	// 全局兜底组：url-test 自动选择延迟最低的健康节点，
	// 保证「员工规则尚未建立时的首次请求 / 未匹配流量」也能走通。
	sort.Strings(groupMembers)
	if len(groupMembers) == 0 {
		cfg["proxy-groups"] = []map[string]any{
			{"name": "GLOBAL", "type": "select", "proxies": []string{"DIRECT"}},
		}
	} else {
		cfg["proxy-groups"] = []map[string]any{
			{
				"name":      "GLOBAL",
				"type":      "url-test",
				"url":       "http://www.gstatic.com/generate_204",
				"interval":  60,
				"tolerance": 150,
				"proxies":   groupMembers,
			},
		}
	}

	// rules
	rules := []string{}
	// ① 直连白名单
	rules = append(rules, b.directWhitelist()...)
	// ② 管理员规则
	if t := strings.TrimSpace(b.AdminRuleText); t != "" {
		rules = append(rules, splitRuleLines(t)...)
	}
	// ③ 员工分配规则
	for _, sr := range b.SessionRules {
		if sr.NodeName == "" {
			continue
		}
		rules = append(rules, fmt.Sprintf("SRC-IP-CIDR,%s/32,%s", sr.ClientIP, sr.NodeName))
	}
	// ④ 兜底
	if b.Fallback == "" {
		b.Fallback = "GLOBAL"
	}
	rules = append(rules, "MATCH,"+b.Fallback)

	cfg["rules"] = rules

	return yaml.Marshal(cfg)
}

// directWhitelist ① 系统直连白名单
func (b *Builder) directWhitelist() []string {
	list := []string{
		"DOMAIN-SUFFIX,local,DIRECT",
		"DOMAIN-SUFFIX,localhost,DIRECT",
		"IP-CIDR,127.0.0.0/8,DIRECT",
		"IP-CIDR,10.0.0.0/8,DIRECT",
		"IP-CIDR,172.16.0.0/12,DIRECT",
		"IP-CIDR,192.168.0.0/16,DIRECT",
		"IP-CIDR,169.254.0.0/16,DIRECT",
	}
	if b.GatewayIP != "" {
		list = append(list, fmt.Sprintf("IP-CIDR,%s/32,DIRECT", b.GatewayIP))
	}
	list = append(list, b.ExtraDirect...)
	return list
}

// splitRuleLines 拆分管理员规则文本为行
func splitRuleLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// proxyEntry 由节点生成 Clash proxy 条目：
// params_json 存的是「去掉 name 的原始 Clash 字段」，这里合并 name 后原样回显，
// 可完整保留任意协议字段（vmess/vless/trojan/ss/hysteria2 等）。
func proxyEntry(n *db.Node) (map[string]any, error) {
	params, err := db.NodeParams(n)
	if err != nil {
		return nil, err
	}
	entry := make(map[string]any, len(params)+2)
	for k, v := range params {
		entry[k] = v
	}
	entry["name"] = n.Name
	// 协议名归一化为 Clash type
	entry["type"] = clashType(n.Protocol)
	if entry["server"] == nil {
		entry["server"] = n.Server
	}
	if entry["port"] == nil {
		entry["port"] = n.Port
	}
	return entry, nil
}

// clashType 将存储协议名映射为 Clash type
func clashType(protocol string) string {
	switch strings.ToLower(protocol) {
	case "ss", "shadowsocks":
		return "ss"
	case "vmess":
		return "vmess"
	case "vless":
		return "vless"
	case "trojan":
		return "trojan"
	case "hysteria2", "hy2":
		return "hysteria2"
	case "hysteria":
		return "hysteria"
	case "socks5", "socks":
		return "socks5"
	case "http":
		return "http"
	case "wireguard":
		return "wireguard"
	case "tuic":
		return "tuic"
	default:
		return strings.ToLower(protocol)
	}
}
