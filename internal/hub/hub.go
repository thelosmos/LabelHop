// Package hub runs next to Traefik. It gives Traefik a Docker API that covers
// the local host and every connected agent, and carries Traefik's connections
// to remote containers.
package hub

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/libp2p/go-yamux/v5"

	"github.com/thelosmos/LabelHop/internal/docker"
	"github.com/thelosmos/LabelHop/internal/tunnel"
	"github.com/thelosmos/LabelHop/internal/wire"
)

const (
	// startupWait is how long Traefik is held off after a start, so that
	// restarting the hub doesn't briefly remove every remote route.
	startupWait      = 5 * time.Second
	handshakeTimeout = 10 * time.Second
	maxHandshakes    = 128
	revokeCheck      = 2 * time.Second
)

// Config holds the hub's settings.
type Config struct {
	Listen       string
	Socket       string
	Address      netip.Addr    // the hub's address as seen by Traefik
	OfflineGrace time.Duration // how long routes outlive a lost connection
	Version      string
}

// Hub connects Traefik to the agents. Create it with New.
type Hub struct {
	cfg         Config
	credentials *Credentials
	docker      *docker.Client // nil when the local host is not covered
	store       *store
	started     time.Time
	stopping    chan struct{}

	// applying is held while an agent's containers are changed, so that a
	// replaced or revoked session can't write after its successor.
	applying sync.Mutex

	mu       sync.Mutex
	sessions map[string]*session
	lostAt   map[string]time.Time
	expected map[string]bool // agents not heard from since the start
}

// session is the live connection of one agent.
type session struct {
	mux        *yamux.Session
	secretHash string
	remote     string
	version    string
	since      time.Time
}

// New returns a hub that accepts the agents in credentials. If local is nil, the
// hub's own Docker host is left out. Call Run to start it.
func New(cfg Config, credentials *Credentials, local *docker.Client) (*Hub, error) {
	agents, err := credentials.Agents()
	if err != nil {
		return nil, err
	}
	h := &Hub{
		cfg: cfg, credentials: credentials, docker: local,
		started: time.Now(), stopping: make(chan struct{}),
		sessions: map[string]*session{}, lostAt: map[string]time.Time{}, expected: map[string]bool{},
	}
	for name := range agents {
		h.expected[name] = true
	}
	l := &listeners{address: cfg.Address, open: h.open, active: map[forward]io.Closer{}}
	h.store = newStore(cfg.Address, l.sync)
	return h, nil
}

// Run serves until ctx is cancelled or the hub can't do its job any more.
func (h *Hub) Run(ctx context.Context) error {
	cert, err := h.credentials.Certificate()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.cfg.Socket), 0o755); err != nil {
		return err
	}
	if err := os.Remove(h.cfg.Socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	api, err := net.Listen("unix", h.cfg.Socket)
	if err != nil {
		return err
	}
	defer api.Close()
	// Traefik may run as any user. The API is read-only, and the socket's volume
	// is mounted in Traefik alone.
	if err := os.Chmod(h.cfg.Socket, 0o666); err != nil {
		return err
	}
	agents, err := tls.Listen("tcp", h.cfg.Listen, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{wire.ALPN},
	})
	if err != nil {
		return err
	}
	defer agents.Close()

	if h.docker != nil {
		go h.docker.Watch(ctx, h.store.setLocal)
	} else {
		h.store.setLocal(nil)
	}
	go h.dropRevoked(ctx)

	failed := make(chan error, 2)
	server := &http.Server{Handler: h.apiHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { failed <- server.Serve(api) }()
	go func() { failed <- h.acceptAgents(agents) }()
	slog.Info("Hub ready", "agents", h.cfg.Listen, "docker_api", h.cfg.Socket, "address", h.cfg.Address)

	select {
	case <-ctx.Done():
		err = nil
	case err = <-failed:
	}
	close(h.stopping)
	_ = server.Close()
	return err
}

// settled reports whether every known agent had its chance to reconnect.
func (h *Hub) settled() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.expected) == 0 || time.Since(h.started) > startupWait
}

// acceptAgents serves connections from listener until it is closed.
func (h *Hub) acceptAgents(listener net.Listener) error {
	slots := make(chan struct{}, maxHandshakes)
	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		go func() {
			defer conn.Close()
			hello, record, err := h.authenticate(conn)
			<-slots
			if err != nil {
				slog.Warn("Refused a connection", "from", conn.RemoteAddr(), "error", err)
				return
			}
			h.serveAgent(conn, hello, record)
		}()
	}
}

// authenticate completes the handshake and returns the record that the agent's
// secret matched.
func (h *Hub) authenticate(conn net.Conn) (wire.Hello, AgentRecord, error) {
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	defer conn.SetDeadline(time.Time{})

	var hello wire.Hello
	if err := wire.Read(conn, wire.MaxHandshake, &hello); err != nil {
		return hello, AgentRecord{}, err
	}
	agents, err := h.credentials.Agents()
	if err != nil {
		slog.Error("Cannot read the agent list", "error", err)
		_ = wire.Write(conn, wire.Welcome{Error: "internal error"})
		return hello, AgentRecord{}, err
	}
	record, ok := agents[hello.Name]
	if !record.matches(hashSecret(hello.Secret)) || !ok {
		_ = wire.Write(conn, wire.Welcome{Error: "unknown or revoked token"})
		return hello, record, errors.New("unknown or revoked token")
	}
	return hello, record, wire.Write(conn, wire.Welcome{})
}

