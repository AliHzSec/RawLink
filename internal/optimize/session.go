package optimize

import (
	"context"
	"net"
	"time"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/tnet"
	"github.com/AliHzSec/rawlink/internal/tnet/kcp"
)

const establishTimeout = 20 * time.Second

// diagSession is an established diagnostic transport session. For a listener it
// also owns the listener, which must stay open for the session's lifetime
// because it holds the shared raw packet socket.
type diagSession struct {
	conn tnet.Conn
	lis  tnet.Listener
}

func (s *diagSession) Close() {
	if s.conn != nil {
		s.conn.Close()
	}
	if s.lis != nil {
		s.lis.Close()
	}
}

// diagListener opens a raw diagnostic listener that the caller can Accept from
// repeatedly (used by the plan handshake, which retries until it reads a valid
// plan). The caller owns the returned listener and must Close it.
func diagListener(kcpCfg *conf.KCP, netCfg conf.Network) (tnet.Listener, error) {
	return kcp.Listen(kcpCfg, netCfg)
}

// dialSession dials the peer with the given KCP parameters on the diagnostic
// port.
func dialSession(peer *net.UDPAddr, kcpCfg *conf.KCP, netCfg conf.Network) (*diagSession, error) {
	conn, err := kcp.Dial(peer, kcpCfg, netCfg)
	if err != nil {
		return nil, err
	}
	return &diagSession{conn: conn}, nil
}

// listenSession listens and accepts a single diagnostic session, bounded by
// ctx and a timeout.
func listenSession(ctx context.Context, kcpCfg *conf.KCP, netCfg conf.Network, timeout time.Duration) (*diagSession, error) {
	l, err := kcp.Listen(kcpCfg, netCfg)
	if err != nil {
		return nil, err
	}
	timer := time.AfterFunc(timeout, func() { l.Close() })
	stop := context.AfterFunc(ctx, func() { l.Close() })
	conn, err := l.Accept()
	timer.Stop()
	stop()
	if err != nil {
		l.Close()
		return nil, err
	}
	return &diagSession{conn: conn, lis: l}, nil
}

// withPort returns a copy of addr with the port overridden. Each combo uses a
// distinct diagnostic port so sessions can never cross-contaminate: a stale or
// late session lands on a different BPF-filtered port and simply times out.
func withPort(addr *net.UDPAddr, port int) *net.UDPAddr {
	if addr == nil {
		return nil
	}
	a := *addr
	a.Port = port
	return &a
}

// diagNetwork clones the base network config with the local port overridden to
// the diagnostic port, without mutating the caller's config.
func diagNetwork(base conf.Network, port int) conf.Network {
	n := base
	n.Port = port
	if base.IPv4.Addr != nil {
		a := *base.IPv4.Addr
		a.Port = port
		n.IPv4.Addr = &a
	}
	if base.IPv6.Addr != nil {
		a := *base.IPv6.Addr
		a.Port = port
		n.IPv6.Addr = &a
	}
	return n
}
