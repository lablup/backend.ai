package workerstorageproxy_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	workerstorageproxy "github.com/lablup/backend.ai/internal/store/worker/storageproxy"
)

const (
	kekV1 = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	kekV2 = "HR4fICEiIyQlJicoKSorLC0uLzAxMjM0NTY3ODk6Ozw="
)

func newPool(t *testing.T, kek string) *secret.Pool {
	t.Helper()
	p, err := secret.NewConfigProvider(secret.ConfigProviderOptions{ActiveKeyID: "k", Keys: map[string]string{"k": kek}})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func newStore(t *testing.T, db *pgxpool.Pool, kek string) *workerstorageproxy.Store {
	t.Helper()
	s, err := workerstorageproxy.New(db, newPool(t, kek))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWorkerKeysAreStoredEncryptedAndReadByVersion(t *testing.T) {
	db := dbtest.New(t)
	s := newStore(t, db, kekV1)
	proxy := uuid.Must(uuid.NewV7())
	raw1, raw2 := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 40)
	for version, raw := range map[int32][]byte{2: raw2, 1: raw1} {
		if ok, err := s.InsertWorkerKey(t.Context(), proxy, version, raw); err != nil || !ok {
			t.Fatalf("InsertWorkerKey(%d) = %v, %v", version, ok, err)
		}
	}
	if ok, err := s.InsertWorkerKey(t.Context(), proxy, 1, bytes.Repeat([]byte{9}, 32)); err != nil || ok {
		t.Fatalf("InsertWorkerKey of an existing version = %v, %v, want false", ok, err)
	}

	var stored string
	if err := db.QueryRow(t.Context(), `SELECT encrypted_key FROM storage_proxy_worker_keys WHERE storage_proxy_id = $1 AND version = 1`, proxy).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if v, err := secret.ParseValue(stored); err != nil {
		t.Fatal(err)
	} else if _, ok := v.Encrypted(); !ok {
		t.Fatalf("stored value %q is not in the encrypted form", stored)
	}

	keys, err := s.WorkerKeys(t.Context(), proxy)
	if err != nil || len(keys) != 2 || keys[0].Version() != 1 || keys[1].Version() != 2 {
		t.Fatalf("WorkerKeys = %+v, %v, want versions 1 and 2", keys, err)
	}
	// The keys read are the keys stored: a state signed with the original key verifies.
	orig1, err := storageproxy.NewKey(1, raw1)
	if err != nil {
		t.Fatal(err)
	}
	st, err := storageproxy.SignState(orig1, storageproxy.OperationState{
		OperationID: "create_folder:" + uuid.Must(uuid.NewV7()).String(), Attempt: 1, StorageProxyID: proxy, Volume: "v", State: storageproxy.StateRunning,
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := storageproxy.NewVerifier(keys, storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := st.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.VerifyState(data, storageproxy.ExpectedState{FileID: storageproxy.FileID{OperationID: st.OperationID, Attempt: 1}, StorageProxyID: proxy, Volume: "v"}); err != nil {
		t.Errorf("VerifyState with the keys read: %v", err)
	}

	if other, err := s.WorkerKeys(t.Context(), uuid.Must(uuid.NewV7())); err != nil || len(other) != 0 {
		t.Errorf("WorkerKeys of another Storage Proxy = %v, %v, want none", other, err)
	}
}

func TestWorkerKeysFailWithAnotherKeyEncryptionKey(t *testing.T) {
	db := dbtest.New(t)
	proxy := uuid.Must(uuid.NewV7())
	if _, err := newStore(t, db, kekV1).InsertWorkerKey(t.Context(), proxy, 1, bytes.Repeat([]byte{1}, 32)); err != nil {
		t.Fatal(err)
	}
	if keys, err := newStore(t, db, kekV2).WorkerKeys(t.Context(), proxy); err == nil || len(keys) != 0 {
		t.Errorf("WorkerKeys under another key encryption key = %v, %v, want an error and no key", keys, err)
	}
}

func TestWorkerKeysFailForAKeyTooShort(t *testing.T) {
	db := dbtest.New(t)
	s := newStore(t, db, kekV1)
	proxy := uuid.Must(uuid.NewV7())
	if _, err := s.InsertWorkerKey(t.Context(), proxy, 1, []byte("short")); err != nil {
		t.Fatal(err)
	}
	if keys, err := s.WorkerKeys(t.Context(), proxy); err == nil || len(keys) != 0 {
		t.Errorf("WorkerKeys of a short key = %v, %v, want an error", keys, err)
	}
}

func TestThePlaintextFormIsRefusedByTheTable(t *testing.T) {
	db := dbtest.New(t)
	proxy := uuid.Must(uuid.NewV7())
	if _, err := db.Exec(t.Context(), `INSERT INTO storage_proxy_worker_keys (storage_proxy_id, version, encrypted_key) VALUES ($1, 1, 'AAAA')`, proxy); err == nil {
		t.Error("a key in the plaintext form was inserted")
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO storage_proxy_worker_keys (storage_proxy_id, version, encrypted_key) VALUES ($1, 0, 'bai-enc:x')`, proxy); err == nil {
		t.Error("a key of version 0 was inserted")
	}
}

func TestNoPrivilegeOnTheTableIsGrantedToPublic(t *testing.T) {
	db := dbtest.New(t)
	var public int
	err := db.QueryRow(t.Context(), `SELECT count(*) FROM pg_class c, aclexplode(c.relacl) a WHERE c.oid = 'public.storage_proxy_worker_keys'::regclass AND a.grantee = 0`).Scan(&public)
	if err != nil || public != 0 {
		t.Errorf("privileges of PUBLIC on storage_proxy_worker_keys = %d, %v, want none", public, err)
	}
}

func TestNewChecksItsArguments(t *testing.T) {
	if _, err := workerstorageproxy.New(nil, newPool(t, kekV1)); err == nil {
		t.Error("New without a pool: want an error")
	}
	db := dbtest.New(t)
	if _, err := workerstorageproxy.New(db, nil); err == nil {
		t.Error("New without a secret pool: want an error")
	}
}

func TestWorkerKeyVersionsListsOnlyVersions(t *testing.T) {
	db := dbtest.New(t)
	s := newStore(t, db, kekV1)
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for _, k := range []struct {
		proxy   uuid.UUID
		version int32
	}{{a, 2}, {a, 1}, {b, 1}} {
		if ok, err := s.InsertWorkerKey(t.Context(), k.proxy, k.version, bytes.Repeat([]byte{7}, 32)); err != nil || !ok {
			t.Fatalf("InsertWorkerKey(%s, %d) = %v, %v", k.proxy, k.version, ok, err)
		}
	}
	one, err := s.WorkerKeyVersions(t.Context(), a)
	if err != nil || len(one) != 2 || one[0].Version != 1 || one[1].Version != 2 || one[0].StorageProxyID != a || one[0].CreatedAt.IsZero() {
		t.Fatalf("WorkerKeyVersions(a) = %+v, %v, want versions 1 and 2 of a", one, err)
	}
	all, err := s.WorkerKeyVersions(t.Context(), uuid.Nil)
	if err != nil || len(all) < 3 {
		t.Errorf("WorkerKeyVersions(all) = %+v, %v, want at least the three rows", all, err)
	}
}

func registerOperation(t *testing.T, db *pgxpool.Pool, id string) uuid.UUID {
	t.Helper()
	target := uuid.Must(uuid.NewV7())
	if _, err := db.Exec(t.Context(),
		`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id) VALUES ($1, $2, $3, $4)`,
		vfolder.ObjectKind, id, string(entity.VFolderKind{}.Type()), target); err != nil {
		t.Fatal(err)
	}
	return target
}

func TestAttemptsAreStartedOnceAndSavedWithoutChangingTheExpiry(t *testing.T) {
	db := dbtest.New(t)
	s := newStore(t, db, kekV1)
	id := "create_folder:" + uuid.Must(uuid.NewV7()).String()
	other := "create_folder:" + uuid.Must(uuid.NewV7()).String()
	registerOperation(t, db, id)

	if got, err := s.Attempts(t.Context(), []string{id, other}); err != nil || len(got) != 0 {
		t.Fatalf("Attempts before a start = %+v, %v, want none", got, err)
	}
	expires := time.Now().Add(30 * time.Minute).Truncate(time.Second)
	later := expires.Add(10 * time.Minute)
	start := func(n int, at time.Time) bool {
		t.Helper()
		won, err := s.StartAttempt(t.Context(), id, vfolder.Attempt{Number: n, ExpiresAt: at, Unconfirmed: true})
		if err != nil {
			t.Fatal(err)
		}
		return won
	}
	if !start(1, expires) {
		t.Fatal("StartAttempt of the first attempt: want to win")
	}
	// Two Clients plan attempt 2 with expiries in different steps: only the first wins.
	if !start(2, expires) || start(2, later) || start(1, later) {
		t.Fatal("StartAttempt: want the first writer of attempt 2 to win, and no writer of attempt 2 or 1 after it")
	}
	got, err := s.Attempts(t.Context(), []string{id, other})
	if err != nil || len(got) != 1 || got[id].Number != 2 || !got[id].ExpiresAt.Equal(expires) || !got[id].Unconfirmed {
		t.Fatalf("Attempts = %+v, %v, want attempt 2 with the first expiry", got, err)
	}

	next := later.Add(time.Minute)
	dead := vfolder.Attempt{Number: 2, ExpiresAt: later, Dead: true, Failures: 2, NextAt: next}
	if err := s.SaveAttempt(t.Context(), id, dead); err != nil {
		t.Fatal(err)
	}
	// A save of another attempt leaves the row as it is, and is not an error.
	if err := s.SaveAttempt(t.Context(), id, vfolder.Attempt{Number: 1, ExpiresAt: later}); err != nil {
		t.Fatalf("SaveAttempt of an older attempt: %v", err)
	}
	got, err = s.Attempts(t.Context(), []string{id})
	if err != nil || got[id].Number != 2 || !got[id].Dead || got[id].Failures != 2 || !got[id].NextAt.Equal(next) || !got[id].ExpiresAt.Equal(expires) {
		t.Fatalf("Attempts after the saves = %+v, %v, want attempt 2, dead, with the first expiry", got, err)
	}
	// An update made from an older read does not clear the dead mark, lower the next time or change the expiry.
	dead.Dead, dead.NextAt = false, time.Time{}
	if err := s.SaveAttempt(t.Context(), id, dead); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Attempts(t.Context(), []string{id}); err != nil || !got[id].Dead || !got[id].NextAt.Equal(next) || !got[id].ExpiresAt.Equal(expires) {
		t.Fatalf("Attempts after an update = %+v, %v, want the dead mark, the next time and the first expiry kept", got, err)
	}
}

func TestAStaleConfirmOrUpdateDoesNotUndoADeadMarkOrTheFailures(t *testing.T) {
	db := dbtest.New(t)
	s := newStore(t, db, kekV1)
	id := "create_folder:" + uuid.Must(uuid.NewV7()).String()
	registerOperation(t, db, id)
	expires := time.Now().Add(30 * time.Minute).Truncate(time.Second)
	next := expires.Add(time.Minute)
	if won, err := s.StartAttempt(t.Context(), id, vfolder.Attempt{Number: 1, ExpiresAt: expires, Unconfirmed: true}); err != nil || !won {
		t.Fatalf("StartAttempt = %v, %v", won, err)
	}
	if err := s.SaveAttempt(t.Context(), id, vfolder.Attempt{Number: 1, Dead: true, Unconfirmed: true, Failures: 2, NextAt: next}); err != nil {
		t.Fatal(err)
	}
	// A Client that read the row before the dead mark confirms it and saves an older state.
	if err := s.ConfirmAttempt(t.Context(), id, 1); err != nil {
		t.Fatalf("ConfirmAttempt of a dead attempt: %v", err)
	}
	if err := s.SaveAttempt(t.Context(), id, vfolder.Attempt{Number: 1, Unconfirmed: true}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Attempts(t.Context(), []string{id})
	if err != nil || !got[id].Dead || got[id].Failures != 2 || !got[id].NextAt.Equal(next) || !got[id].Unconfirmed {
		t.Fatalf("Attempts = %+v, %v, want dead, 2 failures and the next time kept, and still unconfirmed", got, err)
	}

	live := "create_folder:" + uuid.Must(uuid.NewV7()).String()
	registerOperation(t, db, live)
	if _, err := s.StartAttempt(t.Context(), live, vfolder.Attempt{Number: 1, ExpiresAt: expires, Unconfirmed: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmAttempt(t.Context(), live, 1); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Attempts(t.Context(), []string{live}); err != nil || got[live].Unconfirmed || !got[live].ExpiresAt.Equal(expires) {
		t.Errorf("Attempts = %+v, %v, want the attempt confirmed with its expiry", got, err)
	}
}

func TestAnAttemptOfAnOperationThatIsNotRegisteredIsAnErrorAndGoesWithTheRuntimeObject(t *testing.T) {
	db := dbtest.New(t)
	s := newStore(t, db, kekV1)
	id := "create_folder:" + uuid.Must(uuid.NewV7()).String()
	if won, err := s.StartAttempt(t.Context(), id, vfolder.Attempt{Number: 1, ExpiresAt: time.Now().Add(time.Hour)}); err == nil || won {
		t.Fatalf("StartAttempt of an operation with no runtime object = %v, %v, want an error", won, err)
	}
	if err := s.SaveAttempt(t.Context(), id, vfolder.Attempt{Number: 1, ExpiresAt: time.Now().Add(time.Hour)}); err == nil {
		t.Fatal("SaveAttempt of an operation with no runtime object: want an error")
	}

	registerOperation(t, db, id)
	if won, err := s.StartAttempt(t.Context(), id, vfolder.Attempt{Number: 1, ExpiresAt: time.Now().Add(time.Hour)}); err != nil || !won {
		t.Fatalf("StartAttempt = %v, %v, want to win", won, err)
	}
	if _, err := db.Exec(t.Context(), `DELETE FROM runtime_objects WHERE external_kind = $1 AND external_id = $2`, vfolder.ObjectKind, id); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(t.Context(), `SELECT count(*) FROM storage_proxy_attempts`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows of storage_proxy_attempts after the runtime object is deleted = %d, %v, want 0", n, err)
	}
}
