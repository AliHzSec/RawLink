package server

import (
	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/protocol"
	"github.com/AliHzSec/rawlink/internal/tnet"
)

func (s *Server) handleTCPF(strm tnet.Strm, p *protocol.Proto) {
	// In reverse mode the server dials and sends with its own local_flag.
	if s.listener == nil {
		flog.Debugf("ignoring TCP flags from %s: not supported in reverse mode", strm.RemoteAddr())
		return
	}
	if len(p.TCPF) == 0 {
		s.listener.DeleteClientTCPF(strm.RemoteAddr())
		return
	}
	s.listener.SetClientTCPF(strm.RemoteAddr(), p.TCPF)
}
