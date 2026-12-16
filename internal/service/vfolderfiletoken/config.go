package vfolderfiletokenservice

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
)

// MinKeyBytes is the shortest key: 256 bits.
const MinKeyBytes = 32

// Proxy is one Storage Proxy as the server config names it.
type Proxy struct {
	// ClientAPI is the address the clients send the token to.
	ClientAPI string `json:"client_api"`
	// Volumes are the names of the storage volumes the proxy serves.
	Volumes []string `json:"volumes"`
	// ActiveKID is the kid of the key that signs new tokens.
	ActiveKID string `json:"active_kid"`
	// Keys are the signing keys by kid, base64 of at least 32 bytes. A key that is no longer
	// active stays here until the tokens it signed expire, so the Storage Proxy can verify them.
	Keys map[string]string `json:"keys"`
}

// Config is the storage proxies section of the server config: the proxies by name, which is
// the aud of the tokens.
type Config struct {
	Proxies map[string]Proxy `json:"proxies"`
}

// ReadConfig reads the JSON file of the section.
func ReadConfig(file string) (Config, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return Config{}, fmt.Errorf("storage proxies file: %w", err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, fmt.Errorf("storage proxies file %s: %w", file, err)
	}
	return c, nil
}

// proxy is a validated Proxy.
type proxy struct {
	name      string
	clientAPI string
	activeKID string
	keys      map[string][]byte
}

// Registry finds the proxy that serves a volume. Build it with NewRegistry.
type Registry struct {
	byVolume map[string]*proxy
}

// NewRegistry validates the config. A proxy needs an absolute http or https address, an active
// key that is in its keys, and keys of at least MinKeyBytes. A volume belongs to one proxy.
// The error does not repeat a key.
func NewRegistry(c Config) (*Registry, error) {
	r := &Registry{byVolume: map[string]*proxy{}}
	for name, p := range c.Proxies {
		if name == "" {
			return nil, errors.New("storage proxy: the name is empty")
		}
		u, err := url.Parse(p.ClientAPI)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("storage proxy %q: client_api must be an absolute http or https address", name)
		}
		if _, ok := p.Keys[p.ActiveKID]; !ok || p.ActiveKID == "" {
			return nil, fmt.Errorf("storage proxy %q: active_kid is not in keys", name)
		}
		v := &proxy{name: name, clientAPI: p.ClientAPI, activeKID: p.ActiveKID, keys: map[string][]byte{}}
		for kid, enc := range p.Keys {
			key, err := base64.StdEncoding.DecodeString(enc)
			if err != nil {
				return nil, fmt.Errorf("storage proxy %q: key %q is not base64", name, kid)
			}
			if len(key) < MinKeyBytes {
				return nil, fmt.Errorf("storage proxy %q: key %q is shorter than %d bytes", name, kid, MinKeyBytes)
			}
			v.keys[kid] = key
		}
		for _, vol := range slices.Compact(slices.Sorted(slices.Values(p.Volumes))) {
			if other, dup := r.byVolume[vol]; dup {
				return nil, fmt.Errorf("storage volume %q is served by both %q and %q", vol, other.name, name)
			}
			r.byVolume[vol] = v
		}
	}
	return r, nil
}

// Empty reports whether no proxy is configured.
func (r *Registry) Empty() bool { return r == nil || len(r.byVolume) == 0 }

func (r *Registry) of(volume string) (*proxy, bool) {
	if r == nil {
		return nil, false
	}
	p, ok := r.byVolume[volume]
	return p, ok
}
