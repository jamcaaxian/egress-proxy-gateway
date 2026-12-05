// Package netpolicy checks destination addresses before dialing them.
package netpolicy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
)

var ErrDestination = errors.New("目的地址不在网关允许的范围内")

var restricted = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

type Policy struct {
	private  []string
	local    map[netip.Addr]bool
	resolver *net.Resolver
}

func New(private []string) (*Policy, error) {
	interfaces, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	local := make(map[netip.Addr]bool, len(interfaces))
	for _, address := range interfaces {
		if prefix, err := netip.ParsePrefix(address.String()); err == nil {
			local[prefix.Addr().Unmap()] = true
		}
	}
	return &Policy{private: private, local: local, resolver: net.DefaultResolver}, nil
}

func (p *Policy) Allowed(address netip.Addr) bool {
	address = address.WithZone("").Unmap()
	if !address.IsGlobalUnicast() || p.local[address] {
		return false
	}
	if config.InPrefixes(address, p.private) {
		return true
	}
	if address.IsPrivate() {
		return false
	}
	for _, prefix := range restricted {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

func (p *Policy) Direct(address netip.Addr) bool {
	return p.Allowed(address) && config.InPrefixes(address, p.private)
}

// Resolve checks all answers and returns only addresses that can be dialed.
func (p *Policy) Resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if !config.ValidHost(host) {
		return nil, ErrDestination
	}
	if address, err := netip.ParseAddr(host); err == nil {
		if !p.Allowed(address) {
			return nil, ErrDestination
		}
		return []netip.Addr{address.Unmap()}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := p.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("目的主机解析失败")
	}
	for i, address := range addrs {
		if !p.Allowed(address) {
			return nil, ErrDestination
		}
		addrs[i] = address.Unmap()
	}
	return addrs, nil
}

func (p *Policy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrDestination
	}
	addrs, err := p.Resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	var dialErr error
	for _, ip := range addrs {
		if network == "tcp4" && !ip.Is4() || network == "tcp6" && !ip.Is6() {
			continue
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		dialErr = err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if dialErr == nil {
		return nil, ErrDestination
	}
	return nil, dialErr
}

// ListenPacket implements the upstream adapter's dialer interface.
func (p *Policy) ListenPacket(ctx context.Context, network, address string, remote netip.AddrPort) (net.PacketConn, error) {
	if remote.IsValid() && !p.Allowed(remote.Addr()) {
		return nil, ErrDestination
	}
	var listener net.ListenConfig
	conn, err := listener.ListenPacket(ctx, network, address)
	if err != nil {
		return nil, err
	}
	return &guardedPackets{PacketConn: conn, policy: p}, nil
}

type guardedPackets struct {
	net.PacketConn
	policy *Policy
}

func (c *guardedPackets) WriteTo(payload []byte, target net.Addr) (int, error) {
	if target == nil || !c.policy.Allowed(config.RemoteIP(target.String())) {
		return 0, ErrDestination
	}
	return c.PacketConn.WriteTo(payload, target)
}

func ValidateURL(raw string, allowHTTP bool, hosts []string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || !u.IsAbs() || u.Opaque != "" || u.User != nil ||
		u.Fragment != "" || !config.ValidHost(u.Hostname()) || !(u.Scheme == "https" || allowHTTP && u.Scheme == "http") {
		return nil, errors.New("URL、协议或主机名无效")
	}
	if p := u.Port(); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("URL 端口无效")
		}
	}
	if len(hosts) > 0 {
		for _, host := range hosts {
			if strings.EqualFold(strings.TrimSuffix(host, "."), strings.TrimSuffix(u.Hostname(), ".")) {
				return u, nil
			}
		}
		return nil, errors.New("URL 主机未列入白名单")
	}
	return u, nil
}

func Redirects(allowHTTP bool, hosts []string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("重定向次数过多")
		}
		if len(via) != 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errors.New("禁止将 HTTPS 请求重定向到明文 HTTP")
		}
		req.Header.Del("Referer")
		_, err := ValidateURL(req.URL.String(), allowHTTP, hosts)
		return err
	}
}
