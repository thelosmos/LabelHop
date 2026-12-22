package hub

import (
	"fmt"
	"hash/fnv"
	"log/slog"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/thelosmos/LabelHop/internal/docker"
)

const (
	composeProject = "com.docker.compose.project"
	composeService = "com.docker.compose.service"
)

// remoteKey identifies a container on a remote host.
type remoteKey struct{ agent, id string }

// Hub ports that stand in for container ports. The range stays below Linux's
// ephemeral ports, so outgoing connections never occupy one.
const (
	firstPort = 20000
	lastPort  = 32767
)

// portKey identifies a port of a remote container. TCP and UDP share the entry.
type portKey struct {
	remoteKey
	port int
}

// forward is a hub port that leads to an endpoint of a remote container.
type forward struct {
	remoteKey
	docker.Endpoint
	hubPort int
}

// store holds the containers of every host and presents them as one Docker host.
type store struct {
	address netip.Addr // where Traefik reaches the hub
	// listen opens and closes listeners so that they match the given set.
	listen func(map[forward]bool)

	updating sync.Mutex // serialises updates, including listener changes

	mu         sync.Mutex
	local      []docker.Container
	localReady bool
	agents     map[string][]docker.Container
	ports      map[portKey]int
	view       []docker.Container
	changed    chan struct{} // closed when view changes
	renamed    map[remoteKey]string
}

// newStore returns an empty store that sends Traefik to address.
func newStore(address netip.Addr, listen func(map[forward]bool)) *store {
	return &store{
		address: address, listen: listen,
		agents:  map[string][]docker.Container{},
		ports:   map[portKey]int{},
		changed: make(chan struct{}),
		renamed: map[remoteKey]string{},
	}
}

// setLocal replaces the containers of the hub's own host.
func (s *store) setLocal(list []docker.Container) {
	s.update(func() { s.local, s.localReady = list, true })
}

// setAgent replaces the containers of an agent's host.
func (s *store) setAgent(name string, list []docker.Container) {
	s.update(func() { s.agents[name] = list })
}

// removeAgent forgets an agent's containers.
func (s *store) removeAgent(name string) {
	s.update(func() { delete(s.agents, name) })
}

// snapshot returns the merged containers and a channel that closes on the next change.
func (s *store) snapshot() (list []docker.Container, ready bool, changed <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view, s.localReady, s.changed
}

// update applies a change, adjusts the listeners and publishes the new view.
func (s *store) update(apply func()) {
	s.updating.Lock()
	defer s.updating.Unlock()

	s.mu.Lock()
	apply()
	view, forwards := s.merge()
	s.mu.Unlock()

	// Listeners open before Traefik learns about them.
	s.listen(forwards)

	s.mu.Lock()
	s.view = view
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
}

// merge combines all hosts into the view for Traefik, and returns the hub ports
// that it depends on. The caller holds s.mu.
func (s *store) merge() ([]docker.Container, map[forward]bool) {
	view := slices.Clone(s.local)
	seen := map[string]bool{}
	names := nameRegistry{}
	for _, c := range s.local {
		seen[c.ID] = true
		names.claim("", c)
	}

	forwards := map[forward]bool{}
	present := map[remoteKey]bool{}
	usedPorts := map[portKey]bool{}
	for _, agent := range slices.Sorted(maps.Keys(s.agents)) {
		for _, c := range s.agents[agent] {
			if seen[c.ID] {
				continue // The agent watches a host that is already covered.
			}
			seen[c.ID] = true
			key := remoteKey{agent, c.ID}
			present[key] = true

			c = c.Clone()
			if !names.claim(agent, c) {
				before := serviceName(c)
				renameFor(agent, &c)
				if s.renamed[key] != before {
					s.renamed[key] = before
					slog.Warn("Another host has a different container with the same name, so this one's default Traefik service name changes",
						"host", agent, "container", strings.TrimPrefix(c.Name, "/"), "from", before, "to", serviceName(c))
				}
			}

			mapping := map[int]int{}
			for _, endpoint := range c.Endpoints() {
				pk := portKey{key, endpoint.Port}
				port, ok := s.hubPort(pk)
				if !ok {
					continue
				}
				usedPorts[pk] = true
				mapping[endpoint.Port] = port
				if c.State.Running {
					forwards[forward{key, endpoint, port}] = true
				}
			}
			s.standIn(&c, mapping)
			view = append(view, c)
		}
	}
	maps.DeleteFunc(s.ports, func(k portKey, _ int) bool { return !usedPorts[k] })
	maps.DeleteFunc(s.renamed, func(k remoteKey, _ string) bool { return !present[k] })
	return view, forwards
}

