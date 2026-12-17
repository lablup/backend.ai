package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"

	"github.com/google/uuid"

	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
)

// StorageProxyEntry is one Storage Proxy as the config of the worker names it.
type StorageProxyEntry struct {
	// ID is the storage proxy id the signed requests carry.
	ID uuid.UUID `json:"id"`
	// API is the address of the Storage Proxy api that takes the operation requests.
	API string `json:"api"`
	// ComponentToken is the token the requests to the Storage Proxy api carry.
	ComponentToken string `json:"component_token"`
	// RequesterUID is the uid of the folders the requests make. It is not 0.
	RequesterUID uint32 `json:"requester_uid"`
	// Volumes are the names of the volumes the Storage Proxy serves.
	Volumes []string `json:"volumes"`
}

// StorageProxies is the storage proxies section of the config of the worker: the Storage Proxies
// by name. The worker keys are not here: they are in the database, encrypted with a key of the
// config of the worker (Options.StorageProxyKeyEncryption).
type StorageProxies struct {
	Proxies map[string]StorageProxyEntry `json:"proxies"`
}

// LogValue logs the names, the addresses and the volumes; the tokens are hidden.
func (c StorageProxies) LogValue() slog.Value {
	attrs := make([]slog.Attr, 0, len(c.Proxies))
	for _, name := range slices.Sorted(maps.Keys(c.Proxies)) {
		p := c.Proxies[name]
		attrs = append(attrs, slog.Group(name, slog.String("id", p.ID.String()), slog.String("api", p.API), slog.Any("volumes", p.Volumes)))
	}
	return slog.GroupValue(attrs...)
}

// String is the logged form: the token is hidden.
func (c StorageProxies) String() string { return c.LogValue().String() }

// GoString is String.
func (c StorageProxies) GoString() string { return c.String() }

// ReadStorageProxies reads the JSON file of the section. An unknown key or a second value is an
// error.
func ReadStorageProxies(file string) (StorageProxies, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return StorageProxies{}, fmt.Errorf("read the storage proxies config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c StorageProxies
	if err := dec.Decode(&c); err != nil {
		return StorageProxies{}, fmt.Errorf("parse the storage proxies config %s: %w", file, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return StorageProxies{}, fmt.Errorf("parse the storage proxies config %s: %w", file, errors.New("text after the JSON value"))
	}
	return c, nil
}

// configs returns the proxies in the order of their names.
func (c StorageProxies) configs() []vfoldermachine.ProxyConfig {
	out := make([]vfoldermachine.ProxyConfig, 0, len(c.Proxies))
	for _, name := range slices.Sorted(maps.Keys(c.Proxies)) {
		p := c.Proxies[name]
		out = append(out, vfoldermachine.ProxyConfig{
			ID: p.ID, Name: name, URL: p.API, Token: p.ComponentToken, RequesterUID: p.RequesterUID, Volumes: p.Volumes,
		})
	}
	return out
}
