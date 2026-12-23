package storageproxyclient_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient/clienttest"
)

func TestRefreshUsageSendsASignedRequest(t *testing.T) {
	e := newEnv(t)
	op := storageproxy.UsageOperationID(clienttest.Volume, e.clock.now)
	if _, err := e.client.RefreshUsage(context.Background(), clienttest.Volume, op); err != nil {
		t.Fatal(err)
	}
	seen := e.server.Seen()
	if len(seen) != 1 || seen[0].Operation != storageproxy.OperationRefreshUsage || seen[0].OperationID != op || seen[0].Volume != clienttest.Volume {
		t.Fatalf("requests = %+v", seen)
	}
	if got := e.client.Volumes(); !slices.Equal(got, []string{clienttest.Volume}) {
		t.Errorf("Volumes() = %v", got)
	}
}

func TestReadUsageStoresOnlyAVerifiedFile(t *testing.T) {
	e := newEnv(t)
	scope := "project:" + newID().String()
	at := time.Unix(1_800_000_000, 0).UTC()
	file := func(key storageproxy.Key, volume string) []byte {
		signed, err := storageproxy.SignUsage(key, storageproxy.Usage{Volume: volume, StorageProxyID: e.server.ID, UpdatedAt: at, Scopes: map[string]int64{scope: 7}})
		if err != nil {
			t.Fatal(err)
		}
		data, err := signed.Encode()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	read := func() (string, int64) {
		got, err := e.client.ReadUsage(context.Background(), clienttest.Volume)
		if err != nil {
			t.Fatal(err)
		}
		return got.Invalid, got.Usages.Bytes[scope]
	}
	if invalid, _ := read(); invalid == "" {
		t.Error("a missing file is valid")
	}
	e.server.SetUsage(file(e.keys.keys[1], clienttest.Volume))
	if invalid, size := read(); invalid != "" || size != 7 {
		t.Errorf("signed file = %q, %d", invalid, size)
	}
	for name, data := range map[string][]byte{
		"signed with another key": file(mustKey(t, 2, 'z'), clienttest.Volume),
		"of another volume":       file(e.keys.keys[1], "vol2"),
		"unsigned":                []byte(`{"volume":"vol1","updated_at":"2027-01-15T08:00:00Z","scopes":{}}`),
	} {
		e.server.SetUsage(data)
		if invalid, size := read(); invalid == "" || size != 0 {
			t.Errorf("%s: %q, %d, want invalid", name, invalid, size)
		}
	}
	if name, answered := e.client.LastAnswer(clienttest.Volume); name == "" || !answered {
		t.Errorf("LastAnswer() = %q, %v after an answer", name, answered)
	}
	e.server.SetDown(true)
	if _, err := e.client.ReadUsage(context.Background(), clienttest.Volume); err == nil {
		t.Error("a Storage Proxy that is down is no error")
	}
}

func TestLastAnswerReportsAStorageProxyThatGaveNoAnswer(t *testing.T) {
	e := newEnv(t)
	e.server.DropNextAnswer()
	op := storageproxy.UsageOperationID(clienttest.Volume, e.clock.now)
	if _, err := e.client.RefreshUsage(context.Background(), clienttest.Volume, op); err == nil {
		t.Fatal("RefreshUsage() with a lost answer is no error")
	}
	if _, answered := e.client.LastAnswer(clienttest.Volume); answered {
		t.Error("LastAnswer() reports an answer")
	}
	// The same id is sent again, as the same attempt.
	if _, err := e.client.RefreshUsage(context.Background(), clienttest.Volume, op); err != nil {
		t.Fatal(err)
	}
	if _, answered := e.client.LastAnswer(clienttest.Volume); !answered {
		t.Error("LastAnswer() reports no answer after one")
	}
	if seen := e.server.Seen(); len(seen) != 1 || seen[0].Attempt != 1 {
		t.Errorf("requests = %+v, want attempt 1 once", seen)
	}
}
