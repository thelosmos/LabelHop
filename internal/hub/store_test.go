package hub

import (
	"net/netip"
	"testing"

	"github.com/thelosmos/LabelHop/internal/docker"
)

func compose(id, project, service, image string, labels map[string]string) docker.Container {
	c := docker.Container{ID: id, Name: "/" + project + "-" + service + "-1", State: docker.State{Status: "running", Running: true}}
	c.Config.Image = image
	c.Config.Labels = map[string]string{composeProject: project, composeService: service}
	for k, v := range labels {
		c.Config.Labels[k] = v
	}
	c.HostConfig.NetworkMode = project + "_default"
	c.NetworkSettings.Ports = map[string][]docker.PortBinding{"80/tcp": nil}
	c.NetworkSettings.Networks = map[string]*docker.Network{project + "_default": {IPAddress: "172.18.0.2"}}
	return c
}

func testStore() (*store, *map[forward]bool) {
	var got map[forward]bool
	s := newStore(netip.MustParseAddr("10.0.0.2"), func(f map[forward]bool) { got = f })
	return s, &got
}

func find(t *testing.T, s *store, id string) docker.Container {
	t.Helper()
	list, _, _ := s.snapshot()
	for _, c := range list {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("container %s is missing", id)
	return docker.Container{}
}

func TestRemoteContainerPointsAtHub(t *testing.T) {
	s, forwards := testStore()
	original := compose("a", "shop", "web", "shop", nil)
	original.HostConfig.NetworkMode = "host"
	s.setAgent("one", []docker.Container{original})

	c := find(t, s, "a")
	if c.HostConfig.NetworkMode != "bridge" || c.NetworkSettings.Networks["bridge"].IPAddress != "10.0.0.2" {
		t.Errorf("host networking was not rewritten: %+v", c)
	}
	if len(*forwards) != 1 {
		t.Fatalf("forwards are %v", *forwards)
	}
	for f := range *forwards {
		if f.Port != 80 || f.hubPort < firstPort || f.hubPort > lastPort {
			t.Errorf("unexpected forward %+v", f)
		}
	}
	if original.HostConfig.NetworkMode != "host" {
		t.Error("the stored container was modified")
	}

	original.State = docker.State{Status: "exited"}
	s.setAgent("one", []docker.Container{original})
	if len(*forwards) != 0 {
		t.Error("a stopped container still has a listener")
	}
}

func TestSameNameOnTwoHosts(t *testing.T) {
	route := func(host string) map[string]string {
		return map[string]string{"traefik.http.routers.r.rule": "Host(`" + host + "`)"}
	}
	name := func(s *store, id string) string { return serviceName(find(t, s, id)) }

	s, _ := testStore()
	s.setLocal([]docker.Container{compose("local", "app", "web", "x", route("a"))})
	s.setAgent("one", []docker.Container{
		compose("replica", "app", "web", "x", route("a")),
		compose("other", "app", "api", "x", nil),
	})
	s.setAgent("two", []docker.Container{
		compose("different", "app", "web", "x", route("b")),
		compose("otherimage", "app", "api", "y", nil),
	})
	if name(s, "replica") != name(s, "local") {
		t.Error("a replica on another host must share the service")
	}
	if name(s, "different") != "web-app-two" {
		t.Errorf("a different app must not join the service, got %s", name(s, "different"))
	}
	if name(s, "other") != "api-app" || name(s, "otherimage") != "api-app-two" {
		t.Error("containers without Traefik labels must be told apart by image")
	}
}

func TestContainerSeenTwiceIsListedOnce(t *testing.T) {
	s, _ := testStore()
	c := compose("same", "app", "web", "x", nil)
	s.setLocal([]docker.Container{c})
	s.setAgent("one", []docker.Container{c})
	if list, _, _ := s.snapshot(); len(list) != 1 || list[0].NetworkSettings.Networks["app_default"].IPAddress != "172.18.0.2" {
		t.Errorf("got %+v", list)
	}
}

func TestPortsAreStableAcrossRestarts(t *testing.T) {
	c := compose("a", "shop", "web", "shop", nil)
	first, one := testStore()
	first.setAgent("one", []docker.Container{c})
	second, two := testStore()
	second.setAgent("two", []docker.Container{compose("b", "x", "y", "z", nil)})
	second.setAgent("one", []docker.Container{c})
	for f := range *one {
		if !(*two)[f] {
			t.Errorf("%+v moved after a restart: %v", f, *two)
		}
	}
}
