package client

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/tnet"
	"github.com/AliHzSec/rawlink/internal/tnet/kcp"
)

// acceptWait bounds how long a new stream waits for the server to (re)connect,
// so local users are refused instead of hanging while the tunnel is down.
const acceptWait = 10 * time.Second

var errNoTunnel = errors.New("no tunnel connection from the server")

type acceptPool struct {
	listener tnet.Listener
	mu       sync.Mutex
	conns    []tnet.Conn
	next     int
	// added is closed and replaced whenever a connection joins the pool.
	added chan struct{}
}

func newAcceptPool(ctx context.Context, cfg *conf.Conf) (*acceptPool, error) {
	listener, err := kcp.Listen(cfg.Transport.KCP, cfg.Network)
	if err != nil {
		return nil, fmt.Errorf("could not start KCP listener: %w", err)
	}
	p := &acceptPool{listener: listener, added: make(chan struct{})}
	go p.acceptLoop(ctx)
	return p, nil
}

func (p *acceptPool) acceptLoop(ctx context.Context) {
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			// kcp-go only returns terminal errors here (closed listener or socket failure).
			if ctx.Err() == nil {
				flog.Errorf("tunnel listener stopped accepting connections: %v", err)
			}
			return
		}
		flog.Infof("accepted tunnel connection from %s", conn.RemoteAddr())
		p.add(conn)
		go p.watch(conn)
	}
}

func (p *acceptPool) add(conn tnet.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conns = append(p.conns, conn)
	close(p.added)
	p.added = make(chan struct{})
}

func (p *acceptPool) watch(conn tnet.Conn) {
	<-conn.CloseChan()
	conn.Close()

	p.mu.Lock()
	p.conns = slices.DeleteFunc(p.conns, func(c tnet.Conn) bool { return c == conn })
	remaining := len(p.conns)
	p.mu.Unlock()

	flog.Infof("tunnel connection from %s closed (%d remaining)", conn.RemoteAddr(), remaining)
}

func (p *acceptPool) get(ctx context.Context) (tnet.Conn, error) {
	timer := time.NewTimer(acceptWait)
	defer timer.Stop()

	for {
		p.mu.Lock()
		if conn := p.pickLocked(); conn != nil {
			p.mu.Unlock()
			return conn, nil
		}
		added := p.added
		p.mu.Unlock()

		select {
		case <-added:
		case <-timer.C:
			return nil, errNoTunnel
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// pickLocked returns the next live connection in round-robin order, or nil.
func (p *acceptPool) pickLocked() tnet.Conn {
	for range p.conns {
		p.next = (p.next + 1) % len(p.conns)
		if conn := p.conns[p.next]; !isClosed(conn) {
			return conn
		}
	}
	return nil
}

func (p *acceptPool) close() {
	p.listener.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range p.conns {
		conn.Close()
	}
}
