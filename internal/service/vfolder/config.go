package vfolderservice

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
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
	// Keys are the signing keys by kid, standard base64 of at least 32 bytes. A key that is no longer
	// active stays here until the tokens it signed expire, so the Storage Proxy can verify them.
	Keys map[string]string `json:"keys"`
}

// Config is the storage proxies section of the server config: the proxies by name, which is
// the aud of the tokens.
type Config struct {
	Proxies map[string]Proxy `json:"proxies"`
}

// String hides the key material: it lists the proxies without their keys.
func (c Config) String() string {
	names := slices.Sorted(maps.Keys(c.Proxies))
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = n + ": " + c.Proxies[n].String()
	}
	return "Config{" + strings.Join(parts, ", ") + "}"
}

// GoString is String.
func (c Config) GoString() string { return c.String() }

// String hides the key material: it lists the kids only.
func (p Proxy) String() string {
	return fmt.Sprintf("Proxy{client_api: %s, volumes: %v, active_kid: %s, kids: %v (keys hidden)}",
		p.ClientAPI, p.Volumes, p.ActiveKID, slices.Sorted(maps.Keys(p.Keys)))
}

// GoString is String.
func (p Proxy) GoString() string { return p.String() }

// LogValue logs the proxies with their addresses, volumes and kids; the key values are hidden.
func (c Config) LogValue() slog.Value {
	attrs := make([]slog.Attr, 0, len(c.Proxies))
	for _, name := range slices.Sorted(maps.Keys(c.Proxies)) {
		attrs = append(attrs, slog.Any(name, c.Proxies[name].LogValue()))
	}
	return slog.GroupValue(attrs...)
}

// LogValue logs the address, the volumes, the active kid and the kids; the key values are hidden.
func (p Proxy) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("client_api", p.ClientAPI),
		slog.Any("volumes", p.Volumes),
		slog.String("active_kid", p.ActiveKID),
		slog.Any("kids", slices.Sorted(maps.Keys(p.Keys))),
	)
}

// ReadConfig reads the JSON file of the section. An unknown key or a second value is an error.
func ReadConfig(file string) (Config, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return Config{}, fmt.Errorf("read the storage proxies config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("parse the storage proxies config %s: %w", file, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Config{}, fmt.Errorf("parse the storage proxies config %s: %w", file, errors.New("text after the JSON value"))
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
		if len(p.Volumes) == 0 {
			return nil, fmt.Errorf("storage proxy %q: volumes is empty", name)
		}
		if _, ok := p.Keys[p.ActiveKID]; !ok || p.ActiveKID == "" {
			return nil, fmt.Errorf("storage proxy %q: active_kid is not in keys", name)
		}
		v := &proxy{name: name, clientAPI: p.ClientAPI, activeKID: p.ActiveKID, keys: map[string][]byte{}}
		for kid, enc := range p.Keys {
			if kid == "" {
				return nil, fmt.Errorf("storage proxy %q: a key has an empty kid", name)
			}
			key, err := base64.StdEncoding.DecodeString(enc)
			if err != nil {
				return nil, fmt.Errorf("storage proxy %q: key %q is not base64", name, kid)
			}
			if len(key) < MinKeyBytes {
				return nil, fmt.Errorf("storage proxy %q: key %q is shorter than %d bytes", name, kid, MinKeyBytes)
			}
			v.keys[kid] = key
		}
		if slices.Contains(p.Volumes, "") {
			return nil, fmt.Errorf("storage proxy %q: a volume name is empty", name)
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
