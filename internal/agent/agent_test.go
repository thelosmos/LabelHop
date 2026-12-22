package agent

import (
	"testing"

	"github.com/thelosmos/LabelHop/internal/docker"
	"github.com/thelosmos/LabelHop/internal/wire"
)

func TestResolve(t *testing.T) {
	bridge := func(id string, labels map[string]string) docker.Container {
		c := docker.Container{ID: id, Name: "/" + id}
		c.Config.Labels = labels
		c.HostConfig.NetworkMode = "a"
		c.NetworkSettings.Ports = map[string][]docker.PortBinding{"80/tcp": nil}
		c.NetworkSettings.Networks = map[string]*docker.Network{"a": {IPAddress: "198.51.100.1"}, "b": {IPAddress: "203.0.113.1"}}
		return c
	}
	enabled := func(extra ...string) map[string]string {
		labels := map[string]string{"traefik.enable": "true"}
		for i := 0; i < len(extra); i += 2 {
			labels[extra[i]] = extra[i+1]
		}
		return labels
	}
	web := bridge("web", enabled())
	chosen := bridge("chosen", enabled("traefik.docker.network", "b"))
	host := bridge("host", enabled())
	host.HostConfig.NetworkMode = "host"
	shared := bridge("shared", enabled("traefik.http.services.s.loadbalancer.server.port", "81"))
	shared.HostConfig.NetworkMode = "container:hidden"
	shared.NetworkSettings = docker.NetworkSettings{}

	a := New(Config{HostAddress: "127.0.0.1"}, nil)
	a.setContainers([]docker.Container{web, chosen, host, shared, bridge("hidden", nil)})

	for _, tc := range []struct {
		id   string
		port int
		want string // empty when it must be refused
	}{
		{"web", 80, "198.51.100.1:80"},
		{"web", 22, ""},
		{"chosen", 80, "203.0.113.1:80"},
		{"host", 80, "127.0.0.1:80"},
		{"shared", 81, "198.51.100.1:81"},
		{"hidden", 80, ""},
		{"unknown", 80, ""},
	} {
		got, err := a.resolve(wire.Open{Container: tc.id, Endpoint: docker.Endpoint{Proto: "tcp", Port: tc.port}})
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s:%d: got %q, %v; want %q", tc.id, tc.port, got, err, tc.want)
		}
	}
}