// serveAgent runs an authenticated connection until it ends.
func (h *Hub) serveAgent(conn net.Conn, hello wire.Hello, record AgentRecord) {
	name := hello.Name
	mux, err := yamux.Server(conn, tunnel.Config(4), nil)
	if err != nil {
		return
	}
	defer mux.Close()
	control, err := mux.AcceptStream()
	if err != nil {
		return
	}

	s := &session{
		mux: mux, secretHash: record.SecretHash, remote: conn.RemoteAddr().String(),
		version: hello.Version, since: time.Now(),
	}
	h.mu.Lock()
	previous := h.sessions[name]
	h.sessions[name] = s
	h.mu.Unlock()
	if previous != nil {
		// Either the old connection died unnoticed or two hosts share a token.
		slog.Warn("Agent connected again, closing its earlier connection", "name", name, "from", s.remote, "earlier", previous.remote)
		_ = previous.mux.Close()
	}
	slog.Info("Agent connected", "name", name, "from", s.remote, "version", s.version)

	bye := false
	for {
		var update wire.Update
		if err := wire.Read(control, wire.MaxUpdate, &update); err != nil {
			break
		}
		if update.Bye {
			bye = true
			break
		}
		if !h.apply(name, s, update.Containers) {
			return
		}
	}
	h.disconnected(name, s, bye)
}

// apply stores an agent's containers, unless s is no longer its session.
func (h *Hub) apply(name string, s *session, containers []docker.Container) bool {
	h.applying.Lock()
	defer h.applying.Unlock()
	h.mu.Lock()
	current := h.sessions[name] == s
	h.mu.Unlock()
	if !current {
		return false
	}
	h.store.setAgent(name, containers)
	h.mu.Lock()
	delete(h.expected, name)
	h.mu.Unlock()
	return true
}

// disconnected cleans up after s ends. An agent that said goodbye loses its routes
// at once, any other after the grace period.
func (h *Hub) disconnected(name string, s *session, bye bool) {
	h.applying.Lock()
	defer h.applying.Unlock()
	now := time.Now()
	h.mu.Lock()
	current := h.sessions[name] == s
	if current {
		delete(h.sessions, name)
		h.lostAt[name] = now
	}
	h.mu.Unlock()
	if !current {
		return
	}
	if bye {
		slog.Info("Agent left", "name", name)
		h.store.removeAgent(name)
		return
	}
	slog.Warn("Agent connection lost", "name", name, "routes_kept_for", h.cfg.OfflineGrace)
	time.AfterFunc(h.cfg.OfflineGrace, func() {
		h.applying.Lock()
		defer h.applying.Unlock()
		h.mu.Lock()
		offline := h.sessions[name] == nil && h.lostAt[name].Equal(now)
		h.mu.Unlock()
		if offline {
			slog.Warn("Agent still offline, removing its routes", "name", name)
			h.store.removeAgent(name)
		}
	})
}

// open starts a stream to an endpoint of a remote container. It returns before the
// agent has connected; if that fails, the agent resets the stream.
func (h *Hub) open(ctx context.Context, key remoteKey, endpoint docker.Endpoint) (*yamux.Stream, error) {
	h.mu.Lock()
	s := h.sessions[key.agent]
	h.mu.Unlock()
	if s == nil {
		return nil, fmt.Errorf("agent %q is offline", key.agent)
	}
	stream, err := s.mux.OpenStream(ctx)
	if err != nil {
		return nil, err
	}
	if err := wire.Write(stream, wire.Open{Container: key.id, Endpoint: endpoint}); err != nil {
		_ = stream.Reset()
		return nil, err
	}
	return stream, nil
}

// dropRevoked disconnects agents whose token was revoked or replaced.
func (h *Hub) dropRevoked(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(revokeCheck):
		}
		agents, err := h.credentials.Agents()
		if err != nil {
			slog.Error("Cannot read the agent list", "error", err)
			continue
		}
		var revoked []string
		h.applying.Lock()
		h.mu.Lock()
		for name, s := range h.sessions {
			if record, ok := agents[name]; !ok || !record.matches(s.secretHash) {
				revoked = append(revoked, name)
				_ = s.mux.Close()
				delete(h.sessions, name)
			}
		}
		h.mu.Unlock()
		for _, name := range revoked {
			slog.Info("Token revoked, agent disconnected", "name", name)
			h.store.removeAgent(name)
		}
		h.applying.Unlock()
	}
}

// Status describes the hub for the "status" command.
type Status struct {
	Agents     []AgentStatus     `json:"agents"`
	Containers []ContainerStatus `json:"containers"`
}

// AgentStatus describes one agent. Remote, Version and Since are set while it is
// online.
type AgentStatus struct {
	Name    string     `json:"name"`
	Online  bool       `json:"online"`
	Remote  string     `json:"remote,omitempty"`
	Version string     `json:"version,omitempty"`
	Since   *time.Time `json:"since,omitempty"`
}

// ContainerStatus describes one remote container.
type ContainerStatus struct {
	Host      string           `json:"host"`
	Name      string           `json:"name"`
	State     string           `json:"state"`
	Endpoints []EndpointStatus `json:"endpoints"`
}

// EndpointStatus pairs a container's endpoint with the hub port that leads to it.
type EndpointStatus struct {
	docker.Endpoint
	HubPort int `json:"hub_port"`
}
