package server

import (
	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/protocol"
	"github.com/AliHzSec/rawlink/internal/tnet"
)

func (s *Server) handlePing(strm tnet.Strm) {
	p := protocol.Proto{Type: protocol.PPONG}
	if err := p.Write(strm); err != nil {
		flog.Errorf("failed to send pong on stream %d: %v", strm.SID(), err)
	}
}
