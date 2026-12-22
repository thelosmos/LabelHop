package hub

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/thelosmos/LabelHop/internal/docker"
)

// apiVersion is the Docker API version offered to Traefik. Every Traefik v2 and
// v3 release speaks it or negotiates down to it.
const apiVersion = "1.44"

var versionPrefix = regexp.MustCompile(`^/v\d+\.\d+/`)

// apiHandler serves the read-only slice of the Docker API that Traefik's Docker
// provider uses, over the merged containers.
func (h *Hub) apiHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"Version": "labelhop-" + h.cfg.Version, "ApiVersion": apiVersion, "MinAPIVersion": "1.24",
			"Os": "linux", "Arch": "amd64",
		})
	})
	mux.HandleFunc("GET /containers/json", h.listContainers)
	mux.HandleFunc("GET /containers/{id}/json", h.inspectContainer)
	mux.HandleFunc("GET /events", h.streamEvents)
	mux.HandleFunc("GET /labelhop/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, h.status())
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", apiVersion)
		w.Header().Set("Ostype", "linux")
		if versionPrefix.MatchString(r.URL.Path) {
			r.URL.Path = versionPrefix.ReplaceAllString(r.URL.Path, "/")
		}
		mux.ServeHTTP(w, r)
	})
}

// listContainers implements GET /containers/json.
func (h *Hub) listContainers(w http.ResponseWriter, r *http.Request) {
	list, ready, _ := h.store.snapshot()
	if !ready || !h.settled() {
		// Traefik keeps its current routes and retries.
		apiError(w, http.StatusServiceUnavailable, "waiting for remote hosts to connect")
		return
	}
	all := r.URL.Query().Get("all")
	type item struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Image  string            `json:"Image"`
		State  string            `json:"State"`
		Labels map[string]string `json:"Labels"`
	}
	out := []item{}
	for _, c := range list {
		if c.State.Running || all == "1" || all == "true" {
			out = append(out, item{c.ID, []string{c.Name}, c.Config.Image, c.State.Status, c.Config.Labels})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// inspectContainer implements GET /containers/{id}/json. It accepts an ID or a
// name.
func (h *Hub) inspectContainer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	list, _, _ := h.store.snapshot()
	find := func(match func(docker.Container) bool) bool {
		for _, c := range list {
			if match(c) {
				writeJSON(w, http.StatusOK, c)
				return true
			}
		}
		return false
	}
	if find(func(c docker.Container) bool { return c.ID == id }) ||
		find(func(c docker.Container) bool { return strings.TrimPrefix(c.Name, "/") == id }) {
		return
	}
	apiError(w, http.StatusNotFound, "No such container: "+id)
}

// streamEvents sends one event per change. Traefik reacts to any "start" by
// listing all containers again, so the event need not say what changed.
func (h *Hub) streamEvents(w http.ResponseWriter, r *http.Request) {
	_, _, changed := h.store.snapshot()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	flusher := http.NewResponseController(w)
	send := func() error {
		now := time.Now()
		err := json.NewEncoder(w).Encode(map[string]any{
			"Type": "container", "Action": "start", "status": "start", "scope": "local",
			"Actor": map[string]any{"ID": "labelhop", "Attributes": map[string]string{}},
			"time":  now.Unix(), "timeNano": now.UnixNano(),
		})
		if err != nil {
			return err
		}
		return flusher.Flush()
	}
	// Traefik lists before it subscribes. An event straight away makes it list
	// again, which covers a change in between.
	if send() != nil {
		return
	}
	for {
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		case <-h.stopping:
			return
		}
		time.Sleep(50 * time.Millisecond) // Let a burst of changes settle.
		_, _, changed = h.store.snapshot()
		if send() != nil {
			return
		}
	}
}

// apiError writes an error in the Docker API's format.
func apiError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"message": message})
}

// writeJSON writes v as the JSON response body.
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
