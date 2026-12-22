package hub_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thelosmos/LabelHop/internal/agent"
	"github.com/thelosmos/LabelHop/internal/docker"
	"github.com/thelosmos/LabelHop/internal/hub"
	"github.com/thelosmos/LabelHop/internal/wire"
)

// fakeDocker serves one host-networked container with the given labels.
func fakeDocker(t *testing.T, labels map[string]string) *docker.Client {
	t.Helper()
	body := map[string]any{
		"Id": "app", "Name": "/app", "State": map[string]any{"Status": "running", "Running": true},
		"Config":     map[string]any{"Image": "app", "Labels": labels, "Env": []string{"PASSWORD=hunter2"}},
		"HostConfig": map[string]any{"NetworkMode": "host"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]any{body})
	})
	mux.HandleFunc("/containers/app/json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(body)
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.CloseClientConnections)
	client, err := docker.NewClient("tcp://" + server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

func TestTunnel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The application answers once the client has finished sending.
	app, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	go func() {
		for {
			conn, err := app.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				n, _ := io.Copy(io.Discard, conn)
				fmt.Fprintf(conn, "got %d", n)
			}()
		}
	}()
	appPort := app.Addr().(*net.TCPAddr).Port

	reserve, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := reserve.Addr().String()
	reserve.Close()

	dir := t.TempDir()
	credentials, err := hub.OpenCredentials(dir)
	if err != nil {
		t.Fatal(err)
	}
	token, err := credentials.CreateToken("one")
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "docker.sock")
	h, err := hub.New(hub.Config{
		Listen: listen, Socket: socket, Address: netip.MustParseAddr("127.0.0.1"), OfflineGrace: time.Second,
	}, credentials, nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		if err := h.Run(ctx); err != nil {
			t.Error(err)
		}
	}()

	start := func(token wire.Token) *agent.Agent {
		a := agent.New(agent.Config{
			Hub: listen, Token: token, ExposedByDefault: true, HostAddress: "127.0.0.1",
		}, fakeDocker(t, map[string]string{"traefik.http.services.app.loadbalancer.server.port": strconv.Itoa(appPort)}))
		go a.Run(ctx)
		return a
	}

	api := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	inspect := func() (int, string) {
		res, err := api.Get("http://docker/v1.44/containers/app/json")
		if err != nil {
			return 0, ""
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}

	impostor := token
	impostor.Secret = "wrong"
	if a := start(impostor); true {
		time.Sleep(300 * time.Millisecond)
		if code, _ := inspect(); a.Connected() || code != http.StatusNotFound {
			t.Fatal("a wrong secret was accepted")
		}
	}
	mitm := token
	mitm.Pin[0] ^= 1
	if a := start(mitm); true {
		time.Sleep(300 * time.Millisecond)
		if a.Connected() {
			t.Fatal("the agent trusted a hub with the wrong key")
		}
	}

	start(token)
	var body string
	eventually(t, "container shows up", func() bool {
		var code int
		code, body = inspect()
		return code == http.StatusOK
	})
	if strings.Contains(body, "hunter2") {
		t.Error("the container's environment left its host")
	}

	var c docker.Container
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", "127.0.0.1:"+c.Config.Labels["traefik.http.services.app.loadbalancer.server.port"])
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	_ = conn.(*net.TCPConn).CloseWrite()
	if reply, _ := io.ReadAll(conn); string(reply) != "got 1048576" {
		t.Errorf("the application answered %q", reply)
	}

	if err := credentials.Revoke("one"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "revoked agent is dropped", func() bool {
		code, _ := inspect()
		return code == http.StatusNotFound
	})
}
