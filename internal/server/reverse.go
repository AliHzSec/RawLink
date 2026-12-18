package server

import (
	"context"
	"time"

	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/tnet/kcp"
)

const (
	redialMin = 1 * time.Second
	redialMax = 10 * time.Second
	// A session outliving this is considered healthy, so the backoff restarts.
	// Sessions to an unreachable client die after the smux keepalive timeout.
	redialReset = time.Minute
)

// dialLoop keeps one reverse tunnel connection to the client alive.
func (s *Server) dialLoop(ctx context.Context, id int) {
	delay := redialMin
	for {
		start := time.Now()
		s.serveReverse(ctx, id)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > redialReset {
			delay = redialMin
		}
		flog.Infof("reverse connection %d to %s lost, redialing in %s", id, s.cfg.Client.Addr, delay)

		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return
		}
		delay = min(delay*2, redialMax)
	}
}

func (s *Server) serveReverse(ctx context.Context, id int) {
	conn, err := kcp.Dial(s.cfg.Client.Addr, s.cfg.Transport.KCP, s.cfg.Network)
	if err != nil {
		flog.Errorf("reverse connection %d failed to dial %s: %v", id, s.cfg.Client.Addr, err)
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	flog.Infof("reverse connection %d dialing %s", id, s.cfg.Client.Addr)
	s.handleConn(ctx, conn)
}
