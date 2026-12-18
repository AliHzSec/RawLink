package client

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/AliHzSec/rawlink/internal/tnet"
)

type fakeConn struct {
	tnet.Conn
	dead chan struct{}
}

func newFakeConn() *fakeConn                   { return &fakeConn{dead: make(chan struct{})} }
func (c *fakeConn) CloseChan() <-chan struct{} { return c.dead }
func (c *fakeConn) Close() error               { return nil }
func (c *fakeConn) RemoteAddr() net.Addr       { return &net.UDPAddr{} }
func (c *fakeConn) kill()                      { close(c.dead) }

func newTestPool() *acceptPool { return &acceptPool{added: make(chan struct{})} }

func TestAcceptPoolGetWaitsForConnection(t *testing.T) {
	p := newTestPool()
	conn := newFakeConn()
	go func() {
		time.Sleep(50 * time.Millisecond)
		p.add(conn)
	}()

	got, err := p.get(context.Background())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != conn {
		t.Fatalf("got %v, want the added connection", got)
	}
}

func TestAcceptPoolGetHonorsContext(t *testing.T) {
	p := newTestPool()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if _, err := p.get(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want context.DeadlineExceeded", err)
	}
}

func TestAcceptPoolSkipsAndRemovesDeadConnections(t *testing.T) {
	p := newTestPool()
	dead, live := newFakeConn(), newFakeConn()
	p.add(dead)
	p.add(live)
	dead.kill()

	for range 4 {
		got, err := p.get(context.Background())
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if got != live {
			t.Fatal("get returned a dead connection")
		}
	}

	p.watch(dead)
	p.mu.Lock()
	n := len(p.conns)
	p.mu.Unlock()
	if n != 1 {
		t.Fatalf("pool has %d connections after watch, want 1", n)
	}
}

func TestAcceptPoolRoundRobin(t *testing.T) {
	p := newTestPool()
	a, b := newFakeConn(), newFakeConn()
	p.add(a)
	p.add(b)

	seen := map[tnet.Conn]int{}
	for range 4 {
		got, err := p.get(context.Background())
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		seen[got]++
	}
	if seen[a] != 2 || seen[b] != 2 {
		t.Fatalf("uneven distribution: a=%d b=%d", seen[a], seen[b])
	}
}
