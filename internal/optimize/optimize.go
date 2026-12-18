// Package optimize implements rawlink's network diagnostic and
// auto-configuration engine. It stands up ephemeral transport sessions on a
// dedicated port (never touching the production tunnel) to measure network
// conditions and benchmark KCP/transport profiles, then recommends a
// configuration. It never modifies any configuration.
//
// The client instance drives the run (sends the plan, opens measurement
// streams, computes the report); the server instance cooperates (serves echo /
// drain / blast / sysinfo streams). Only the KCP dial direction changes between
// normal mode (client dials) and reverse mode (server dials).
package optimize

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/AliHzSec/rawlink/internal/conf"
)

type Mode string

const (
	ModeNormal  Mode = "normal"
	ModeReverse Mode = "reverse"
)

// Options configures a single optimize run.
type Options struct {
	Config        *conf.Conf
	DiagPort      int
	Peer          string // override peer host; empty = derive from config
	Window        time.Duration
	MaxBytes      int64 // per-direction throughput cap
	RTTCount      int
	RTTIntervalMs int
	Modes         []Mode
	Output        string // "" = stdout
	WriteConfig   string // "" = do not write
}

// Run dispatches to the driver (client) or cooperator (server).
func Run(ctx context.Context, o *Options) error {
	switch o.Config.Role {
	case "client":
		return runDriver(ctx, o)
	case "server":
		return runCooperator(ctx, o)
	default:
		return fmt.Errorf("optimize: unsupported role %q", o.Config.Role)
	}
}

// peerAddr resolves the diagnostic peer (the server) from the client's config
// or the --destination override, forced to the diagnostic port.
func (o *Options) peerAddr() (*net.UDPAddr, error) {
	raw := o.Peer
	if raw == "" {
		if o.Config.Server.Addr == nil {
			return nil, fmt.Errorf("optimize: no peer address: set server.addr or pass --destination")
		}
		raw = o.Config.Server.Addr.IP.String()
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	ip := net.ParseIP(raw)
	if ip == nil {
		return nil, fmt.Errorf("optimize: invalid peer address %q", raw)
	}
	return &net.UDPAddr{IP: ip, Port: o.DiagPort}, nil
}
