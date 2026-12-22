package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// BackendVFS is the backend name of a plain directory tree.
const BackendVFS = "vfs"

// Duration is a time.Duration written as a string such as "5s" in the config file.
type Duration time.Duration

// UnmarshalJSON reads a duration string.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("a duration is a string such as \"5s\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// VolumeFile is a volume of the config file.
type VolumeFile struct {
	Name string `json:"name"`
	Root string `json:"root"`
	// Backend is the volume backend. Empty means vfs.
	Backend string `json:"backend"`
}

// FilesFile is the limits of a request file of the config file.
type FilesFile struct {
	MaxFileSize   int      `json:"max_file_size"`
	MaxRequestTTL Duration `json:"max_request_ttl"`
}

// APIFile is the section of the Storage Proxy api of the config file.
type APIFile struct {
	ListenAddr         string   `json:"listen_addr"`
	ComponentTokenFile string   `json:"component_token_file"`
	ShutdownTimeout    Duration `json:"shutdown_timeout"`
	// HeartbeatPoll is the time between two reads of a heartbeat file, at least 100ms. Zero means 1s.
	HeartbeatPoll Duration `json:"heartbeat_poll"`
	// IndexSettle, IndexMaxAge and MaxListBody are the settings of the same names of the api. Zero means the default.
	IndexSettle Duration `json:"index_settle"`
	IndexMaxAge Duration `json:"index_max_age"`
	MaxListBody int      `json:"max_list_body"`
	// MaxReadFile is the setting of the same name of the api. Zero means 1 MiB.
	MaxReadFile int `json:"max_read_file"`
	// ClientListenAddr is the address of the clients. Empty means 127.0.0.1:6021.
	ClientListenAddr string `json:"client_listen_addr"`
	// FileTokenKeyFile is the file of the keys that verify the file tokens (ReadFileTokenKeys).
	// Empty means no key: every client request is 401.
	FileTokenKeyFile string `json:"file_token_key_file"`
	// AllowedOrigins are the origins of the CORS headers. Empty means no CORS header.
	AllowedOrigins []string `json:"allowed_origins"`
	// MaxListEntries is the most entries one listing returns. Zero means 1000.
	MaxListEntries int `json:"max_list_entries"`
	// ClientBodyReadTimeout, ClientResponseWriteTimeout, ClientTransferIdleTimeout and
	// ClientIdleTimeout are the settings of the same names of APIOptions. Zero means the default.
	ClientBodyReadTimeout      Duration `json:"client_body_read_timeout"`
	ClientResponseWriteTimeout Duration `json:"client_response_write_timeout"`
	ClientTransferIdleTimeout  Duration `json:"client_transfer_idle_timeout"`
	ClientIdleTimeout          Duration `json:"client_idle_timeout"`
	// ClientMaxUploadSize is the largest file of an upload in bytes. Zero means no limit.
	ClientMaxUploadSize int64 `json:"client_max_upload_size"`
}

// WorkerFile is the section of the Storage Proxy worker of the config file.
type WorkerFile struct {
	// DataGID is the group of every vfolder directory.
	DataGID *int `json:"data_gid"`
	// UID is the uid the worker must run as. Absent means it is not checked.
	UID *int `json:"uid"`
	// APIUID is the uid that must own a request file. Absent means it is not checked.
	APIUID *int `json:"api_uid"`
	// APIGID is the group of the `requests/` directory. Absent leaves it.
	APIGID            *int     `json:"api_gid"`
	KeySetFile        string   `json:"key_set_file"`
	MaxDepth          int      `json:"max_depth"`
	MaxStallRounds    int      `json:"max_stall_rounds"`
	Concurrency       int      `json:"concurrency"`
	ScanInterval      Duration `json:"scan_interval"`
	HeartbeatInterval Duration `json:"heartbeat_interval"`
	CleanupInterval   Duration `json:"cleanup_interval"`
	Retention         Duration `json:"retention"`
	ShutdownTimeout   Duration `json:"shutdown_timeout"`
	// UploadRetention is how long an upload stays after it last got bytes. Zero means 24h.
	UploadRetention Duration `json:"upload_retention"`
}

