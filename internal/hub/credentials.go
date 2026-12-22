package hub

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/thelosmos/LabelHop/internal/wire"
)

// Credentials is the hub's identity and the agents it accepts, kept on disk.
// Only hashes of agent secrets are stored.
type Credentials struct{ dir string }

// AgentRecord is what the hub keeps about an agent that may connect.
type AgentRecord struct {
	SecretHash string    `json:"secret_sha256"`
	Created    time.Time `json:"created"`
}

// OpenCredentials uses dir for storage, creating it if needed.
func OpenCredentials(dir string) (*Credentials, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Credentials{dir: dir}, nil
}

// Certificate loads the hub's key pair, creating it on first use.
func (c *Credentials) Certificate() (tls.Certificate, error) {
	path := filepath.Join(c.dir, "hub.pem")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if data, err = generateCertificate(); err != nil {
			return tls.Certificate{}, err
		}
		if err = writeNew(path, data); errors.Is(err, fs.ErrExist) {
			data, err = os.ReadFile(path) // Another process got there first.
		}
	}
	if err != nil {
		return tls.Certificate{}, err
	}
	cert, err := tls.X509KeyPair(data, data)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("%s: %w", path, err)
	}
	return cert, nil
}

// generateCertificate returns a new self-signed certificate and its key in PEM
// form.
func generateCertificate() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	// Agents pin the key, so the dates carry no meaning.
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "labelhop hub"},
		NotBefore:    time.Unix(0, 0),
		NotAfter:     time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})...,
	), nil
}

// writeNew creates path with its full content in one step, failing if it exists.
func writeNew(path string, data []byte) error {
	tmp, err := writeTemp(path, data)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Link(tmp, path)
}

// writeTemp writes data to a new private file next to path and returns its name.
func writeTemp(path string, data []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // Mode 0600.
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// agentsPath returns the location of the agent list.
func (c *Credentials) agentsPath() string { return filepath.Join(c.dir, "agents.json") }

// Agents returns the agents that may connect, by name.
func (c *Credentials) Agents() (map[string]AgentRecord, error) {
	agents := map[string]AgentRecord{}
	data, err := os.ReadFile(c.agentsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return agents, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &agents); err != nil {
		return nil, fmt.Errorf("%s: %w", c.agentsPath(), err)
	}
	return agents, nil
}

// saveAgents replaces the agent list in one step.
func (c *Credentials) saveAgents(agents map[string]AgentRecord) error {
	data, err := json.MarshalIndent(agents, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := writeTemp(c.agentsPath(), data)
	if err != nil {
		return err
	}
	return os.Rename(tmp, c.agentsPath())
}

// CreateToken registers an agent. The returned token can't be shown again.
func (c *Credentials) CreateToken(name string) (wire.Token, error) {
	cert, err := c.Certificate()
	if err != nil {
		return wire.Token{}, err
	}
	agents, err := c.Agents()
	if err != nil {
		return wire.Token{}, err
	}
	if _, ok := agents[name]; ok {
		return wire.Token{}, fmt.Errorf("%q already has a token, revoke it first to issue a new one", name)
	}
	token, err := wire.NewToken(name, sha256.Sum256(cert.Leaf.RawSubjectPublicKeyInfo))
	if err != nil {
		return wire.Token{}, err
	}
	agents[name] = AgentRecord{SecretHash: hashSecret(token.Secret), Created: time.Now().UTC().Truncate(time.Second)}
	return token, c.saveAgents(agents)
}

// Revoke removes an agent. A running hub notices and disconnects it.
func (c *Credentials) Revoke(name string) error {
	agents, err := c.Agents()
	if err != nil {
		return err
	}
	if _, ok := agents[name]; !ok {
		return fmt.Errorf("no agent is named %q", name)
	}
	delete(agents, name)
	return c.saveAgents(agents)
}

// hashSecret returns the form in which secrets are stored. A plain hash is enough
// because secrets are random and 256 bits long.
func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// matches compares hashes in constant time.
func (r AgentRecord) matches(secretHash string) bool {
	return subtle.ConstantTimeCompare([]byte(secretHash), []byte(r.SecretHash)) == 1
}
