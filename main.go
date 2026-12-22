// Command labelhop lets one Traefik route to containers on several Docker
// hosts through their ordinary Traefik labels.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/thelosmos/LabelHop/internal/agent"
	"github.com/thelosmos/LabelHop/internal/docker"
	"github.com/thelosmos/LabelHop/internal/hub"
	"github.com/thelosmos/LabelHop/internal/wire"
)

var version = "dev"

const usage = `Usage: labelhop <command>

  hub                   run next to Traefik
  agent                 run on a remote Docker host
  token create <name>   let a host join; prints its token once
  token revoke <name>   disconnect a host and refuse its token
  token list            list the hosts that may join
  status                show connected hosts and their containers
  healthcheck           exit 0 when this container's hub or agent is healthy
  version               print the version
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// run executes the command named by args.
func run(args []string) error {
	var level slog.Level
	if err := level.UnmarshalText([]byte(env("LH_LOG_LEVEL", "info"))); err != nil {
		return fmt.Errorf("LH_LOG_LEVEL: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch strings.Join(args[:min(2, len(args))], " ") {
	case "hub":
		return runHub(ctx)
	case "agent":
		return runAgent(ctx)
	case "token create", "token revoke", "token list":
		return runToken(args[1:])
	case "status":
		return printStatus()
	case "healthcheck":
		return healthcheck()
	case "version":
		fmt.Println(version)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return errors.New("unknown command")
}

// env returns an environment variable, or fallback if it is unset or blank.
func env(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

// socketPath is where the hub serves its Docker API and the agent its health.
func socketPath() string { return env("LH_SOCKET", "/run/labelhop/docker.sock") }

// dataDir is where the hub keeps its key and agent list.
func dataDir() string { return env("LH_DATA", "/data") }

// dockerClient connects to the Docker host selected by DOCKER_HOST.
func dockerClient() (*docker.Client, error) {
	return docker.NewClient(env("DOCKER_HOST", "unix:///var/run/docker.sock"))
}

// hubAddress finds the address at which Traefik reaches this container.
func hubAddress() (netip.Addr, error) {
	if v := env("LH_ADVERTISE_ADDRESS", ""); v != "" {
		addr, err := netip.ParseAddr(v)
		if err != nil {
			return addr, fmt.Errorf("LH_ADVERTISE_ADDRESS: %w", err)
		}
		return addr, nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return netip.Addr{}, err
	}
	var found []netip.Addr
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLoopback() {
			found = append(found, p.Addr())
		}
	}
	if len(found) != 1 {
		return netip.Addr{}, fmt.Errorf("found %d IPv4 addresses %v: attach the hub to the one network it shares with Traefik, or set LH_ADVERTISE_ADDRESS", len(found), found)
	}
	return found[0], nil
}

// runHub implements the "hub" command.
func runHub(ctx context.Context) error {
	address, err := hubAddress()
	if err != nil {
		return err
	}
	grace, err := time.ParseDuration(env("LH_OFFLINE_GRACE", "15s"))
	if err != nil {
		return fmt.Errorf("LH_OFFLINE_GRACE: %w", err)
	}
	var local *docker.Client
	if os.Getenv("DOCKER_HOST") != "none" {
		if local, err = dockerClient(); err != nil {
			return err
		}
	}
	credentials, err := hub.OpenCredentials(dataDir())
	if err != nil {
		return err
	}
	h, err := hub.New(hub.Config{
		Listen: env("LH_LISTEN", ":7443"), Socket: socketPath(),
		Address: address, OfflineGrace: grace, Version: version,
	}, credentials, local)
	if err != nil {
		return err
	}
	return h.Run(ctx)
}

// runAgent implements the "agent" command.
func runAgent(ctx context.Context) error {
	raw := env("LH_TOKEN", "")
	if path := env("LH_TOKEN_FILE", ""); raw == "" && path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		raw = string(data)
	}
	if raw == "" {
		return errors.New("set LH_TOKEN or LH_TOKEN_FILE to a token from \"token create\"")
	}
	token, err := wire.ParseToken(raw)
	if err != nil {
		return err
	}
	address := env("LH_HUB", "")
	if _, _, err := net.SplitHostPort(address); err != nil {
		return errors.New("set LH_HUB to the hub's host:port, for example 192.168.1.10:7443")
	}
	exposed, err := strconv.ParseBool(env("LH_EXPOSED_BY_DEFAULT", "true"))
	if err != nil {
		return fmt.Errorf("LH_EXPOSED_BY_DEFAULT: %w", err)
	}
	client, err := dockerClient()
	if err != nil {
		return err
	}
	a := agent.New(agent.Config{
		Hub: address, ServerName: env("LH_SERVER_NAME", ""), Token: token, Version: version,
		ExposedByDefault: exposed, HostAddress: env("LH_HOST_ADDRESS", "127.0.0.1"),
	}, client)
	if err := serveAgentHealth(ctx, a); err != nil {
		return err
	}
	a.Run(ctx)
	return nil
}

// serveAgentHealth answers the healthcheck command.
func serveAgentHealth(ctx context.Context, a *agent.Agent) error {
	path := socketPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !a.Connected() {
			http.Error(w, "not connected to the hub", http.StatusServiceUnavailable)
		}
	})}
	go func() { _ = server.Serve(listener) }()
	context.AfterFunc(ctx, func() { _ = server.Close() })
	return nil
}

// getSocket requests path from the hub or agent running in this container.
func getSocket(path string) ([]byte, error) {
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath())
		},
	}}
	res, err := client.Get("http://labelhop" + path)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err == nil && res.StatusCode != http.StatusOK {
		err = errors.New(strings.TrimSpace(string(body)))
	}
	return body, err
}

// healthcheck implements the "healthcheck" command.
func healthcheck() error {
	_, err := getSocket("/_ping")
	return err
}

// runToken implements the "token" commands.
func runToken(args []string) error {
	credentials, err := hub.OpenCredentials(dataDir())
	if err != nil {
		return err
	}
	if args[0] == "list" {
		agents, err := credentials.Agents()
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "NAME\tCREATED")
		for name, record := range agents {
			fmt.Fprintf(w, "%s\t%s\n", name, record.Created.Format(time.RFC3339))
		}
		return w.Flush()
	}
	if len(args) != 2 {
		return fmt.Errorf("usage: labelhop token %s <name>", args[0])
	}
	if args[0] == "revoke" {
		if err := credentials.Revoke(args[1]); err != nil {
			return err
		}
		fmt.Printf("Revoked %s.\n", args[1])
		return nil
	}
	token, err := credentials.CreateToken(args[1])
	if err != nil {
		return err
	}
	fmt.Println(token)
	return nil
}

// printStatus implements the "status" command.
func printStatus() error {
	body, err := getSocket("/labelhop/status")
	if err != nil {
		return fmt.Errorf("cannot reach the hub: %w", err)
	}
	var status hub.Status
	if err := json.Unmarshal(body, &status); err != nil {
		return errors.New("this command only works in the hub container")
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "HOST\tSTATE\tFROM\tVERSION")
	for _, a := range status.Agents {
		state := "offline"
		if a.Online {
			state = "online"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", a.Name, state, a.Remote, a.Version)
	}
	fmt.Fprintln(w, "\nHOST\tCONTAINER\tSTATE\tPORTS (CONTAINER -> HUB)")
	for _, c := range status.Containers {
		var ports []string
		for _, e := range c.Endpoints {
			ports = append(ports, fmt.Sprintf("%d/%s -> %d", e.Port, e.Proto, e.HubPort))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", c.Host, c.Name, c.State, strings.Join(ports, ", "))
	}
	return w.Flush()
}