// File is the config file of the Storage Proxy.
type File struct {
	StorageProxyID uuid.UUID    `json:"storage_proxy_id"`
	Volumes        []VolumeFile `json:"volumes"`
	Files          FilesFile    `json:"files"`
	API            APIFile      `json:"api"`
	Worker         WorkerFile   `json:"worker"`
}

// ReadFile reads and parses the config file. An unknown field is an error.
func ReadFile(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return File{}, fmt.Errorf("config %s: %w", path, err)
	}
	return f, nil
}

func (f File) files() storageproxy.Options {
	return storageproxy.Options{MaxFileSize: f.Files.MaxFileSize, MaxRequestTTL: time.Duration(f.Files.MaxRequestTTL)}
}

func (f File) locations() []volume.Location {
	out := make([]volume.Location, len(f.Volumes))
	for i, v := range f.Volumes {
		out[i] = volume.Location{Name: v.Name, Root: v.Root}
	}
	return out
}

// APIOptions returns the options of the Storage Proxy api, with the component token read from
// its file.
func (f File) APIOptions() (APIOptions, error) {
	if f.API.ComponentTokenFile == "" {
		return APIOptions{}, fmt.Errorf("config: api.component_token_file is required")
	}
	raw, err := os.ReadFile(f.API.ComponentTokenFile)
	if err != nil {
		return APIOptions{}, fmt.Errorf("read the component token: %w", err)
	}
	var keys vfolder.FileTokenKeys
	if f.API.FileTokenKeyFile != "" {
		if keys, err = ReadFileTokenKeys(f.API.FileTokenKeyFile); err != nil {
			return APIOptions{}, err
		}
		// A directory the api makes has the data group, which one value of the config names.
		if f.Worker.DataGID == nil {
			return APIOptions{}, fmt.Errorf("config: worker.data_gid is required with api.file_token_key_file")
		}
	}
	return APIOptions{
		ClientListenAddr:           f.API.ClientListenAddr,
		ClientKeys:                 keys,
		DataGID:                    f.Worker.DataGID,
		AllowedOrigins:             f.API.AllowedOrigins,
		MaxListEntries:             f.API.MaxListEntries,
		ClientBodyReadTimeout:      time.Duration(f.API.ClientBodyReadTimeout),
		ClientResponseWriteTimeout: time.Duration(f.API.ClientResponseWriteTimeout),
		ClientTransferIdleTimeout:  time.Duration(f.API.ClientTransferIdleTimeout),
		ClientIdleTimeout:          time.Duration(f.API.ClientIdleTimeout),
		ClientMaxUploadSize:        f.API.ClientMaxUploadSize,
		StorageProxyID:             f.StorageProxyID,
		Volumes:                    f.locations(),
		Token:                      strings.TrimSpace(string(raw)),
		Files:                      f.files(),
		ListenAddr:                 f.API.ListenAddr,
		ShutdownTimeout:            time.Duration(f.API.ShutdownTimeout),
		HeartbeatPoll:              time.Duration(f.API.HeartbeatPoll),
		IndexSettle:                time.Duration(f.API.IndexSettle),
		IndexMaxAge:                time.Duration(f.API.IndexMaxAge),
		MaxListBody:                f.API.MaxListBody,
		MaxReadFile:                f.API.MaxReadFile,
	}, nil
}

// fileTokenKeyFile is the file token key file: the name of the Storage Proxy and the signing keys by
// kid, each standard base64, as `proxies.<name>.keys` of the storage proxies config of the Manager.
type fileTokenKeyFile struct {
	Name string            `json:"name"`
	Keys map[string]string `json:"keys"`
}

