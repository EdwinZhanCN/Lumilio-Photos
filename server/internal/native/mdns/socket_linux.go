package mdns

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"
)

const writePatience = 50 * time.Millisecond

// port is the socket on the group's address. Bound there and not to every
// address, it shares 5353 with a responder of the system (Avahi,
// systemd-resolved) and takes none of the packets sent to that one alone.
type port struct {
	conn        net.PacketConn
	p           *ipv4.PacketConn
	interrupted atomic.Bool
}

func openSocket() (socket, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open the multicast DNS socket: %w", err)
	}
	f := os.NewFile(uintptr(fd), "mdns")
	defer func() { _ = f.Close() }() // FilePacketConn has its own copy
	for _, o := range [][3]int{
		{unix.SOL_SOCKET, unix.SO_REUSEADDR, 1},
		// Only what is sent to the group on an interface this socket joined,
		// not on one that another program did.
		{unix.IPPROTO_IP, unix.IP_MULTICAST_ALL, 0},
	} {
		if err := unix.SetsockoptInt(fd, o[0], o[1], o[2]); err != nil {
			return nil, fmt.Errorf("set up the multicast DNS socket: %w", err)
		}
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Port: int(group.Port()), Addr: group.Addr().As4()}); err != nil {
		return nil, fmt.Errorf("bind the multicast DNS port: %w", err)
	}
	conn, err := net.FilePacketConn(f)
	if err != nil {
		return nil, fmt.Errorf("use the multicast DNS socket: %w", err)
	}
	p := ipv4.NewPacketConn(conn)
	// Every packet says which interface it came in on, and stays on the link.
	if err := p.SetControlMessage(ipv4.FlagInterface, true); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("set up the multicast DNS socket: %w", err)
	}
	if err := errors.Join(p.SetMulticastTTL(255), p.SetTTL(255)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("set up the multicast DNS socket: %w", err)
	}
	return &port{conn: conn, p: p}, nil
}

func groupAddr() net.Addr { return &net.UDPAddr{IP: group.Addr().AsSlice()} }

func (s *port) Join(link int) error {
	return s.p.JoinGroup(&net.Interface{Index: link}, groupAddr())
}

func (s *port) Leave(link int) error {
	return s.p.LeaveGroup(&net.Interface{Index: link}, groupAddr())
}

func (s *port) Read(buf []byte, until time.Time) (int, int, netip.AddrPort, error) {
	if err := s.conn.SetReadDeadline(until); err != nil {
		return 0, 0, netip.AddrPort{}, err
	}
	// Interrupt may have set its deadline before this one.
	if s.interrupted.Load() {
		return 0, 0, netip.AddrPort{}, os.ErrDeadlineExceeded
	}
	n, cm, from, err := s.p.ReadFrom(buf)
	if err != nil {
		return 0, 0, netip.AddrPort{}, err
	}
	link := 0
	if cm != nil {
		link = cm.IfIndex
	}
	udp, _ := from.(*net.UDPAddr)
	if udp == nil {
		return n, link, netip.AddrPort{}, nil
	}
	ap := udp.AddrPort()
	return n, link, netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), nil
}

func (s *port) Interrupt() {
	s.interrupted.Store(true)
	_ = s.conn.SetReadDeadline(time.Unix(1, 0))
}

// Write gives up soon: answers to neighbours that do not exist can fill the
// socket's buffer, and a lost packet is asked for again.
func (s *port) Write(packet []byte, link int, to netip.AddrPort) error {
	if err := s.conn.SetWriteDeadline(time.Now().Add(writePatience)); err != nil {
		return err
	}
	_, err := s.p.WriteTo(packet, &ipv4.ControlMessage{IfIndex: link}, net.UDPAddrFromAddrPort(to))
	return err
}

func (s *port) Close() error { return s.conn.Close() }
