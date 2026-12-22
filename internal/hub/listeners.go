package hub

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/libp2p/go-yamux/v5"

	"github.com/thelosmos/LabelHop/internal/docker"
	"github.com/thelosmos/LabelHop/internal/tunnel"
)

const (
	udpIdle     = time.Minute
	udpQueue    = 256
	maxUDPFlows = 4096
)

// openFunc opens a stream to an endpoint of a remote container.
type openFunc func(ctx context.Context, key remoteKey, endpoint docker.Endpoint) (*yamux.Stream, error)

// listeners accepts Traefik's connections on behalf of remote containers.
type listeners struct {
	address netip.Addr
	open    openFunc
	active  map[forward]io.Closer
}

// sync opens and closes listeners to match wanted. Calls must not overlap.
func (l *listeners) sync(wanted map[forward]bool) {
	for key, listener := range l.active {
		if !wanted[key] {
			_ = listener.Close()
			delete(l.active, key)
		}
	}
	for key := range wanted {
		if l.active[key] != nil {
			continue
		}
		addr := netip.AddrPortFrom(l.address, uint16(key.hubPort))
		if key.Proto == "udp" {
			conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(addr))
			if err != nil {
				slog.Error("Cannot listen for a remote container", "address", addr, "proto", "udp", "error", err)
				continue
			}
			l.active[key] = conn
			go l.serveUDP(conn, key)
			continue
		}
		listener, err := net.ListenTCP("tcp", net.TCPAddrFromAddrPort(addr))
		if err != nil {
			slog.Error("Cannot listen for a remote container", "address", addr, "proto", "tcp", "error", err)
			continue
		}
		l.active[key] = listener
		go l.serveTCP(listener, key)
	}
}

// serveTCP forwards each connection to the remote endpoint until the listener is
// closed.
func (l *listeners) serveTCP(listener *net.TCPListener, key forward) {
	for {
		conn, err := listener.AcceptTCP()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond) // Out of file descriptors, most likely.
			continue
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			stream, err := l.open(ctx, key.remoteKey, key.Endpoint)
			cancel()
			if err != nil {
				slog.Debug("Cannot open a stream", "host", key.agent, "error", err)
				tunnel.Abort(conn)
				return
			}
			tunnel.Splice(conn, stream)
		}()
	}
}

// udpFlow is one client of a UDP listener.
type udpFlow struct {
	out      chan []byte
	lastSeen atomic.Int64
}

// serveUDP sorts datagrams by client and gives every client its own stream, until
// conn is closed.
func (l *listeners) serveUDP(conn *net.UDPConn, key forward) {
	var mu sync.Mutex
	flows := map[netip.AddrPort]*udpFlow{}
	done := make(chan struct{})
	defer close(done)

	buf := make([]byte, 65535)
	for {
		n, client, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		mu.Lock()
		flow := flows[client]
		if flow == nil {
			if len(flows) >= maxUDPFlows {
				mu.Unlock()
				continue
			}
			flow = &udpFlow{out: make(chan []byte, udpQueue)}
			flows[client] = flow
			go func() {
				l.runFlow(conn, client, key, flow, done)
				mu.Lock()
				delete(flows, client)
				mu.Unlock()
			}()
		}
		mu.Unlock()
		flow.lastSeen.Store(time.Now().UnixNano())
		select {
		case flow.out <- append([]byte(nil), buf[:n]...):
		default: // Like a full socket buffer: drop.
		}
	}
}

// runFlow relays one client's datagrams both ways until the flow is idle, the
// stream fails or done is closed.
func (l *listeners) runFlow(conn *net.UDPConn, client netip.AddrPort, key forward, flow *udpFlow, done <-chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	stream, err := l.open(ctx, key.remoteKey, key.Endpoint)
	cancel()
	if err != nil {
		return
	}
	defer stream.Reset()

	ended := make(chan struct{})
	go func() {
		defer close(ended)
		buf := make([]byte, 65535)
		for {
			n, err := tunnel.ReadDatagram(stream, buf)
			if err != nil {
				return
			}
			flow.lastSeen.Store(time.Now().UnixNano())
			_, _ = conn.WriteToUDPAddrPort(buf[:n], client)
		}
	}()

	idle := time.NewTicker(udpIdle / 4)
	defer idle.Stop()
	for {
		select {
		case payload := <-flow.out:
			if tunnel.WriteDatagram(stream, payload) != nil {
				return
			}
		case <-idle.C:
			if time.Since(time.Unix(0, flow.lastSeen.Load())) > udpIdle {
				return
			}
		case <-ended:
			return
		case <-done:
			return
		}
	}
}
