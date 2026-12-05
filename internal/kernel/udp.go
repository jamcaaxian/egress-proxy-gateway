package kernel

import (
	"net"
	"net/netip"

	"github.com/metacubex/mihomo/adapter/inbound"
	N "github.com/metacubex/mihomo/common/net"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"
)

func (k *Kernel) readUDP() {
	reader := N.NewEnhancePacketConn(k.udp)
	for {
		data, release, remote, err := reader.WaitReadFrom()
		if err != nil {
			if release != nil {
				release()
			}
			k.listenerFailed("UDP", err)
			return
		}
		target, payload, err := socks5.DecodeUDPPacket(data)
		if err != nil {
			if release != nil {
				release()
			}
			continue
		}
		p := &socksDatagram{conn: k.udp, remote: remote, payload: payload, release: release}
		packet, metadata := inbound.NewPacket(target, p, C.SOCKS5)
		inboundTunnel{k}.HandleUDPPacket(packet, metadata)
	}
}

type socksDatagram struct {
	conn    net.PacketConn
	remote  net.Addr
	payload []byte
	release func()
}

func (p *socksDatagram) LocalAddr() net.Addr { return p.remote }
func (p *socksDatagram) InAddr() net.Addr    { return p.conn.LocalAddr() }
func (p *socksDatagram) Data() []byte        { return p.payload }

func (p *socksDatagram) Drop() {
	if p.release != nil {
		p.release()
		p.release = nil
	}
	p.payload = nil
}

func (p *socksDatagram) WriteBack(payload []byte, from net.Addr) (int, error) {
	data, err := socks5.EncodeUDPPacket(socks5.ParseAddrToSocksAddr(from), payload)
	if err != nil {
		return 0, err
	}
	return p.conn.WriteTo(data, p.remote)
}

// udpFlow makes routing decisions per destination and only sends replies while
// the originating client still has a SOCKS5 control connection.
type udpFlow struct {
	C.UDPPacket
	k           *Kernel
	ip          netip.Addr
	destination string
}

type udpFlowKey string

func (k udpFlowKey) Network() string { return "udp" }
func (k udpFlowKey) String() string  { return string(k) }

func (p udpFlow) LocalAddr() net.Addr {
	return udpFlowKey(p.UDPPacket.LocalAddr().String() + "|" + p.destination)
}

func (p udpFlow) WriteBack(b []byte, addr net.Addr) (int, error) {
	if !p.k.allowedUDP(p.ip) {
		return 0, net.ErrClosed
	}
	return p.UDPPacket.WriteBack(b, addr)
}
