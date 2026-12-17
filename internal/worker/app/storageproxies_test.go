package app_test

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/worker/app"
)

func writeFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func proxiesBody(id uuid.UUID) string {
	return `{"proxies":{"sp":{"id":"` + id.String() + `","api":"https://sp.example.com:6022","component_token":"component-secret","requester_uid":1000,"volumes":["vol1"]}}}`
}

func keyEncryptionBody() string {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, secret.KeySize))
	return `{"write-provider-type":"config","config-provider":{"active-key-id":"w1","keys":{"w1":"` + key + `"}}}`
}

func TestStorageProxyFilesFlagsAndEnv(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	proxies := writeFile(t, "proxies.json", proxiesBody(id))
	keys := writeFile(t, "keys.json", keyEncryptionBody())
	o, err := app.ParseOptions([]string{"-storage-proxies-file", proxies, "-storage-proxy-key-encryption-file", keys})
	if err != nil {
		t.Fatal(err)
	}
	if p := o.StorageProxies.Proxies["sp"]; p.ID != id || p.API != "https://sp.example.com:6022" || p.RequesterUID != 1000 || len(p.Volumes) != 1 {
		t.Fatalf("proxies = %+v", o.StorageProxies)
	}
	if o.StorageProxyKeyEncryption.ConfigProvider == nil {
		t.Fatal("the key encryption config was not read")
	}
	o.Postgres = db.Options{URL: unreachableURL}
	if _, err := o.Complete(); err != nil {
		t.Fatalf("Complete() = %v", err)
	}
	if got := o.StorageProxies.String(); strings.Contains(got, "component-secret") || !strings.Contains(got, "sp") {
		t.Errorf("String() = %s, want the name and no token", got)
	}
	if got := o.StorageProxyKeyEncryption.LogValue().String(); strings.Contains(got, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, secret.KeySize))) {
		t.Errorf("the key encryption log value shows a key: %s", got)
	}
}

func TestStorageProxyFilesRejectAWrongFile(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	for name, body := range map[string]string{
		"unknown key": strings.Replace(proxiesBody(id), `"api"`, `"url":"x","api"`, 1),
		"text after":  proxiesBody(id) + "x",
		"not json":    "proxies",
	} {
		if _, err := app.ParseOptions([]string{"-storage-proxies-file", writeFile(t, "p.json", body)}); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestStorageProxiesNeedTheKeyEncryptionKeysAndAValidEntry(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	valid := app.StorageProxies{Proxies: map[string]app.StorageProxyEntry{
		"sp": {ID: id, API: "https://sp.example.com", ComponentToken: "t", RequesterUID: 1000, Volumes: []string{"v"}},
	}}
	opts, err := app.ParseOptions([]string{"-storage-proxy-key-encryption-file", writeFile(t, "k.json", keyEncryptionBody())})
	if err != nil {
		t.Fatal(err)
	}
	opts.Postgres = db.Options{URL: unreachableURL}

	noKeys := opts
	noKeys.StorageProxies = valid
	noKeys.StorageProxyKeyEncryption.ConfigProvider = nil
	if _, err := noKeys.Complete(); err == nil {
		t.Error("storage proxies without key encryption keys: want an error")
	}
	bad := opts
	bad.StorageProxies = app.StorageProxies{Proxies: map[string]app.StorageProxyEntry{"sp": {ID: id, API: "https://sp.example.com", ComponentToken: "t", Volumes: []string{"v"}}}}
	if _, err := bad.Complete(); err == nil {
		t.Error("a requester uid of 0: want an error")
	}
	good := opts
	good.StorageProxies = valid
	if _, err := good.Complete(); err != nil {
		t.Errorf("Complete() = %v", err)
	}
}

func TestWorkerStartsAndStopsWithAStorageProxy(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	opts, err := app.ParseOptions([]string{
		"-storage-proxies-file", writeFile(t, "proxies.json", proxiesBody(id)),
		"-storage-proxy-key-encryption-file", writeFile(t, "keys.json", keyEncryptionBody()),
	})
	if err != nil {
		t.Fatal(err)
	}
	opts.Postgres = db.Options{URL: unreachableURL}
	c, err := opts.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
