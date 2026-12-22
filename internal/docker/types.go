// Package docker is a minimal client for the parts of the Docker Engine API
// that Traefik's Docker provider relies on.
package docker

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Container is the subset of a "docker inspect" document that Traefik's Docker
// provider reads. Decoding into it and encoding it again drops everything else,
// notably environment variables, mounts and commands.
type Container struct {
	ID              string          `json:"Id"`
	Name            string          `json:"Name"`
	State           State           `json:"State"`
	Config          Config          `json:"Config"`
	HostConfig      HostConfig      `json:"HostConfig"`
	NetworkSettings NetworkSettings `json:"NetworkSettings"`
}

// State describes whether a container runs. Health is nil when the container has
// no health check.
type State struct {
	Status  string  `json:"Status"`
	Running bool    `json:"Running"`
	Health  *Health `json:"Health,omitempty"`
}

// Health holds the result of a container's own health check.
type Health struct {
	Status string `json:"Status"`
}

// Config holds the settings that come from a container's image and labels.
type Config struct {
	Image  string            `json:"Image"`
	Labels map[string]string `json:"Labels"`
}

// HostConfig holds the settings that depend on the container's host.
type HostConfig struct {
	NetworkMode string `json:"NetworkMode"`
}

// NetworkSettings lists a container's ports, keyed like "80/tcp", and its
// networks, keyed by name.
type NetworkSettings struct {
	Ports    map[string][]PortBinding `json:"Ports"`
	Networks map[string]*Network      `json:"Networks"`
}

// PortBinding is a host address on which a container port is published.
type PortBinding struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}

// Network is a container's attachment to one Docker network.
type Network struct {
	NetworkID         string `json:"NetworkID"`
	IPAddress         string `json:"IPAddress"`
	GlobalIPv6Address string `json:"GlobalIPv6Address"`
}

// Clone returns a copy that shares no mutable state with c.
func (c Container) Clone() Container {
	c.Config.Labels = maps.Clone(c.Config.Labels)
	c.NetworkSettings.Ports = maps.Clone(c.NetworkSettings.Ports)
	networks := make(map[string]*Network, len(c.NetworkSettings.Networks))
	for name, n := range c.NetworkSettings.Networks {
		if n != nil {
			cp := *n
			networks[name] = &cp
		}
	}
	c.NetworkSettings.Networks = networks
	return c
}

// Label looks a Traefik label up. Traefik treats its label names as case-insensitive.
func (c Container) Label(name string) string {
	if v, ok := c.Config.Labels[name]; ok {
		return v
	}
	for k, v := range c.Config.Labels {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// Endpoint is one port that Traefik may connect to on a container.
type Endpoint struct {
	Proto string `json:"proto"` // "tcp" or "udp"
	Port  int    `json:"port"`
}

var serviceLabel = regexp.MustCompile(`^traefik\.(http|tcp|udp)\.services\.([^.]+)\.(.+)$`)

// MapPorts replaces every port that Traefik would use according to mapping. The
// exposed ports are reduced to the lowest one, which is the one Traefik falls
// back to.
func (c *Container) MapPorts(mapping map[int]int) {
	for key, value := range c.Config.Labels {
		m := serviceLabel.FindStringSubmatch(strings.ToLower(key))
		if m == nil || (m[3] != "loadbalancer.server.port" && m[3] != "loadbalancer.healthcheck.port") {
			continue
		}
		port, _ := strconv.Atoi(strings.TrimSpace(value))
		if mapped, ok := mapping[port]; ok {
			c.Config.Labels[key] = strconv.Itoa(mapped)
		}
	}
	ports := map[string][]PortBinding{}
	if mapped, ok := mapping[c.lowestPort()]; ok {
		ports[strconv.Itoa(mapped)+"/tcp"] = nil
	}
	c.NetworkSettings.Ports = ports
}

// lowestPort returns the lowest exposed port, or 0 if there is none.
func (c Container) lowestPort() int {
	lowest := 0
	for p := range c.NetworkSettings.Ports {
		num, _, _ := strings.Cut(p, "/")
		if n, err := strconv.Atoi(num); err == nil && (lowest == 0 || n < lowest) {
			lowest = n
		}
	}
	return lowest
}

// Endpoints works out which ports Traefik's Docker provider will use for the
// container: ports named by service labels and, where a service names none, the
// lowest exposed port. No other port is reachable through the tunnel.
func (c Container) Endpoints() []Endpoint {
	type service struct{ hasPort, hasURL bool }
	services := map[string]map[string]*service{"http": {}, "tcp": {}, "udp": {}}
	mentioned := map[string]bool{}
	found := map[Endpoint]bool{}

	add := func(proto string, value string) {
		port, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || port < 1 || port > 65535 {
			return
		}
		transport := "tcp"
		if proto == "udp" {
			transport = "udp"
		}
		found[Endpoint{transport, port}] = true
	}

	for key, value := range c.Config.Labels {
		key = strings.ToLower(key)
		for _, proto := range []string{"http", "tcp", "udp"} {
			if strings.HasPrefix(key, "traefik."+proto+".") {
				mentioned[proto] = true
			}
		}
		m := serviceLabel.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		svc := services[m[1]][m[2]]
		if svc == nil {
			svc = &service{}
			services[m[1]][m[2]] = svc
		}
		switch m[3] {
		case "loadbalancer.server.port":
			svc.hasPort = true
			add(m[1], value)
		case "loadbalancer.server.url":
			svc.hasURL = true
		case "loadbalancer.healthcheck.port":
			add(m[1], value)
		}
	}
	// Traefik creates an HTTP service for every container that isn't TCP or UDP only.
	if !mentioned["tcp"] && !mentioned["udp"] {
		mentioned["http"] = true
	}

	lowest := c.lowestPort()
	for proto, byName := range services {
		needsDefault := mentioned[proto] && len(byName) == 0
		for _, svc := range byName {
			needsDefault = needsDefault || (!svc.hasPort && !svc.hasURL)
		}
		if needsDefault && lowest != 0 {
			add(proto, strconv.Itoa(lowest))
		}
	}

	return slices.SortedFunc(maps.Keys(found), func(a, b Endpoint) int {
		if a.Proto != b.Proto {
			return strings.Compare(a.Proto, b.Proto)
		}
		return a.Port - b.Port
	})
}
