package docker

import (
	"reflect"
	"testing"
)

func container(labels map[string]string, ports ...string) Container {
	c := Container{Config: Config{Labels: labels}}
	c.NetworkSettings.Ports = map[string][]PortBinding{}
	for _, p := range ports {
		c.NetworkSettings.Ports[p] = nil
	}
	return c
}

func TestEndpoints(t *testing.T) {
	for name, tc := range map[string]struct {
		c    Container
		want []Endpoint
	}{
		"no labels uses the lowest exposed port": {
			container(nil, "9000/tcp", "80/tcp"), []Endpoint{{"tcp", 80}},
		},
		"nothing exposed": {container(nil), nil},
		"labelled port hides exposed ones": {
			container(map[string]string{"Traefik.HTTP.Services.App.LoadBalancer.Server.Port": "3000"}, "22/tcp"),
			[]Endpoint{{"tcp", 3000}},
		},
		"router alone needs the default port": {
			container(map[string]string{"traefik.http.routers.app.rule": "Host(`a`)"}, "8080/tcp"),
			[]Endpoint{{"tcp", 8080}},
		},
		"udp only": {
			container(map[string]string{"traefik.udp.routers.dns.entrypoints": "dns"}, "53/udp"),
			[]Endpoint{{"udp", 53}},
		},
		"health check port": {
			container(map[string]string{
				"traefik.http.services.a.loadbalancer.server.port":      "80",
				"traefik.http.services.a.loadbalancer.healthcheck.port": "81",
			}), []Endpoint{{"tcp", 80}, {"tcp", 81}},
		},
		"url needs no port": {
			container(map[string]string{"traefik.http.services.a.loadbalancer.server.url": "http://x"}, "80/tcp"), nil,
		},
		"invalid port": {
			container(map[string]string{"traefik.http.services.a.loadbalancer.server.port": "70000"}), nil,
		},
	} {
		if got := tc.c.Endpoints(); len(got) != len(tc.want) || (len(got) > 0 && !reflect.DeepEqual(got, tc.want)) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestMapPorts(t *testing.T) {
	c := container(map[string]string{
		"traefik.http.services.a.loadbalancer.server.port": "3000",
		"traefik.http.routers.b.service":                   "3000",
	}, "80/tcp", "443/tcp")
	c.MapPorts(map[int]int{3000: 20001, 80: 20002})
	if got := c.Config.Labels["traefik.http.services.a.loadbalancer.server.port"]; got != "20001" {
		t.Errorf("service port is %s", got)
	}
	if got := c.Config.Labels["traefik.http.routers.b.service"]; got != "3000" {
		t.Errorf("unrelated label changed to %s", got)
	}
	if _, ok := c.NetworkSettings.Ports["20002/tcp"]; !ok || len(c.NetworkSettings.Ports) != 1 {
		t.Errorf("exposed ports are %v", c.NetworkSettings.Ports)
	}
}
