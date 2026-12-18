package server

import (
	"context"
	"fmt"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/tnet"
	"github.com/AliHzSec/rawlink/internal/tnet/kcp"
)

type Server struct {
	cfg      *conf.Conf
	listener tnet.Listener
}

func New(cfg *conf.Conf) (*Server, error) {
	s := &Server{cfg: cfg}
	return s, nil
}

func (s *Server) Start(ctx context.Context) error {
	if s.cfg.Reverse {
		for i := range s.cfg.Transport.Conn {
			go s.dialLoop(ctx, i+1)
		}
		flog.Infof("server opening %d reverse connections to client %s", s.cfg.Transport.Conn, s.cfg.Client.Addr)
		return nil
	}

	listener, err := kcp.Listen(s.cfg.Transport.KCP, s.cfg.Network)
	if err != nil {
		return fmt.Errorf("could not start KCP listener: %w", err)
	}
	s.listener = listener
	flog.Infof("server listening for packets on :%d", s.cfg.Listen.Addr.Port)

	go s.listen(ctx, listener)
	context.AfterFunc(ctx, func() { listener.Close() })

	return nil
}

func (s *Server) listen(ctx context.Context, listener tnet.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			// kcp-go only returns terminal errors here (closed listener or socket failure).
			if ctx.Err() == nil {
				flog.Errorf("listener stopped accepting connections: %v", err)
			}
			return
		}
		flog.Infof("accepted new connection from %s (local: %s)", conn.RemoteAddr(), conn.LocalAddr())

		go func() {
			defer conn.Close()
			defer s.listener.DeleteClientTCPF(conn.RemoteAddr())
			s.handleConn(ctx, conn)
		}()
	}
}
