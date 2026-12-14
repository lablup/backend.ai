package listenstore_test

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"testing"
	"time"
)

// proxy forwards TCP connections to a database. A stalled connection stays open and drops
// every byte both ways, so it answers nothing.
type proxy struct {
	url      string
	target   string
	ln       net.Listener
	stallNew bool
	accepted chan struct{}

	mu    sync.Mutex
	pipes []*pipe
}

// pipe is one proxied connection.
type pipe struct {
	client, server net.Conn

	mu      sync.Mutex
	stalled bool
}

func (p *pipe) isStalled() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stalled
}

func (p *pipe) stall() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stalled = true
}

// newProxy forwards to the host of rawURL; its url is rawURL with the proxy as the host.
// With stallNew, every connection is stalled from the start.
func newProxy(t *testing.T, rawURL string, stallNew bool) *proxy {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{target: u.Host, ln: ln, stallNew: stallNew, accepted: make(chan struct{}, 64)}
	u.Host = ln.Addr().String()
	p.url = u.String()
	var wg sync.WaitGroup
	t.Cleanup(func() {
		p.Close()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.serve(t, &wg)
	}()
	return p
}

func (p *proxy) serve(t *testing.T, wg *sync.WaitGroup) {
	for {
		c, err := p.ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		pp, err := p.connect(c)
		if err != nil {
			t.Error(err)
			return
		}
		p.accepted <- struct{}{}
		wg.Add(2)
		go func() {
			defer wg.Done()
			pump(pp.client, pp.server, pp)
		}()
		go func() {
			defer wg.Done()
			pump(pp.server, pp.client, pp)
		}()
	}
}

// connect dials the target for the accepted client and registers the pipe. It closes the
// client when the dial fails.
func (p *proxy) connect(c net.Conn) (_ *pipe, err error) {
	defer func() {
		if err != nil {
			_ = c.Close()
		}
	}()
	s, err := net.Dial("tcp", p.target)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", p.target, err)
	}
	pp := &pipe{client: c, server: s, stalled: p.stallNew}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pipes = append(p.pipes, pp)
	return pp, nil
}

// stall stalls the open connections; a later connection forwards unless stallNew is set.
func (p *proxy) stall() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pp := range p.pipes {
		pp.stall()
	}
}

// Close closes the listener and every connection.
func (p *proxy) Close() {
	_ = p.ln.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pp := range p.pipes {
		defer pp.Close()
	}
}

// Close closes both sides.
func (p *pipe) Close() {
	_ = p.client.Close()
	_ = p.server.Close()
}

func (p *proxy) awaitAccept(t *testing.T) {
	t.Helper()
	select {
	case <-p.accepted:
	case <-time.After(waitLimit):
		t.Fatal("timed out waiting for a connection")
	}
}

// pump copies from src to dst, dropping the bytes while pp is stalled. When either side
// fails it closes both, so the pump of the other way ends too.
func pump(src, dst net.Conn, pp *pipe) {
	defer pp.Close()
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 && !pp.isStalled() {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
