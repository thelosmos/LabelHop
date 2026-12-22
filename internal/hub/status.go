package hub

import (
	"log/slog"
	"maps"
	"slices"
	"strings"
)

// status collects what the "status" command prints.
func (h *Hub) status() Status {
	out := Status{Agents: []AgentStatus{}, Containers: []ContainerStatus{}}
	known, err := h.credentials.Agents()
	if err != nil {
		slog.Error("Cannot read the agent list", "error", err)
	}

	h.mu.Lock()
	for _, name := range slices.Sorted(maps.Keys(known)) {
		status := AgentStatus{Name: name}
		if s := h.sessions[name]; s != nil {
			status.Online, status.Remote, status.Version, status.Since = true, s.remote, s.version, &s.since
		}
		out.Agents = append(out.Agents, status)
	}
	h.mu.Unlock()

	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for _, agent := range slices.Sorted(maps.Keys(h.store.agents)) {
		for _, c := range h.store.agents[agent] {
			status := ContainerStatus{Host: agent, Name: strings.TrimPrefix(c.Name, "/"), State: c.State.Status}
			for _, e := range c.Endpoints() {
				status.Endpoints = append(status.Endpoints, EndpointStatus{e, h.store.ports[portKey{remoteKey{agent, c.ID}, e.Port}]})
			}
			out.Containers = append(out.Containers, status)
		}
	}
	return out
}
