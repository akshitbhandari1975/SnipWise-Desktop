// Package nearby isolates LAN discovery and sockets from the transfer engine.
package nearby

import (
	"context"
	"errors"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	wire "github.com/snipwise/gen/go/snipwise/nearby/v1"
	"golang.org/x/net/ipv4"
	"google.golang.org/protobuf/proto"
)

// Network is replaceable for protocol tests without a real LAN.
type Network interface {
	Listen(context.Context) (net.Listener, string, error)
	Dial(context.Context, string) (net.Conn, error)
	Advertise(context.Context, string) error
	Discover(context.Context) ([]*wire.Peer, error)
}
type LAN struct{}

var group = &net.UDPAddr{IP: net.IPv4(239, 255, 83, 87), Port: 48197}

func interfaces() (map[string]net.Interface, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	found := make(map[string]net.Interface)
	for _, iface := range all {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err == nil && ip.To4() != nil && ip.IsPrivate() {
				found[ip.String()] = iface
			}
		}
	}
	return found, nil
}

// Prefer physical adapters when VPNs or container networks are also up.
func ordered(addresses map[string]net.Interface) []string {
	result := make([]string, 0, len(addresses))
	for ip := range addresses {
		result = append(result, ip)
	}
	virtual := func(ip string) bool {
		name := strings.ToLower(addresses[ip].Name)
		for _, part := range []string{"virtual", "vethernet", "docker", "tailscale", "vmnet", "vbox", "wsl"} {
			if strings.Contains(name, part) {
				return true
			}
		}
		return false
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := virtual(result[i]), virtual(result[j])
		if a != b {
			return !a
		}
		return result[i] < result[j]
	})
	return result
}

func (LAN) Listen(ctx context.Context) (net.Listener, string, error) {
	addresses, err := interfaces()
	if err != nil {
		return nil, "", err
	}
	for _, ip := range ordered(addresses) {
		listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", net.JoinHostPort(ip, "0"))
		if err == nil {
			return listener, listener.Addr().String(), nil
		}
	}
	return nil, "", errors.New("connect to a private Wi-Fi or Ethernet network first")
}
func (LAN) Dial(ctx context.Context, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	p, numberErr := strconv.Atoi(port)
	ip := net.ParseIP(host)
	if err != nil || numberErr != nil || p < 1 || p > 65535 || ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return nil, errors.New("enter the receiver's private IPv4 address and port")
	}
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp4", address)
}
func (LAN) Advertise(ctx context.Context, address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	addresses, err := interfaces()
	if err != nil {
		return err
	}
	iface, exists := addresses[host]
	if !exists {
		return errors.New("network disconnected")
	}
	socket, err := net.ListenMulticastUDP("udp4", &iface, group)
	if err != nil {
		return err
	}
	defer socket.Close()
	// Windows applies multicast loopback at the receiving socket. Enabling it
	// also lets diagnostics discover another SnipWise instance on this host.
	if err := ipv4.NewPacketConn(socket).SetMulticastLoopback(true); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	defer stop()
	p, err := strconv.Atoi(port)
	if err != nil {
		return err
	}
	reply, err := proto.Marshal(&wire.Discovery{Version: 1, Port: uint32(p), Name: "SnipWise receiver"})
	if err != nil {
		return err
	}
	var buffer [512]byte
	for {
		n, peer, err := socket.ReadFromUDP(buffer[:])
		if err != nil {
			return err
		}
		if !peer.IP.IsPrivate() {
			continue
		}
		query := &wire.Discovery{}
		if proto.Unmarshal(buffer[:n], query) == nil && query.Version == 1 && query.Query {
			if _, err := socket.WriteToUDP(reply, peer); err != nil && ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
}
func (LAN) Discover(ctx context.Context) ([]*wire.Peer, error) {
	addresses, err := interfaces()
	if err != nil {
		return nil, err
	}
	peers := make(map[string]*wire.Peer)
	query, err := proto.Marshal(&wire.Discovery{Version: 1, Query: true})
	if err != nil {
		return nil, err
	}
	// Each interface has a short bounded probe; all traffic stays on the LAN.
	for _, ip := range ordered(addresses) {
		if ctx.Err() != nil {
			break
		}
		socket, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)})
		if err != nil {
			continue
		}
		packet := ipv4.NewPacketConn(socket)
		iface := addresses[ip]
		if err := packet.SetMulticastInterface(&iface); err != nil {
			_ = socket.Close()
			continue
		}
		if err := packet.SetMulticastTTL(1); err != nil {
			_ = socket.Close()
			continue
		}
		stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
		if err := socket.SetDeadline(time.Now().Add(700 * time.Millisecond)); err != nil {
			stop()
			_ = socket.Close()
			continue
		}
		if _, err := socket.WriteToUDP(query, group); err != nil {
			stop()
			_ = socket.Close()
			continue
		}
		var buffer [512]byte
		for {
			n, from, err := socket.ReadFromUDP(buffer[:])
			if err != nil {
				break
			}
			reply := &wire.Discovery{}
			if from.IP.IsPrivate() && proto.Unmarshal(buffer[:n], reply) == nil && reply.Version == 1 && !reply.Query && reply.Port > 0 && reply.Port <= 65535 {
				address := net.JoinHostPort(from.IP.String(), strconv.Itoa(int(reply.Port)))
				if len(peers) < 64 {
					peers[address] = &wire.Peer{Address: address, Name: "SnipWise receiver"}
				}
			}
		}
		stop()
		_ = socket.Close()
	}
	result := make([]*wire.Peer, 0, len(peers))
	for _, peer := range peers {
		result = append(result, peer)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Address < result[j].Address })
	return result, nil
}