// ReadFileTokenKeys reads the file token key file
// `{"name": "<proxy name>", "keys": {"<kid>": "<base64>"}}`. An unknown field is an error. The
// error does not repeat a key.
func ReadFileTokenKeys(path string) (vfolder.FileTokenKeys, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return vfolder.FileTokenKeys{}, fmt.Errorf("read the file token keys: %w", err)
	}
	var f fileTokenKeyFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return vfolder.FileTokenKeys{}, fmt.Errorf("file token keys %s: %w", path, err)
	}
	if f.Name == "" || len(f.Keys) == 0 {
		return vfolder.FileTokenKeys{}, fmt.Errorf("file token keys %s: name and keys are required", path)
	}
	keys, err := vfolder.DecodeFileTokenKeys(f.Keys)
	if err != nil {
		return vfolder.FileTokenKeys{}, fmt.Errorf("file token keys %s: %w", path, err)
	}
	return vfolder.FileTokenKeys{Name: f.Name, Keys: keys}, nil
}

// keySetFile is the key set file: the worker keys by version, each standard base64.
type keySetFile struct {
	Keys []struct {
		Version int    `json:"version"`
		Key     string `json:"key"`
	} `json:"keys"`
}

// ReadKeySet reads the key set file `{"keys": [{"version": 1, "key": "<base64>"}]}`.
func ReadKeySet(path string) ([]storageproxy.Key, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the key set: %w", err)
	}
	var f keySetFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("key set %s: %w", path, err)
	}
	keys := make([]storageproxy.Key, 0, len(f.Keys))
	for _, k := range f.Keys {
		raw, err := base64.StdEncoding.DecodeString(k.Key)
		if err != nil {
			return nil, fmt.Errorf("key set %s: version %d is not base64", path, k.Version)
		}
		key, err := storageproxy.NewKey(k.Version, raw)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func orNegative(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

// WorkerOptions returns the options of the Storage Proxy worker, with the key set read from its file.
func (f File) WorkerOptions() (WorkerOptions, error) {
	if f.Worker.KeySetFile == "" {
		return WorkerOptions{}, fmt.Errorf("config: worker.key_set_file is required")
	}
	if f.Worker.DataGID == nil {
		return WorkerOptions{}, fmt.Errorf("config: worker.data_gid is required")
	}
	keys, err := ReadKeySet(f.Worker.KeySetFile)
	if err != nil {
		return WorkerOptions{}, err
	}
	volumes := make([]VolumeOptions, len(f.Volumes))
	for i, v := range f.Volumes {
		volumes[i] = VolumeOptions{Location: volume.Location{Name: v.Name, Root: v.Root}, Backend: v.Backend}
	}
	w := f.Worker
	return WorkerOptions{
		StorageProxyID:    f.StorageProxyID,
		Volumes:           volumes,
		Keys:              keys,
		Files:             f.files(),
		DataGID:           *w.DataGID,
		ExpectedUID:       orNegative(w.UID),
		APIUID:            orNegative(w.APIUID),
		APIGID:            orNegative(w.APIGID),
		MaxDepth:          w.MaxDepth,
		MaxStallRounds:    w.MaxStallRounds,
		Concurrency:       w.Concurrency,
		ScanInterval:      time.Duration(w.ScanInterval),
		HeartbeatInterval: time.Duration(w.HeartbeatInterval),
		CleanupInterval:   time.Duration(w.CleanupInterval),
		Retention:         time.Duration(w.Retention),
		ShutdownTimeout:   time.Duration(w.ShutdownTimeout),
		UploadRetention:   time.Duration(w.UploadRetention),
	}, nil
}

// sameRoot returns an error when two volumes have the same root or one root is inside another:
// one lock would serve a volume twice and the volumes would share their requests and their files.
func sameRoot(vols []volume.Location) error {
	roots := make([]string, len(vols))
	for i, v := range vols {
		resolved, err := filepath.EvalSymlinks(v.Root)
		if err != nil {
			continue
		}
		abs, err := filepath.Abs(resolved)
		if err != nil {
			continue
		}
		roots[i] = abs
		for j := range i {
			if roots[j] != "" && (within(roots[j], abs) || within(abs, roots[j])) {
				return fmt.Errorf("volumes %q and %q have roots that are the same or nested: %q and %q", vols[j].Name, v.Name, vols[j].Root, v.Root)
			}
		}
	}
	return nil
}

// within reports whether path is dir or below it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
