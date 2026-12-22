// Package agent runs on a remote Docker host. It reports that host's containers
// to the hub and connects the hub's streams to them.
package agent

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/libp2p/go-yamux/v5"

	"github.com/thelosmos/LabelHop/internal/docker"
	"github.com/thelosmos/LabelHop/internal/tunnel"
	"github.com/thelosmos/LabelHop/internal/wire"
)

// Config holds an agent's settings.
type Config struct {
	Hub        string // host:port
	ServerName string // TLS server name, only useful behind an SNI router
	Token      wire.Token
	Version    string
	// ExposedByDefault mirrors the Traefik option. When false, only containers
	// labelled traefik.enable=true are reported.
	ExposedByDefault bool
	// HostAddress is where containers that use host networking are reached.
	HostAddress string
}

// Agent watches one Docker host and keeps it connected to the hub. Create it with
// New.
type Agent struct {
	cfg    Config
	docker *docker.Client

	mu         sync.Mutex
	containers map[string]docker.Container // everything on this host
	report     []docker.Container          // what the hub may see and reach
	changed    chan struct{}               // closed when report changes

	connected atomic.Bool
}

// New returns an agent for the Docker host behind client. Call Run to start it.
func New(cfg Config, client *docker.Client) *Agent {
	return &Agent{cfg: cfg, docker: client, changed: make(chan struct{})}
}

// Connected reports whether the hub has accepted this agent and the connection
// is up.
func (a *Agent) Connected() bool { return a.connected.Load() }

// Run serves until ctx is cancelled, reconnecting as needed.
func (a *Agent) Run(ctx context.Context) {
	go a.docker.Watch(ctx, a.setContainers)

	// Reporting an empty host would make the hub drop its routes, so wait.
	a.mu.Lock()
	first := a.changed
	a.mu.Unlock()
	select {
	case <-first:
	case <-ctx.Done():
		return
	}

	const minDelay, maxDelay = time.Second, 30 * time.Second
	delay := minDelay
	for ctx.Err() == nil {
		started := time.Now()
		err := a.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > maxDelay {
			delay = minDelay
		}
		wait := delay/2 + rand.N(delay/2)
		slog.Warn("Not connected to the hub", "hub", a.cfg.Hub, "error", err, "retry_in", wait.Round(time.Millisecond))
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		delay = min(delay*2, maxDelay)
	}
}

// setContainers records the host's containers and wakes the session so that it
// reports them.
func (a *Agent) setContainers(all []docker.Container) {
	byID := make(map[string]docker.Container, len(all))
	var report []docker.Container
	for _, c := range all {
		byID[c.ID] = c
		enable := strings.ToLower(c.Label("traefik.enable"))
		if enable == "false" || (enable == "" && !a.cfg.ExposedByDefault) {
			continue
		}
		// Host-side port bindings mean nothing to the hub.
		c = c.Clone()
		for port := range c.NetworkSettings.Ports {
			c.NetworkSettings.Ports[port] = nil
		}
		report = append(report, c)
	}
	a.mu.Lock()
	a.containers, a.report = byID, report
	close(a.changed)
	a.changed = make(chan struct{})
	a.mu.Unlock()
	slog.Info("Containers updated", "total", len(all), "reported", len(report))
}

// dial connects to the hub and verifies its identity.
func (a *Agent) dial(ctx context.Context) (*tls.Conn, error) {
	serverName := a.cfg.ServerName
	if serverName == "" {
		serverName, _, _ = net.SplitHostPort(a.cfg.Hub)
	}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 10 * time.Second},
		Config: &tls.Config{
			ServerName: serverName,
			MinVersion: tls.VersionTLS13,
			NextProtos: []string{wire.ALPN},
			// The hub's certificate is self-signed. It is checked against the
			// key hash in the token instead of a certificate authority.
			InsecureSkipVerify: true,
			VerifyConnection: func(state tls.ConnectionState) error {
				return verifyPin(state.PeerCertificates, a.cfg.Token.Pin)
			},
		},
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp", a.cfg.Hub)
	if err != nil {
		return nil, err
	}
	return conn.(*tls.Conn), nil
}

// verifyPin checks that the server's public key is the one named in the token.
func verifyPin(chain []*x509.Certificate, pin [sha256.Size]byte) error {
	if len(chain) > 0 {
		sum := sha256.Sum256(chain[0].RawSubjectPublicKeyInfo)
		if subtle.ConstantTimeCompare(sum[:], pin[:]) == 1 {
			return nil
		}
	}
	return errors.New("the server's key does not match the token: this is not the hub that issued it")
}

