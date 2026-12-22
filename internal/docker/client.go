package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	debounce     = 100 * time.Millisecond
	resyncPeriod = time.Minute
	retryPeriod  = 2 * time.Second
)

var errNotFound = errors.New("not found")

// Client talks to a Docker Engine over a Unix socket or plain TCP. It only ever
// issues GET requests.
type Client struct {
	http *http.Client
	base string
}

// NewClient accepts the same forms as DOCKER_HOST: unix:///path or tcp://host:port.
func NewClient(host string) (*Client, error) {
	scheme, addr, ok := strings.Cut(host, "://")
	if !ok || addr == "" {
		return nil, fmt.Errorf("invalid Docker host %q, expected unix:///path or tcp://host:port", host)
	}
	switch scheme {
	case "unix":
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		return &Client{base: "http://docker", http: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", addr)
			},
		}}}, nil
	case "tcp", "http":
		return &Client{base: "http://" + addr, http: &http.Client{Transport: &http.Transport{
			DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		}}}, nil
	}
	return nil, fmt.Errorf("unsupported Docker host scheme %q", scheme)
}

// get requests path and returns the response if its status is 200. The caller
// closes the body.
func (c *Client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	return nil, fmt.Errorf("docker API %s: %s: %s", path, res.Status, bytes.TrimSpace(msg))
}

// getJSON requests path and decodes the response into out.
func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(out)
}

// Containers returns every container, running or not, sorted by ID.
func (c *Client) Containers(ctx context.Context) ([]Container, error) {
	var ids []struct {
		ID string `json:"Id"`
	}
	if err := c.getJSON(ctx, "/containers/json?all=1", &ids); err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(ids))
	for _, item := range ids {
		var ct Container
		err := c.getJSON(ctx, "/containers/"+url.PathEscape(item.ID)+"/json", &ct)
		if errors.Is(err, errNotFound) {
			continue // Removed since the list call.
		}
		if err != nil {
			return nil, err
		}
		out = append(out, ct)
	}
	slices.SortFunc(out, func(a, b Container) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Watch calls onChange with the full container list now and after every change,
// until ctx is cancelled. While Docker is unreachable the last list stands.
func (c *Client) Watch(ctx context.Context, onChange func([]Container)) {
	var last []byte
	refresh := func() error {
		list, err := c.Containers(ctx)
		if err != nil {
			return err
		}
		// Map keys are sorted when encoded, so equal lists encode equally.
		encoded, err := json.Marshal(list)
		if err != nil {
			return err
		}
		if last == nil || !bytes.Equal(encoded, last) {
			last = encoded
			onChange(list)
		}
		return nil
	}
	for ctx.Err() == nil {
		if err := c.follow(ctx, refresh); err != nil && ctx.Err() == nil {
			slog.Warn("Lost Docker, retrying", "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryPeriod):
		}
	}
}

// follow calls refresh once and then after every relevant Docker event, until ctx
// is cancelled or an error occurs.
func (c *Client) follow(ctx context.Context, refresh func() error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	filters, _ := json.Marshal(map[string][]string{
		"type": {"container", "network"},
		"event": {
			"create", "start", "die", "destroy", "rename", "pause", "unpause",
			"health_status", "connect", "disconnect",
		},
	})
	// Subscribe before listing so that no change falls between the two.
	res, err := c.get(ctx, "/events?filters="+url.QueryEscape(string(filters)))
	if err != nil {
		return err
	}
	defer res.Body.Close()

	changed := make(chan struct{}, 1)
	streamErr := make(chan error, 1)
	go func() {
		dec := json.NewDecoder(res.Body)
		for {
			var event json.RawMessage
			if err := dec.Decode(&event); err != nil {
				streamErr <- fmt.Errorf("event stream: %w", err)
				return
			}
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}()

	if err := refresh(); err != nil {
		return err
	}
	resync := time.NewTicker(resyncPeriod)
	defer resync.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-streamErr:
			return err
		case <-resync.C:
		case <-changed:
			time.Sleep(debounce)
			select {
			case <-changed:
			default:
			}
		}
		if err := refresh(); err != nil {
			return err
		}
	}
}
