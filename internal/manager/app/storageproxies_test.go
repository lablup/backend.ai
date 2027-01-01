package app_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/manager/app"
)

func proxiesFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proxies.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func proxiesBody() string {
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	return `{"proxies":{"p":{"client_api":"https://p.example.com:6021","volumes":["v"],"active_kid":"k","keys":{"k":"` + key + `"}}}}`
}

func TestStorageProxiesFileFlagAndEnv(t *testing.T) {
	t.Parallel()
	path := proxiesFile(t, proxiesBody())
	for name, parse := range map[string]func() (app.Options, error){
		"flag": func() (app.Options, error) { return app.ParseOptions([]string{"-storage-proxies-file", path}) },
		"env": func() (app.Options, error) {
			return app.ParseOptionsEnv(nil, func(k string) string {
				if k == "BACKEND_AI_STORAGE_PROXIES_FILE" {
					return path
				}
				return ""
			})
		},
	} {
		o, err := parse()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p, ok := o.StorageProxies.Proxies["p"]; !ok || p.ClientAPI != "https://p.example.com:6021" || p.ActiveKID != "k" {
			t.Errorf("%s: proxies = %+v", name, o.StorageProxies)
		}
		o.Postgres = testPostgres()
		if _, err := o.Complete(); err != nil {
			t.Errorf("%s: Complete: %v", name, err)
		}
	}
}

func TestAWrongStorageProxiesFileFailsTheStart(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"unknown key": strings.Replace(proxiesBody(), `"volumes"`, `"volume":["v"],"volumes"`, 1),
		"text after":  proxiesBody() + "x",
		"not json":    "proxies",
	} {
		if _, err := app.ParseOptions([]string{"-storage-proxies-file", proxiesFile(t, body)}); err == nil {
			t.Errorf("%s: a wrong file was accepted", name)
		}
	}
	if _, err := app.ParseOptions([]string{"-storage-proxies-file", filepath.Join(t.TempDir(), "none.json")}); err == nil {
		t.Error("a missing file was accepted")
	}
	bad := strings.Replace(proxiesBody(), `"client_api":"https://p.example.com:6021"`, `"client_api":"p:6021"`, 1)
	o, err := app.ParseOptions([]string{"-storage-proxies-file", proxiesFile(t, bad)})
	if err != nil {
		t.Fatal(err)
	}
	o.Postgres = testPostgres()
	if _, err := o.Complete(); err == nil {
		t.Error("a relative client_api was accepted")
	}
}
