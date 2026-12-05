package kernel

import (
	"context"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/netpolicy"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"
)

func TestSOCKS5ReportsUDPDisabled(t *testing.T) {
	k, _ := fixtureKernel(t, nil)
	conn, err := net.DialTimeout("tcp", k.tcp.Addr().String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte{socks5.Version, 1, socksNoAuth}); err != nil {
		t.Fatal(err)
	}
	var reply [3]byte
	if _, err := io.ReadFull(conn, reply[:2]); err != nil || reply[0] != socks5.Version || reply[1] != socksNoAuth {
		t.Fatalf("method response: %v, %v", reply[:2], err)
	}
	request := append([]byte{socks5.Version, socks5.CmdUDPAssociate, 0}, socks5.ParseAddr("0.0.0.0:0")...)
	if _, err := conn.Write(request); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, reply[:]); err != nil || reply[0] != socks5.Version || reply[1] != byte(socks5.ErrCommandNotSupported) {
		t.Fatalf("command response: %v, %v", reply, err)
	}
}

type udpFixture struct {
	*outbound.Base
	target net.Addr
}

func (f *udpFixture) ListenPacketContext(context.Context, *C.Metadata) (C.PacketConn, error) {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return outbound.NewPacketConn(fixturePackets{conn, f.target}, f), nil
}

type fixturePackets struct {
	net.PacketConn
	target net.Addr
}

func (p fixturePackets) WriteTo(payload []byte, _ net.Addr) (int, error) {
	return p.PacketConn.WriteTo(payload, p.target)
}

func TestSOCKS5UDPWithAuthenticatedControlConnection(t *testing.T) {
	echo, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 256)
		if n, from, err := echo.ReadFrom(buf); err == nil {
			_, _ = echo.WriteTo(buf[:n], from)
		}
	}()

	policy, err := netpolicy.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	proxy := adapter.NewProxy(&udpFixture{outbound.NewBase(outbound.BaseOption{Name: "fixture-udp", Type: C.Socks5, UDP: true}), echo.LocalAddr()})
	cfg := config.Default().Proxy
	cfg.Port, cfg.AllowUDP = 0, true
	cfg.Username, cfg.Password = "fixture-client", "fixture-password"
	k := New(cfg, policy, policy, "error", func(context.Context, *C.Metadata, bool) (C.Proxy, error) { return proxy, nil })
	if err := k.Start(); err != nil {
		t.Fatal(err)
	}
	defer k.Stop()

	control, err := net.DialTimeout("tcp", k.tcp.Addr().String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	deadline := time.Now().Add(5 * time.Second)
	_ = control.SetDeadline(deadline)
	relay, err := socks5.ClientHandshake(control, socks5.ParseAddr("0.0.0.0:0"), socks5.CmdUDPAssociate, &socks5.User{Username: cfg.Username, Password: cfg.Password})
	if err != nil {
		t.Fatal(err)
	}
	if relay.String() != k.udp.LocalAddr().String() {
		t.Fatalf("relay address %s does not match %s", relay, k.udp.LocalAddr())
	}
	clientIP := netip.MustParseAddr("127.0.0.1")
	for !k.allowedUDP(clientIP) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !k.allowedUDP(clientIP) {
		t.Fatal("control connection did not activate the relay")
	}

	client, err := net.DialTimeout("udp", relay.String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(deadline)
	message := "local fixture payload"
	datagram, err := socks5.EncodeUDPPacket(socks5.ParseAddr("93.184.215.14:4000"), []byte(message))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Write(datagram); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 256)
	n, err := client.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if _, payload, err := socks5.DecodeUDPPacket(buf[:n]); err != nil || string(payload) != message {
		t.Fatalf("relay reply: %q, %v", payload, err)
	}

	_ = control.Close()
	for k.allowedUDP(clientIP) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if k.allowedUDP(clientIP) {
		t.Fatal("relay is still active after closing the control connection")
	}
}
