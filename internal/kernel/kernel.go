// Package kernel integrates mihomo's proxy adapters, connection handlers and statistics.
package kernel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/netpolicy"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	N "github.com/metacubex/mihomo/common/net"
	"github.com/metacubex/mihomo/component/auth"
	C "github.com/metacubex/mihomo/constant"
	lauth "github.com/metacubex/mihomo/listener/auth"
	lhttp "github.com/metacubex/mihomo/listener/http"
	"github.com/metacubex/mihomo/listener/socks"
	mlog "github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/rules/common"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

const dispatchName = "EGRESS-GATEWAY"

// Route selects a node for an already validated destination and normalized source.
type Route func(context.Context, *C.Metadata, bool) (C.Proxy, error)

type Kernel struct {
	cfg        config.ProxyConfig
	policy     *netpolicy.Policy
	outbound   *netpolicy.Policy
	route      Route
	tcp        net.Listener
	udp        net.PacketConn
	auth       auth.AuthStore
	running    atomic.Bool
	failures   chan error
	wg         sync.WaitGroup
	mu         sync.Mutex
	conns      map[net.Conn]struct{}
	udpClients map[netip.Addr]int
}

var activeKernel atomic.Pointer[Kernel]
var initializeTunnel sync.Once

func New(cfg config.ProxyConfig, policy, upstream *netpolicy.Policy, level string, route Route) *Kernel {
	initializeTunnel.Do(func() {
		mlog.SetLevel(mlog.LogLevelMapping[level])
		tunnel.SetMode(tunnel.Rule)
		base := outbound.NewBase(outbound.BaseOption{Name: dispatchName, Type: C.Compatible, UDP: true})
		router := adapter.NewProxy(&dispatcher{Base: base})
		tunnel.UpdateProxies(map[string]C.Proxy{
			dispatchName: router,
			"DIRECT":     Direct(),
			"REJECT":     Reject(),
		}, nil)
		tunnel.UpdateRules([]C.Rule{common.NewMatch(dispatchName)}, nil, nil)
	})
	var authenticator auth.Authenticator
	if cfg.Username != "" {
		authenticator = auth.NewAuthenticator([]auth.AuthUser{{User: cfg.Username, Pass: cfg.Password}})
	}
	return &Kernel{cfg: cfg, policy: policy, outbound: upstream, route: route,
		auth: lauth.NewAuthStore(authenticator), failures: make(chan error, 1),
		conns: make(map[net.Conn]struct{}), udpClients: make(map[netip.Addr]int)}
}

var directProxy = adapter.NewProxy(outbound.NewDirect())
var rejectProxy = adapter.NewProxy(outbound.NewReject())

func Direct() C.Proxy { return directProxy }
func Reject() C.Proxy { return rejectProxy }

// CompileNode parses an adapter in isolation. Runtime changes publish new
// routing state while mihomo's global listener and resolver config stay fixed.
func (k *Kernel) CompileNode(n *db.Node) (C.Proxy, error) {
	params, err := db.NodeParams(n)
	if err != nil {
		return nil, fmt.Errorf("节点 %q 参数不是有效 JSON", n.Name)
	}
	if params == nil {
		params = map[string]any{}
	}
	switch n.Protocol {
	case "ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "socks5", "http",
		"tuic", "ssh", "anytls", "snell", "wireguard", "mieru", "sudoku", "shadowquic", "trusttunnel", "masque":
	default:
		return nil, fmt.Errorf("节点 %q 的协议不受支持", n.Name)
	}
	if _, err := netip.ParseAddr(n.Server); err == nil && !k.outbound.Allowed(config.RemoteIP(n.Server)) {
		return nil, fmt.Errorf("节点 %q 的服务器地址受出站策略限制", n.Name)
	}
	params["name"], params["type"], params["server"], params["port"] = n.Name, n.Protocol, n.Server, n.Port
	if value, ok := params["dialer-proxy"]; ok && value != "" && value != nil {
		return nil, fmt.Errorf("节点 %q 使用了网关不支持的独立链式拨号配置", n.Name)
	}
	delete(params, "dialer-proxy")
	proxy, err := adapter.ParseProxy(params, adapter.WithDialerForAPI(k.outbound))
	if err != nil {
		return nil, fmt.Errorf("节点 %q 的 %s 参数无效", n.Name, n.Protocol)
	}
	return proxy, nil
}

func (k *Kernel) Start() error {
	address := net.JoinHostPort(k.cfg.Listen, fmt.Sprint(k.cfg.Port))
	tcp, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("监听代理 TCP 失败: %w", err)
	}
	if !activeKernel.CompareAndSwap(nil, k) {
		_ = tcp.Close()
		return errors.New("代理内核已启动")
	}
	if k.cfg.AllowUDP {
		udp, err := net.ListenPacket("udp", tcp.Addr().String())
		if err != nil {
			_ = tcp.Close()
			activeKernel.CompareAndSwap(k, nil)
			return fmt.Errorf("监听代理 UDP 失败: %w", err)
		}
		k.udp = udp
	}
	k.tcp = tcp
	tunnel.OnRunning()
	k.running.Store(true)
	k.wg.Go(k.accept)
	if k.udp != nil {
		k.wg.Go(k.readUDP)
	}
	return nil
}

func (k *Kernel) Accepts(ip netip.Addr) bool {
	if len(k.cfg.ClientCIDRs) == 0 {
		return ip.IsLoopback()
	}
	return config.InPrefixes(ip, k.cfg.ClientCIDRs)
}

