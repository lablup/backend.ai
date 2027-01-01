package app

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/secretcol/secretfile"
	workerstorageproxy "github.com/lablup/backend.ai/internal/store/worker/storageproxy"
)

// StorageProxyKeyCommand is the first argument of the admin command of the worker keys of the
// Storage Proxies.
const StorageProxyKeyCommand = "storage-proxy-key"

// StorageProxyKeyMain runs `worker storage-proxy-key <put|list>` for cmd/worker and returns the
// exit code. args follow the word storage-proxy-key.
func StorageProxyKeyMain(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runStorageProxyKey(ctx, args, keyProcess{getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr})
}

const storageProxyKeyUsage = `usage:
  worker storage-proxy-key put --proxy <storage proxy id> --version <n> --key-file <path> [flags]
  worker storage-proxy-key list [--proxy <storage proxy id>] [flags]
flags: --postgres-url (env BACKEND_AI_POSTGRES_URL), --storage-proxy-key-encryption-file (env BACKEND_AI_STORAGE_PROXY_KEY_ENCRYPTION_FILE)`

// keyProcess is what runStorageProxyKey takes from the operating system.
type keyProcess struct {
	getenv         func(string) string
	stdout, stderr io.Writer
}

// keyFlags are the flags of both subcommands.
type keyFlags struct {
	postgresURL string
	encryption  string
	proxy       string
	version     int
	keyFile     string
}

