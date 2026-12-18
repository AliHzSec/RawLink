package client

import (
	"context"

	"github.com/AliHzSec/rawlink/internal/tnet"
)

// connPool supplies tunnel connections for opening new streams. The dial pool
// initiates the transport towards the server; the accept pool (reverse mode)
// waits for the server to initiate it.
type connPool interface {
	get(ctx context.Context) (tnet.Conn, error)
	close()
}

func isClosed(conn tnet.Conn) bool {
	select {
	case <-conn.CloseChan():
		return true
	default:
		return false
	}
}
