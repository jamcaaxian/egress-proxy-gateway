// Package kernel 封装 mihomo（Clash Meta）内核的进程内嵌。
//
// 依据调研结论（docs/research/tech-route-research.md）：
//   - 启动走 hub.Parse（库化入口），并开启 route.SetEmbedMode(true)——
//     该模式下 HTTP PUT/PATCH /configs 与 /restart 被禁用，热重载必须走进程内
//     executor.ApplyConfig。
//   - 实时监控直接读进程内 statistic 快照，不经 HTTP。
//   - 不照抄 mihomo main.go 中对 net.DefaultResolver 的防御性改写。
package kernel

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/hub/route"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

// ConnInfo 单条连接的监控快照
type ConnInfo struct {
	ID          string    `json:"id"`
	SourceIP    string    `json:"sourceIP"`
	SourcePort  uint16    `json:"sourcePort"`
	DestHost    string    `json:"destHost"`
	DestPort    uint16    `json:"destPort"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	Start       time.Time `json:"start"`
	Rule        string    `json:"rule"`
	RulePayload string    `json:"rulePayload"`
	Chains      []string  `json:"chains"`
}

// Snapshot 连接与流量快照
type Snapshot struct {
	UploadTotal   int64      `json:"uploadTotal"`
	DownloadTotal int64      `json:"downloadTotal"`
	Connections   []ConnInfo `json:"connections"`
}

// Kernel mihomo 内核进程内封装
type Kernel struct {
	mu         sync.Mutex
	started    bool
	controller string
	secret     string
	homeDir    string
	logEntries chan string // mihomo 日志转发通道（缓冲，消费者为空则丢弃）
}

// New 创建内核封装。homeDir 为 mihomo 数据目录（cache.db、geo 文件等落盘位置）。
func New(controllerAddr, secret, homeDir string) *Kernel {
	return &Kernel{
		controller: controllerAddr,
		secret:     secret,
		homeDir:    homeDir,
		logEntries: make(chan string, 256),
	}
}

// Start 用给定 Clash YAML 配置启动内核。
// 首次启动等价于 mihomo 官方 main.go 的 hub.Parse 路径。
func (k *Kernel) Start(configYAML []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.started {
		return fmt.Errorf("内核已启动")
	}
	route.SetEmbedMode(true)
	// 将 mihomo 的 cache.db / geo 等数据重定向到我们自己的 data 目录，
	// 避免写入用户主目录 ~/.config/mihomo
	if k.homeDir != "" {
		C.SetHomeDir(k.homeDir)
	}
	k.forwardLogs()
	if err := hub.Parse(configYAML,
		hub.WithExternalController(k.controller),
		hub.WithSecret(k.secret),
	); err != nil {
		return fmt.Errorf("内核启动失败: %w", err)
	}
	k.started = true
	return nil
}

// Apply 热重载：先解析校验，再进程内应用。
// force=false 不重建监听器（存量连接不断）；端口/监听参数变更时用 force=true。
func (k *Kernel) Apply(configYAML []byte, force bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.started {
		return fmt.Errorf("内核未启动")
	}
	if _, err := executor.ParseWithBytes(configYAML); err != nil {
		return fmt.Errorf("配置解析失败: %w", err)
	}
	cfg, err := executor.ParseWithBytes(configYAML)
	if err != nil {
		return fmt.Errorf("配置解析失败: %w", err)
	}
	executor.ApplyConfig(cfg, force)
	return nil
}

// Validate 仅校验配置（不应用）。供规则/配置保存前的预校验。
func (k *Kernel) Validate(configYAML []byte) error {
	_, err := executor.ParseWithBytes(configYAML)
	return err
}

// Stop 优雅关闭内核
func (k *Kernel) Stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.started {
		return
	}
	executor.Shutdown()
	k.started = false
}

// Started 是否已启动
func (k *Kernel) Started() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.started
}

// forwardLogs 将 mihomo 日志转发到 logEntries（非阻塞）
func (k *Kernel) forwardLogs() {
	sub := log.Subscribe()
	go func() {
		for ev := range sub {
			select {
			case k.logEntries <- fmt.Sprintf("%s %s", strings.ToUpper(ev.Type()), ev.Payload):
			default:
			}
		}
	}()
}

// LogEntries 返回日志转发通道（只读）
func (k *Kernel) LogEntries() <-chan string { return k.logEntries }

// DialViaNode 通过指定节点拨号到 host:port。
// 供健康检查/出口 IP 探测使用：经具体节点建连而非按规则路由。
func (k *Kernel) DialViaNode(ctx context.Context, nodeName, host string, port uint16) (net.Conn, error) {
	proxies := tunnel.Proxies()
	p, ok := proxies[nodeName]
	if !ok {
		return nil, fmt.Errorf("节点 %s 不在内核代理表中", nodeName)
	}
	meta := &C.Metadata{
		NetWork: C.TCP,
		Type:    C.HTTP,
		Host:    host,
		DstPort: port,
	}
	return p.DialContext(ctx, meta)
}

// ProbeNode 经指定节点探测目标 URL，返回延迟(ms)与出口 IP。
// 出口 IP 从响应体解析：支持裸 IP 文本与 {"ip":"..."} JSON。
func (k *Kernel) ProbeNode(ctx context.Context, nodeName, probeURL string, timeout time.Duration) (latencyMS int, exitIP string, err error) {
	u, err := url.Parse(probeURL)
	if err != nil {
		return 0, "", fmt.Errorf("探测目标非法: %w", err)
	}
	host := u.Hostname()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, portStr, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			p, err := strconv.Atoi(portStr)
			if err != nil {
				return nil, err
			}
			return k.DialViaNode(ctx, nodeName, host, uint16(p))
		},
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives: true,
	}
	client := &http.Client{Transport: transport}
	defer client.CloseIdleConnections()

	start := time.Now()
	resp, err := client.Do((&http.Request{
		Method: http.MethodGet,
		URL:    u,
		Header: http.Header{"User-Agent": []string{"gateway-probe/1.0"}},
	}).WithContext(ctx))
	if err != nil {
		return 0, "", fmt.Errorf("经节点 %s 探测失败: %w", nodeName, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	latencyMS = int(time.Since(start) / time.Millisecond)
	if err != nil {
		return latencyMS, "", err
	}
	if resp.StatusCode >= 400 {
		return latencyMS, "", fmt.Errorf("探测目标返回状态 %d", resp.StatusCode)
	}
	// 出口 IP 尽力解析：探测目标若为 204/纯连通性目标（如 gstatic generate_204）
	// 响应体不含 IP，此时不视为错误，仅返回空串（连通性判定只看状态码）。
	return latencyMS, parseExitIP(body), nil
}

// Snapshot 读取进程内连接与流量快照
func (k *Kernel) Snapshot() *Snapshot {
	if !k.Started() {
		return &Snapshot{}
	}
	stat := statistic.DefaultManager.Snapshot()
	snap := &Snapshot{
		UploadTotal:   stat.UploadTotal,
		DownloadTotal: stat.DownloadTotal,
		Connections:   make([]ConnInfo, 0, len(stat.Connections)),
	}
	for _, c := range stat.Connections {
		ci := ConnInfo{
			ID:          c.UUID.String(),
			Upload:      c.UploadTotal.Load(),
			Download:    c.DownloadTotal.Load(),
			Start:       c.Start,
			Rule:        c.Rule,
			RulePayload: c.RulePayload,
			Chains:      c.Chain,
		}
		if m := c.Metadata; m != nil {
			ci.SourceIP = m.SrcIP.String()
			ci.SourcePort = m.SrcPort
			ci.DestPort = m.DstPort
			if m.Host != "" {
				ci.DestHost = m.Host
			} else {
				ci.DestHost = m.DstIP.String()
			}
		}
		snap.Connections = append(snap.Connections, ci)
	}
	return snap
}

// TrafficNow 当前每秒上下行速率（字节/秒）
func (k *Kernel) TrafficNow() (up, down int64) {
	if !k.Started() {
		return 0, 0
	}
	return statistic.DefaultManager.Now()
}

// TrafficTotal 累计上下行流量
func (k *Kernel) TrafficTotal() (up, down int64) {
	if !k.Started() {
		return 0, 0
	}
	return statistic.DefaultManager.Total()
}

// NodeNames 内核代理表中的节点名列表
func (k *Kernel) NodeNames() []string {
	names := make([]string, 0, len(tunnel.Proxies()))
	for name := range tunnel.Proxies() {
		names = append(names, name)
	}
	return names
}

// parseExitIP 从探测响应体提取 IP
func parseExitIP(body []byte) string {
	s := strings.TrimSpace(string(body))
	var v struct {
		IP string `json:"ip"`
	}
	if err := json.Unmarshal(body, &v); err == nil && net.ParseIP(strings.TrimSpace(v.IP)) != nil {
		return strings.TrimSpace(v.IP)
	}
	if ip := net.ParseIP(s); ip != nil {
		return s
	}
	return ""
}