// runStorageProxyKey runs `worker storage-proxy-key <put|list>`. It runs outside the worker with
// the key encryption file of the worker (the same file as the worker's), so the key is encrypted
// under a key that only the worker config holds. `put` reads the key from a file (the key in base64,
// at least 32 bytes), stores it as the given version of the Storage Proxy and refuses a version that
// exists. `list` prints the Storage Proxy, the version and the creation time of each key and never
// the key. The DB role needs INSERT on storage_proxy_worker_keys for put and SELECT for list.
func runStorageProxyKey(ctx context.Context, args []string, p keyProcess) int {
	if len(args) == 0 || (args[0] != "put" && args[0] != "list") {
		_, _ = fmt.Fprintln(p.stderr, storageProxyKeyUsage)
		return 2
	}
	var f keyFlags
	fs := flag.NewFlagSet("storage-proxy-key "+args[0], flag.ContinueOnError)
	fs.SetOutput(p.stderr)
	fs.StringVar(&f.postgresURL, "postgres-url", p.getenv("BACKEND_AI_POSTGRES_URL"), "PostgreSQL URL (env BACKEND_AI_POSTGRES_URL)")
	fs.StringVar(&f.encryption, "storage-proxy-key-encryption-file", p.getenv("BACKEND_AI_STORAGE_PROXY_KEY_ENCRYPTION_FILE"), "JSON file of the key encryption keys of the worker keys (env BACKEND_AI_STORAGE_PROXY_KEY_ENCRYPTION_FILE)")
	fs.StringVar(&f.proxy, "proxy", "", "storage proxy id")
	if args[0] == "put" {
		fs.IntVar(&f.version, "version", 0, "version of the key")
		fs.StringVar(&f.keyFile, "key-file", "", "file with the key in base64")
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	var put putArgs
	var list uuid.UUID
	var err error
	if args[0] == "put" {
		put, err = readPutArgs(f)
	} else {
		list, err = readListArgs(f)
	}
	if err != nil {
		_, _ = fmt.Fprintf(p.stderr, "storage-proxy-key: %v\n", err)
		return 2
	}
	ks, err := openKeyStore(ctx, f)
	if err != nil {
		_, _ = fmt.Fprintf(p.stderr, "storage-proxy-key: %v\n", err)
		return 2
	}
	defer ks.Close()
	if args[0] == "list" {
		return listWorkerKeys(ctx, ks.Store, list, p)
	}
	return putWorkerKey(ctx, ks.Store, put, p)
}

// putArgs is what put stores: the key of the version of the Storage Proxy.
type putArgs struct {
	proxy   uuid.UUID
	version int32
	key     []byte
}

// readListArgs returns the Storage Proxy to list, uuid.Nil for all.
func readListArgs(f keyFlags) (uuid.UUID, error) {
	if f.proxy == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(f.proxy)
	if err != nil {
		return uuid.Nil, fmt.Errorf("--proxy: %w", err)
	}
	return id, nil
}

// readPutArgs checks the flags of put and reads the key file: the key in base64 that is a valid
// worker key of the version.
func readPutArgs(f keyFlags) (putArgs, error) {
	proxy, err := uuid.Parse(f.proxy)
	if err != nil || proxy == uuid.Nil {
		return putArgs{}, errors.New("--proxy must be the storage proxy id")
	}
	if f.version < 1 || f.keyFile == "" {
		return putArgs{}, errors.New("--version (1 or more) and --key-file are required")
	}
	text, err := os.ReadFile(f.keyFile)
	if err != nil {
		return putArgs{}, fmt.Errorf("read the key file: %w", err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	if err != nil {
		return putArgs{}, errors.New("the key file is not base64")
	}
	if _, err := storageproxy.NewKey(f.version, raw); err != nil {
		return putArgs{}, err
	}
	return putArgs{proxy: proxy, version: int32(f.version), key: raw}, nil
}

// keyStore is the store of the worker keys and the pool under it.
type keyStore struct {
	*workerstorageproxy.Store
	pool *pgxpool.Pool
}

// Close closes the pool.
func (k keyStore) Close() { k.pool.Close() }

// openKeyStore opens the pool and the store of the worker keys.
func openKeyStore(ctx context.Context, f keyFlags) (keyStore, error) {
	if f.postgresURL == "" || f.encryption == "" {
		return keyStore{}, errors.New("--postgres-url and --storage-proxy-key-encryption-file are required")
	}
	cfg, err := secretfile.Read(f.encryption)
	if err != nil {
		return keyStore{}, err
	}
	keys, err := cfg.Pool()
	if err != nil {
		return keyStore{}, err
	}
	pg, err := db.Options{URL: f.postgresURL}.Complete()
	if err != nil {
		return keyStore{}, err
	}
	pool, err := db.Open(ctx, pg)
	if err != nil {
		return keyStore{}, err
	}
	opened := false
	defer func() {
		if !opened {
			pool.Close()
		}
	}()
	store, err := workerstorageproxy.New(pool, keys)
	if err != nil {
		return keyStore{}, err
	}
	opened = true
	return keyStore{Store: store, pool: pool}, nil
}

func listWorkerKeys(ctx context.Context, store *workerstorageproxy.Store, proxy uuid.UUID, p keyProcess) int {
	versions, err := store.WorkerKeyVersions(ctx, proxy)
	if err != nil {
		_, _ = fmt.Fprintf(p.stderr, "storage-proxy-key: %v\n", err)
		return 1
	}
	for _, v := range versions {
		_, _ = fmt.Fprintf(p.stdout, "%s\t%d\t%s\n", v.StorageProxyID, v.Version, v.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"))
	}
	return 0
}

func putWorkerKey(ctx context.Context, store *workerstorageproxy.Store, a putArgs, p keyProcess) int {
	created, err := store.InsertWorkerKey(ctx, a.proxy, a.version, a.key)
	if err != nil {
		_, _ = fmt.Fprintf(p.stderr, "storage-proxy-key: %v\n", err)
		return 1
	}
	if !created {
		_, _ = fmt.Fprintf(p.stderr, "storage-proxy-key: version %d of the storage proxy %s exists; use the next version\n", a.version, a.proxy)
		return 1
	}
	_, _ = fmt.Fprintf(p.stdout, "stored version %d of the storage proxy %s\n", a.version, a.proxy)
	return 0
}
