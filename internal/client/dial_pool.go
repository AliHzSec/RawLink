package client

import (
	"context"
	"fmt"
	"sync"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/pkg/iterator"
	"github.com/AliHzSec/rawlink/internal/protocol"
	"github.com/AliHzSec/rawlink/internal/tnet"
	"github.com/AliHzSec/rawlink/internal/tnet/kcp"
)

type dialSlot struct {
	conn tnet.Conn
}

type dialPool struct {
	cfg   *conf.Conf
	slots iterator.Iterator[*dialSlot]
	mu    sync.Mutex
}

func newDialPool(cfg *conf.Conf) (*dialPool, error) {
	p := &dialPool{cfg: cfg}
	for i := range cfg.Transport.Conn {
		conn, err := p.dial()
		if err != nil {
			p.close()
			return nil, fmt.Errorf("failed to create connection %d: %w", i+1, err)
		}
		p.slots.Items = append(p.slots.Items, &dialSlot{conn: conn})
	}
	return p, nil
}

func (p *dialPool) get(_ context.Context) (tnet.Conn, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	slot := p.slots.Next()
	if slot.conn != nil && !isClosed(slot.conn) {
		return slot.conn, nil
	}

	flog.Infof("connection lost, reconnecting...")
	if slot.conn != nil {
		slot.conn.Close()
		slot.conn = nil
	}
	conn, err := p.dial()
	if err != nil {
		return nil, err
	}
	slot.conn = conn
	return conn, nil
}

func (p *dialPool) dial() (tnet.Conn, error) {
	conn, err := kcp.Dial(p.cfg.Server.Addr, p.cfg.Transport.KCP, p.cfg.Network)
	if err != nil {
		return nil, err
	}
	if err := p.sendTCPF(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to send TCP flags: %w", err)
	}
	return conn, nil
}

func (p *dialPool) sendTCPF(conn tnet.Conn) error {
	strm, err := conn.OpenStrm()
	if err != nil {
		return err
	}
	defer strm.Close()

	msg := protocol.Proto{Type: protocol.PTCPF, TCPF: p.cfg.Network.TCP.RF}
	return msg.Write(strm)
}

func (p *dialPool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, slot := range p.slots.Items {
		if slot.conn != nil {
			slot.conn.Close()
		}
	}
}
