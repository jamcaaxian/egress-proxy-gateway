package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/netpolicy"
	C "github.com/metacubex/mihomo/constant"
)

type ProbeResult struct {
	LatencyMS int
	Status    int
	ExitIP    string
}

// Probe uses the real requested host on each redirect, retains normal TLS
// verification and dials only policy-approved IPs.
func Probe(ctx context.Context, proxy C.Proxy, policy *netpolicy.Policy, rawURL string, timeout time.Duration, allowHTTP bool) (ProbeResult, error) {
	var result ProbeResult
	u, err := netpolicy.ValidateURL(rawURL, allowHTTP, nil)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	transport := &http.Transport{
		DisableKeepAlives:      true,
		DialContext:            policy.DialContext,
		MaxResponseHeaderBytes: 64 << 10,
	}
	if proxy != nil {
		transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			host, portString, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			port, err := strconv.ParseUint(portString, 10, 16)
			if err != nil || port == 0 {
				return nil, netpolicy.ErrDestination
			}
			meta := &C.Metadata{NetWork: C.TCP, Type: C.HTTP, Host: host, DstPort: uint16(port)}
			if err := resolveDestination(ctx, policy, meta); err != nil {
				return nil, err
			}
			meta.Host = ""
			return proxy.DialContext(ctx, meta)
		}
	}
	client := &http.Client{Transport: transport, CheckRedirect: netpolicy.Redirects(allowHTTP, nil)}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return result, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return result, errors.New("探测请求失败")
	}
	defer resp.Body.Close()
	result.LatencyMS = max(1, int(time.Since(start)/time.Millisecond))
	result.Status = resp.StatusCode
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, fmt.Errorf("探测返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return result, errors.New("读取探测响应失败")
	}
	result.ExitIP = parseExitIP(body)
	return result, nil
}

func parseExitIP(body []byte) string {
	var document struct{ IP string }
	candidate := strings.TrimSpace(string(body))
	if json.Unmarshal(body, &document) == nil {
		candidate = strings.TrimSpace(document.IP)
	}
	if ip, err := netip.ParseAddr(candidate); err == nil && ip.Zone() == "" {
		return ip.Unmap().String()
	}
	return ""
}
