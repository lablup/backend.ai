package server_test

import (
	"net/http"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

func TestReadUsageAnswersTheFileAsItIs(t *testing.T) {
	e := newEnv(t)
	get := func(query, auth string) (int, string) {
		w := e.call(http.MethodGet, "/v1/usage"+query, auth, nil)
		return w.Code, w.Body.String()
	}
	auth := "Bearer " + token
	if code, body := get("?volume="+volumeName, auth); code != http.StatusNotFound {
		t.Errorf("no file = %d %s, want 404", code, body)
	}
	const content = `{"volume":"vol1",  "scopes":{}}`
	if err := volume.WriteUsage(e.root, []byte(content)); err != nil {
		t.Fatal(err)
	}
	if code, body := get("?volume="+volumeName, auth); code != http.StatusOK || body != content {
		t.Errorf("file = %d %q, want the bytes of the file", code, body)
	}
	if code, body := get("?volume=nope", auth); code != http.StatusNotFound {
		t.Errorf("volume not served = %d %s, want 404", code, body)
	}
	if code, body := get("", auth); code != http.StatusBadRequest {
		t.Errorf("no volume = %d %s, want 400", code, body)
	}
	if code, body := get("?volume="+volumeName, ""); code != http.StatusUnauthorized {
		t.Errorf("no token = %d %s, want 401", code, body)
	}
	if err := volume.WriteUsage(e.root, make([]byte, storageproxy.MaxUsageSize+1)); err != nil {
		t.Fatal(err)
	}
	if code, _ := get("?volume="+volumeName, auth); code != http.StatusBadRequest {
		t.Errorf("over size = %d, want 400", code)
	}
}