// standIn rewrites a remote container so that Traefik connects to the hub's
// ports instead, whichever of the container's networks it looks at.
func (s *store) standIn(c *docker.Container, mapping map[int]int) {
	c.MapPorts(mapping)
	ip := ""
	if c.State.Running {
		ip = s.address.String()
	}
	mode := c.HostConfig.NetworkMode
	if mode == "host" || strings.HasPrefix(mode, "container:") || len(c.NetworkSettings.Networks) == 0 {
		// Traefik would resolve these modes on its own host.
		c.NetworkSettings.Networks = map[string]*docker.Network{"bridge": {}}
	}
	c.HostConfig.NetworkMode = "bridge"
	for _, network := range c.NetworkSettings.Networks {
		network.IPAddress, network.GlobalIPv6Address = ip, ""
	}
}

// hubPort derives a port from the container's identity. The same container
// normally gets the same port after a hub restart, so the configuration that
// Traefik keeps in the meantime still leads to the right container.
func (s *store) hubPort(key portKey) (int, bool) {
	if p, ok := s.ports[key]; ok {
		return p, true
	}
	used := make(map[int]bool, len(s.ports))
	for _, p := range s.ports {
		used[p] = true
	}
	hash := fnv.New64a()
	fmt.Fprintf(hash, "%s/%s/%d", key.agent, key.id, key.port)
	const size = lastPort - firstPort + 1
	for i := range uint64(size) {
		if p := firstPort + int((hash.Sum64()+i)%size); !used[p] {
			s.ports[key] = p
			return p, true
		}
	}
	slog.Error("All hub ports are in use, some remote containers are ignored")
	return 0, false
}

// nameRegistry tracks which host first used each default service name.
//
// Traefik merges containers that share a service name into one load balancer.
// On a single host, only replicas share one. Across hosts, unrelated containers
// can, and merging those would send requests to the wrong application.
type nameRegistry map[string]*nameOwner

// nameOwner is the host that first used a name, with the fingerprints of its
// containers of that name.
type nameOwner struct {
	host         string
	fingerprints map[string]bool
}

// claim reports whether c may keep its name: it is free, belongs to the same
// host, or c is a replica of the container that holds it.
func (r nameRegistry) claim(host string, c docker.Container) bool {
	if strings.EqualFold(c.Label("traefik.enable"), "false") {
		return true // Traefik ignores it.
	}
	name, mark := serviceName(c), fingerprint(c)
	owner := r[name]
	if owner == nil {
		r[name] = &nameOwner{host: host, fingerprints: map[string]bool{mark: true}}
		return true
	}
	if owner.host == host {
		owner.fingerprints[mark] = true
		return true
	}
	return owner.fingerprints[mark]
}

// fingerprint is equal for containers that are replicas of one another: they
// have the same Traefik labels or, having none, the same image.
func fingerprint(c docker.Container) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(c.Config.Labels)) {
		if key := strings.ToLower(k); strings.HasPrefix(key, "traefik.") && key != "traefik.enable" {
			b.WriteString(key + "=" + c.Config.Labels[k] + "\n")
		}
	}
	if b.Len() == 0 {
		return "image=" + c.Config.Image
	}
	return b.String()
}

var separators = regexp.MustCompile(`[^\pL\pN]+`)

// serviceName is the name Traefik gives a container's default service.
func serviceName(c docker.Container) string {
	project, service := c.Config.Labels[composeProject], c.Config.Labels[composeService]
	if project != "" && service != "" {
		return normalize(service + "-" + project)
	}
	return normalize(c.Name)
}

// normalize applies the rule by which Traefik turns names into identifiers.
func normalize(name string) string {
	return strings.Trim(separators.ReplaceAllString(name, "-"), "-")
}

// renameFor appends the host to the name from which Traefik derives c's default
// service name. It modifies c's labels in place.
func renameFor(host string, c *docker.Container) {
	if c.Config.Labels[composeProject] != "" && c.Config.Labels[composeService] != "" {
		c.Config.Labels[composeProject] += "-" + host
	} else {
		c.Name += "-" + host
	}
}
