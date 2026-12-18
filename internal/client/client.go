package client

import (
	"context"
	"errors"
	"time"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/tnet"
)

const strmRetryDelay = 200 * time.Millisecond

type Client struct {
	cfg     *conf.Conf
	pool    connPool
	udpPool *udpPool
}

func New(cfg *conf.Conf) (*Client, error) {
	c := &Client{
		cfg:     cfg,
		udpPool: newUDPPool(),
	}
	return c, nil
}

func (c *Client) Start(ctx context.Context) error {
	var err error
	if c.cfg.Reverse {
		c.pool, err = newAcceptPool(ctx, c.cfg)
	} else {
		c.pool, err = newDialPool(c.cfg)
	}
	if err != nil {
		flog.Errorf("failed to start client transport: %v", err)
		return err
	}
	context.AfterFunc(ctx, c.pool.close)

	go c.udpPool.ticker(ctx)

	ipv4Addr := "<nil>"
	ipv6Addr := "<nil>"
	if c.cfg.Network.IPv4.Addr != nil {
		ipv4Addr = c.cfg.Network.IPv4.Addr.IP.String()
	}
	if c.cfg.Network.IPv6.Addr != nil {
		ipv6Addr = c.cfg.Network.IPv6.Addr.IP.String()
	}
	if c.cfg.Reverse {
		flog.Infof("client IPv4:%s IPv6:%s waiting for reverse connections from the server on :%d", ipv4Addr, ipv6Addr, c.cfg.Listen.Addr.Port)
	} else {
		flog.Infof("client IPv4:%s IPv6:%s -> %s (%d connections)", ipv4Addr, ipv6Addr, c.cfg.Server.Addr, c.cfg.Transport.Conn)
	}
	return nil
}

func (c *Client) newStrm(ctx context.Context) (tnet.Strm, error) {
	for {
		conn, err := c.pool.get(ctx)
		if err == nil {
			var strm tnet.Strm
			if strm, err = conn.OpenStrm(); err == nil {
				return strm, nil
			}
		}
		if errors.Is(err, errNoTunnel) || ctx.Err() != nil {
			return nil, err
		}
		flog.Debugf("failed to open stream, retrying: %v", err)

		select {
		case <-time.After(strmRetryDelay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
