package kernel

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/netpolicy"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	C "github.com/metacubex/mihomo/constant"
)

type fixtureAdapter struct {
	*outbound.Base
	label   string
	release <-chan struct{}
}

func (f *fixtureAdapter) DialContext(ctx context.Context, meta *C.Metadata) (C.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		req, err := http.ReadRequest(bufio.NewReader(server))
		if err != nil {
			return
		}
		chunk := f.label
		if req.URL.Path == "/slow" {
			if _, err := fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(chunk)*2, chunk); err != nil {
				return
			}
			select {
			case <-f.release:
				_, _ = io.WriteString(server, chunk)
			case <-ctx.Done():
			}
			return
		}
		_, _ = fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(chunk), chunk)
	}()
	return outbound.NewConn(client, f), nil
}

func newFixtureProxy(name string, release <-chan struct{}) C.Proxy {
	return adapter.NewProxy(&fixtureAdapter{Base: outbound.NewBase(outbound.BaseOption{Name: name, Type: C.Http}), label: name, release: release})
}

func fixtureKernel(tb testing.TB, route Route) (*Kernel, *http.Client) {
	tb.Helper()
	policy, err := netpolicy.New(nil)
	if err != nil {
		tb.Fatal(err)
	}
	cfg := config.Default().Proxy
	cfg.Port = 0
	k := New(cfg, policy, policy, "error", route)
	if err := k.Start(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(k.Stop)
	u := &url.URL{Scheme: "http", Host: k.tcp.Addr().String()}
	transport := &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}
	tb.Cleanup(transport.CloseIdleConnections)
	return k, &http.Client{Transport: transport, Timeout: 5 * time.Second}
}

func TestLiveProxyPublishesNewRoutesAndKeepsOldTransfer(t *testing.T) {
	var next atomic.Pointer[C.Proxy]
	release := make(chan struct{})
	first, second := newFixtureProxy("first", release), newFixtureProxy("second", nil)
	next.Store(&first)
	_, client := fixtureKernel(t, func(_ context.Context, meta *C.Metadata, _ bool) (C.Proxy, error) {
		if meta.DstIP.String() != "93.184.215.14" || !meta.SrcIP.IsLoopback() {
			return nil, fmt.Errorf("unexpected fixture metadata")
		}
		return *next.Load(), nil
	})
	slow, err := client.Get("http://93.184.215.14/slow")
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Body.Close()
	initial := make([]byte, len("first"))
	if _, err := io.ReadFull(slow.Body, initial); err != nil || string(initial) != "first" {
		t.Fatalf("initial stream: %q %v", initial, err)
	}
	next.Store(&second)
	fast, err := client.Get("http://93.184.215.14/fast")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := io.ReadAll(fast.Body)
	fast.Body.Close()
	if err != nil || fast.StatusCode != http.StatusOK || string(payload) != "second" {
		t.Fatalf("new route: %s %v", payload, err)
	}
	close(release)
	final, err := io.ReadAll(slow.Body)
	if err != nil || string(final) != "first" {
		t.Fatalf("old stream changed: %s %v", final, err)
	}
}

func TestProxyListenerFailureClearsReadiness(t *testing.T) {
	k, _ := fixtureKernel(t, nil)
	if err := k.tcp.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-k.Failures():
		if k.Started() || !strings.Contains(err.Error(), "TCP") {
			t.Fatalf("unexpected proxy failure state: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("listener failure was never reported")
	}
}

func BenchmarkLocalProxy(b *testing.B) {
	p := newFixtureProxy("fixture", nil)
	_, client := fixtureKernel(b, func(context.Context, *C.Metadata, bool) (C.Proxy, error) { return p, nil })
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			resp, err := client.Get("http://93.184.215.14/fixture")
			if err != nil {
				b.Error(err)
				return
			}
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "fixture" {
				b.Error("fixture HTTP transfer failed")
				return
			}
		}
	})
}
