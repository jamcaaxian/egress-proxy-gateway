package kernel

import (
	"io"
	"net"
	"slices"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/metacubex/mihomo/adapter/inbound"
	"github.com/metacubex/mihomo/component/auth"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"
)

const (
	socksNoAuth   = 0
	socksUserPass = 2
	socksNoMethod = 255
)

func (k *Kernel) serveSOCKS5(conn net.Conn, downstream inboundTunnel) {
	user, err := authenticateSOCKS5(conn, k.auth.Authenticator())
	if err != nil {
		return
	}
	var header [3]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil || header[0] != socks5.Version || header[2] != 0 {
		return
	}
	var buffer [socks5.MaxAddrLen]byte
	target, err := socks5.ReadAddr(conn, buffer[:])
	if err != nil {
		_ = replySOCKS5(conn, socks5.ErrAddressNotSupported)
		return
	}
	switch header[1] {
	case socks5.CmdConnect:
		if replySOCKS5(conn, 0) == nil {
			downstream.HandleTCPConn(inbound.NewSocket(target, conn, C.SOCKS5, inbound.WithInUser(user)))
		}
	case socks5.CmdUDPAssociate:
		if !k.cfg.AllowUDP {
			_ = replySOCKS5(conn, socks5.ErrCommandNotSupported)
			return
		}
		k.associateUDP(conn)
	default:
		_ = replySOCKS5(conn, socks5.ErrCommandNotSupported)
	}
}

func authenticateSOCKS5(conn net.Conn, authenticator auth.Authenticator) (string, error) {
	var header [2]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return "", err
	}
	if header[0] != socks5.Version {
		return "", socks5.ErrAuth
	}
	methods := make([]byte, header[1])
	if _, err := io.ReadFull(conn, methods); err != nil {
		return "", err
	}
	method := byte(socksNoAuth)
	if authenticator != nil {
		method = socksUserPass
	}
	if !slices.Contains(methods, method) {
		_, _ = conn.Write([]byte{socks5.Version, socksNoMethod})
		return "", socks5.ErrAuth
	}
	if _, err := conn.Write([]byte{socks5.Version, method}); err != nil || method == socksNoAuth {
		return "", err
	}
	if _, err := io.ReadFull(conn, header[:1]); err != nil || header[0] != 1 {
		return "", socks5.ErrAuth
	}
	user, err := readSOCKS5AuthField(conn)
	if err != nil {
		_, _ = conn.Write([]byte{1, 1})
		return "", err
	}
	password, err := readSOCKS5AuthField(conn)
	if err != nil || !authenticator.Verify(user, password) {
		_, _ = conn.Write([]byte{1, 1})
		return "", socks5.ErrAuth
	}
	_, err = conn.Write([]byte{1, 0})
	return user, err
}

func readSOCKS5AuthField(conn net.Conn) (string, error) {
	var count [1]byte
	if _, err := io.ReadFull(conn, count[:]); err != nil {
		return "", err
	}
	if count[0] == 0 {
		return "", socks5.ErrAuth
	}
	field := make([]byte, count[0])
	_, err := io.ReadFull(conn, field)
	return string(field), err
}

func replySOCKS5(conn net.Conn, code socks5.Error) error {
	address := socks5.ParseAddr("0.0.0.0:0")
	if code == 0 {
		address = socks5.ParseAddrToSocksAddr(conn.LocalAddr())
		if address == nil {
			return socks5.ErrAddressNotSupported
		}
	}
	_, err := conn.Write(append([]byte{socks5.Version, byte(code), 0}, address...))
	return err
}

func (k *Kernel) associateUDP(conn net.Conn) {
	ip := config.RemoteIP(conn.RemoteAddr().String())
	k.mu.Lock()
	k.udpClients[ip]++
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		if k.udpClients[ip]--; k.udpClients[ip] == 0 {
			delete(k.udpClients, ip)
		}
		k.mu.Unlock()
	}()
	if replySOCKS5(conn, 0) != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	_, _ = io.Copy(io.Discard, conn)
}