func (k *Kernel) accept() {
	for {
		conn, err := k.tcp.Accept()
		if err != nil {
			k.listenerFailed("TCP", err)
			return
		}
		if !k.Accepts(config.RemoteIP(conn.RemoteAddr().String())) {
			_ = conn.Close()
			continue
		}
		k.mu.Lock()
		if !k.running.Load() || len(k.conns) >= 4096 {
			k.mu.Unlock()
			_ = conn.Close()
			continue
		}
		k.conns[conn] = struct{}{}
		k.mu.Unlock()
		k.wg.Go(func() { k.handle(conn) })
	}
}

func (k *Kernel) listenerFailed(network string, err error) {
	if k.running.CompareAndSwap(true, false) {
		k.failures <- fmt.Errorf("代理 %s 监听意外停止: %w", network, err)
	}
}

func (k *Kernel) Failures() <-chan error { return k.failures }

func (k *Kernel) handle(conn net.Conn) {
	defer func() {
		_ = conn.Close()
		k.mu.Lock()
		delete(k.conns, conn)
		k.mu.Unlock()
	}()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	buf := N.NewBufferedConn(conn)
	head, err := buf.Peek(1)
	if err != nil {
		return
	}
	in := inboundTunnel{k}
	switch head[0] {
	case 4:
		socks.HandleSocks4(buf, in, k.auth)
	case 5:
		k.serveSOCKS5(buf, in)
	default:
		lhttp.HandleConn(buf, in, k.auth)
	}
}

func (k *Kernel) allowedUDP(ip netip.Addr) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.running.Load() && k.udpClients[ip.Unmap()] > 0
}

func (k *Kernel) Stop() {
	if k.tcp == nil {
		return
	}
	k.running.Store(false)
	tunnel.OnSuspend()
	_ = k.tcp.Close()
	if k.udp != nil {
		_ = k.udp.Close()
	}
	k.mu.Lock()
	for conn := range k.conns {
		_ = conn.Close()
	}
	k.mu.Unlock()
	k.wg.Wait()
	for _, conn := range statistic.DefaultManager.Snapshot().Connections {
		if live := statistic.DefaultManager.Get(conn.UUID.String()); live != nil {
			_ = live.Close()
		}
	}
	activeKernel.CompareAndSwap(k, nil)
}

func (k *Kernel) Started() bool { return k.running.Load() }

type inboundTunnel struct {
	k *Kernel
}

func (i inboundTunnel) HandleTCPConn(conn net.Conn, metadata *C.Metadata) {
	if !i.k.Started() {
		_ = conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Time{})
	tunnel.Tunnel.HandleTCPConn(conn, metadata)
}

func (i inboundTunnel) HandleUDPPacket(packet C.UDPPacket, metadata *C.Metadata) {
	if !i.k.allowedUDP(metadata.SrcIP) {
		packet.Drop()
		return
	}
	tunnel.Tunnel.HandleUDPPacket(udpFlow{packet, i.k, metadata.SrcIP, metadata.RemoteAddress()}, metadata)
}

func (i inboundTunnel) NatTable() C.NatTable { return tunnel.Tunnel.NatTable() }

type dispatcher struct{ *outbound.Base }

func (*dispatcher) DialContext(ctx context.Context, meta *C.Metadata) (C.Conn, error) {
	proxy, destination, _, err := dispatch(ctx, meta)
	if err != nil {
		return nil, err
	}
	return proxy.DialContext(ctx, destination)
}

func (*dispatcher) ListenPacketContext(ctx context.Context, meta *C.Metadata) (C.PacketConn, error) {
	proxy, destination, policy, err := dispatch(ctx, meta)
	if err != nil {
		return nil, err
	}
	if !proxy.SupportUDP() {
		return nil, errors.New("所选路由不支持 UDP")
	}
	pc, err := proxy.ListenPacketContext(ctx, destination)
	if err != nil {
		return nil, err
	}
	meta.DstIP = destination.DstIP
	return &destinationPackets{PacketConn: pc, policy: policy}, nil
}

func dispatch(ctx context.Context, meta *C.Metadata) (C.Proxy, *C.Metadata, *netpolicy.Policy, error) {
	k := activeKernel.Load()
	if k == nil || !k.Started() {
		return nil, nil, nil, errors.New("代理内核未启动")
	}
	m := meta.Clone()
	m.SrcIP = m.SrcIP.WithZone("").Unmap()
	if err := resolveDestination(ctx, k.policy, m); err != nil {
		return nil, nil, nil, err
	}
	selected, err := k.route(ctx, m, k.policy.Direct(m.DstIP))
	m.Host = "" // Dial the validated address even when the client supplied a host name.
	return selected, m, k.policy, err
}

func resolveDestination(ctx context.Context, policy *netpolicy.Policy, m *C.Metadata) error {
	host := m.Host
	if host == "" {
		if !m.DstIP.IsValid() {
			return netpolicy.ErrDestination
		}
		host = m.DstIP.String()
	}
	addrs, err := policy.Resolve(ctx, host)
	if err != nil {
		return err
	}
	m.DstIP = addrs[0]
	return nil
}

type destinationPackets struct {
	C.PacketConn
	policy *netpolicy.Policy
}

func (c *destinationPackets) ResolveUDP(ctx context.Context, meta *C.Metadata) error {
	return resolveDestination(ctx, c.policy, meta)
}

func (c *destinationPackets) WriteTo(payload []byte, addr net.Addr) (int, error) {
	if addr == nil || !c.policy.Allowed(config.RemoteIP(addr.String())) {
		return 0, netpolicy.ErrDestination
	}
	return c.PacketConn.WriteTo(payload, addr)
}