// session runs one connection to the hub, from the handshake until it ends.
func (a *Agent) session(ctx context.Context) error {
	conn, err := a.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	hello := wire.Hello{Name: a.cfg.Token.Name, Secret: a.cfg.Token.Secret, Version: a.cfg.Version}
	if err := wire.Write(conn, hello); err != nil {
		return err
	}
	var welcome wire.Welcome
	if err := wire.Read(conn, wire.MaxHandshake, &welcome); err != nil {
		return fmt.Errorf("handshake: %w", err)
	}
	if welcome.Error != "" {
		return fmt.Errorf("the hub refused this agent: %s", welcome.Error)
	}
	_ = conn.SetDeadline(time.Time{})

	mux, err := yamux.Client(conn, tunnel.Config(1<<16), nil)
	if err != nil {
		return err
	}
	defer mux.Close()
	control, err := mux.OpenStream(ctx)
	if err != nil {
		return err
	}

	a.connected.Store(true)
	defer a.connected.Store(false)
	slog.Info("Connected to the hub", "hub", a.cfg.Hub, "name", a.cfg.Token.Name)

	go func() {
		for {
			stream, err := mux.AcceptStream()
			if err != nil {
				return
			}
			go a.serve(ctx, stream)
		}
	}()

	for {
		a.mu.Lock()
		report, changed := a.report, a.changed
		a.mu.Unlock()
		if err := wire.Write(control, wire.Update{Containers: report}); err != nil {
			return err
		}
		select {
		case <-changed:
		case <-mux.CloseChan():
			return errors.New("connection lost")
		case <-ctx.Done():
			// Tell the hub, so that it drops the routes now rather than after
			// its grace period, and wait for it to hang up.
			if wire.Write(control, wire.Update{Bye: true}) == nil {
				select {
				case <-mux.CloseChan():
				case <-time.After(2 * time.Second):
				}
			}
			return ctx.Err()
		}
	}
}

// serve handles one stream opened by the hub: it reads which endpoint is wanted,
// connects to it and relays until either side is done.
func (a *Agent) serve(ctx context.Context, stream *yamux.Stream) {
	_ = stream.SetReadDeadline(time.Now().Add(10 * time.Second))
	var open wire.Open
	if err := wire.Read(stream, wire.MaxHandshake, &open); err != nil {
		_ = stream.Reset()
		return
	}
	_ = stream.SetReadDeadline(time.Time{})

	address, err := a.resolve(open)
	var conn net.Conn
	if err == nil {
		conn, err = (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, open.Proto, address)
	}
	if err != nil {
		slog.Warn("Cannot reach container", "container", shortID(open.Container), "proto", open.Proto, "port", open.Port, "error", err)
		_ = stream.Reset()
		return
	}
	switch conn := conn.(type) {
	case *net.TCPConn:
		tunnel.Splice(conn, stream)
	case *net.UDPConn:
		relayUDP(conn, stream)
	}
}

// relayUDP runs until the hub closes the stream, which it does when the flow is idle.
func relayUDP(conn *net.UDPConn, stream *yamux.Stream) {
	defer conn.Close()
	defer stream.Reset()
	go func() {
		defer stream.Reset()
		buf := make([]byte, 65535)
		for {
			n, err := conn.Read(buf)
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err != nil {
				// Typically an ICMP "port unreachable"; the container may come back.
				time.Sleep(10 * time.Millisecond)
				continue
			}
			if tunnel.WriteDatagram(stream, buf[:n]) != nil {
				return
			}
		}
	}()
	buf := make([]byte, 65535)
	for {
		n, err := tunnel.ReadDatagram(stream, buf)
		if err != nil {
			return
		}
		_, _ = conn.Write(buf[:n])
	}
}

// resolve turns a hub request into an address, refusing anything other than a
// port that a reported container offers to Traefik.
func (a *Agent) resolve(open wire.Open) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.report, func(c docker.Container) bool { return c.ID == open.Container })
	if i < 0 {
		return "", errors.New("container is not reported by this agent")
	}
	if !slices.Contains(a.report[i].Endpoints(), open.Endpoint) {
		return "", errors.New("port is not used by the container's Traefik labels")
	}
	ip, err := a.address(a.containers[open.Container], localPrefixes(), 0)
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(ip, strconv.Itoa(open.Port)), nil
}

// address picks the IP address at which this agent reaches c. It prefers the
// network named by the traefik.docker.network label, then a network in local,
// then any other. The depth bounds chains of containers that share a network.
func (a *Agent) address(c docker.Container, local []netip.Prefix, depth int) (string, error) {
	mode := c.HostConfig.NetworkMode
	if mode == "host" {
		return a.cfg.HostAddress, nil
	}
	if ref, ok := strings.CutPrefix(mode, "container:"); ok {
		for _, other := range a.containers {
			if depth < 5 && (other.ID == ref || strings.TrimPrefix(other.Name, "/") == ref) {
				return a.address(other, local, depth+1)
			}
		}
		return "", fmt.Errorf("container %q, whose network is shared, was not found", shortID(ref))
	}

	wanted := c.Label("traefik.docker.network")
	names := make([]string, 0, len(c.NetworkSettings.Networks))
	for name := range c.NetworkSettings.Networks {
		names = append(names, name)
	}
	slices.Sort(names)
	best, bestScore := "", 0
	for _, name := range names {
		network := c.NetworkSettings.Networks[name]
		if network == nil {
			continue
		}
		address := network.IPAddress
		if address == "" {
			address = network.GlobalIPv6Address
		}
		ip, err := netip.ParseAddr(address)
		if err != nil {
			continue
		}
		score := 1
		if slices.ContainsFunc(local, func(p netip.Prefix) bool { return p.Contains(ip) }) {
			score = 2 // The agent is attached to this network.
		}
		if name == wanted {
			score = 3
		}
		if score > bestScore {
			best, bestScore = address, score
		}
	}
	if best == "" {
		return "", errors.New("container has no network address")
	}
	return best, nil
}

// localPrefixes returns the subnets that this process is attached to.
func localPrefixes() []netip.Prefix {
	addrs, _ := net.InterfaceAddrs()
	var out []netip.Prefix
	for _, addr := range addrs {
		if p, err := netip.ParsePrefix(addr.String()); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// shortID abbreviates a container ID the way the docker command does.
func shortID(id string) string { return id[:min(12, len(id))] }
