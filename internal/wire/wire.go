// Package wire defines what the agent and the hub say to each other.
//
// The agent dials the hub over TLS 1.3 and checks the hub's public key against
// the pin in its token, then sends a Hello holding its secret. Once the hub has
// answered, the connection carries multiplexed streams: one opened by the agent
// for Updates, and one opened by the hub per proxied connection, each starting
// with an Open.
package wire

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/thelosmos/LabelHop/internal/docker"
)

const (
	// ALPN identifies the protocol and its version.
	ALPN = "labelhop/1"

	// MaxHandshake is the size limit in bytes of every message except Update.
	MaxHandshake = 4 << 10
	// MaxUpdate is the size limit in bytes of an Update.
	MaxUpdate = 32 << 20

	tokenPrefix = "lh1"
)

// Hello is the first message on a connection, from the agent.
type Hello struct {
	Name    string `json:"name"`
	Secret  string `json:"secret"`
	Version string `json:"version"`
}

// Welcome is the hub's answer to a Hello. An empty Error means accepted.
type Welcome struct {
	Error string `json:"error,omitempty"`
}

// Update carries the agent's complete container list, or announces that the
// agent is shutting down.
type Update struct {
	Containers []docker.Container `json:"containers"`
	Bye        bool               `json:"bye,omitempty"`
}

// Open asks the agent to connect a stream to a container.
type Open struct {
	Container string `json:"container"`
	docker.Endpoint
}

// Write sends v as a length-prefixed JSON message.
func Write(w io.Writer, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), body...))
	return err
}

// Read receives a message of at most limit bytes. It never reads past the message.
func Read(r io.Reader, limit uint32, v any) error {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return err
	}
	size := binary.BigEndian.Uint32(head[:])
	if size > limit {
		return fmt.Errorf("message of %d bytes exceeds the limit of %d", size, limit)
	}
	body, err := io.ReadAll(io.LimitReader(r, int64(size)))
	if err != nil {
		return err
	}
	if len(body) != int(size) {
		return io.ErrUnexpectedEOF
	}
	return json.Unmarshal(body, v)
}

// Token is what an agent needs to join: who it is, a secret that proves it, and
// the hash of the hub's public key so that the agent can tell the real hub.
type Token struct {
	Name   string
	Secret string
	Pin    [sha256.Size]byte
}

var validName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidateName reports whether name can identify an agent.
func ValidateName(name string) error {
	if !validName.MatchString(name) {
		return errors.New("name must be 1 to 63 lowercase letters, digits or hyphens")
	}
	return nil
}

// NewToken returns a token with a fresh random secret for the named agent. The
// pin is the SHA-256 hash of the hub's public key.
func NewToken(name string, pin [sha256.Size]byte) (Token, error) {
	if err := ValidateName(name); err != nil {
		return Token{}, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Token{}, err
	}
	return Token{Name: name, Secret: base64.RawURLEncoding.EncodeToString(secret), Pin: pin}, nil
}

// String encodes the token in the form that ParseToken accepts. The result holds
// the secret.
func (t Token) String() string {
	return strings.Join([]string{tokenPrefix, t.Name, t.Secret, base64.RawURLEncoding.EncodeToString(t.Pin[:])}, ".")
}

// ParseToken decodes the output of Token.String.
func ParseToken(s string) (Token, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) != 4 || parts[0] != tokenPrefix {
		return Token{}, errors.New("malformed token, copy the whole line printed by \"token create\"")
	}
	if err := ValidateName(parts[1]); err != nil {
		return Token{}, fmt.Errorf("malformed token: %w", err)
	}
	pin, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || len(pin) != sha256.Size || parts[2] == "" {
		return Token{}, errors.New("malformed token, it looks cut off")
	}
	return Token{Name: parts[1], Secret: parts[2], Pin: [sha256.Size]byte(pin)}, nil
}
