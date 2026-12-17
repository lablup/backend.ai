package storageproxy_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

func proxyID() uuid.UUID  { return uuid.MustParse("00000000-0000-7000-8000-000000000001") }
func vfolder() uuid.UUID  { return uuid.MustParse("00000000-0000-7000-8000-000000000002") }
func scope() uuid.UUID    { return uuid.MustParse("00000000-0000-7000-8000-000000000003") }
func userID() uuid.UUID   { return uuid.MustParse("00000000-0000-7000-8000-000000000004") }
func signedAt() time.Time { return time.Unix(1_800_000_000, 0) }

func testKey(t *testing.T, fill byte) storageproxy.Key {
	t.Helper()
	b := make([]byte, 32)
	for i := range b {
		b[i] = fill
	}
	key, err := storageproxy.NewKey(b)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func requests() map[storageproxy.Operation]storageproxy.Request {
	expires := signedAt().Add(time.Minute).Unix()
	return map[storageproxy.Operation]storageproxy.Request{
		storageproxy.OperationCreateFolder: {
			OperationID: "create_folder:" + vfolder().String(), Operation: storageproxy.OperationCreateFolder,
			Attempt: 1, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(), QuotaScopeID: scope(),
			Limit: 1 << 30, RequesterUID: 1000, ExpiresAt: expires,
		},
		storageproxy.OperationCloneFolder: {
			OperationID: "clone_folder:" + vfolder().String(), Operation: storageproxy.OperationCloneFolder,
			Attempt: 2, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(), QuotaScopeID: scope(),
			CloneSource: "ab/cd/source", Limit: 1 << 30, RequesterUID: 1000, ExpiresAt: expires,
		},
		storageproxy.OperationPurgeFolder: {
			OperationID: "purge_folder:" + vfolder().String(), Operation: storageproxy.OperationPurgeFolder,
			Attempt: 1, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(),
			Path: "ab/cd/target", ExpiresAt: expires,
		},
		storageproxy.OperationCreateUserDirectory: {
			OperationID: "create_user_directory:" + vfolder().String() + ":" + userID().String(),
			Operation:   storageproxy.OperationCreateUserDirectory,
			Attempt:     1, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(), QuotaScopeID: scope(),
			Path: "ab/cd/target.users/" + userID().String(), RequesterUID: 2000, ExpiresAt: expires,
		},
		storageproxy.OperationRefreshUsage: {
			OperationID: "refresh_usage:vol1:1800000000", Operation: storageproxy.OperationRefreshUsage,
			Attempt: 1, StorageProxyID: proxyID(), Volume: "vol1", ExpiresAt: expires,
		},
	}
}

func verifier(t *testing.T, key storageproxy.Key) *storageproxy.Verifier {
	t.Helper()
	v, err := storageproxy.NewVerifier(key, storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func signed(t *testing.T, key storageproxy.Key, r storageproxy.Request) []byte {
	t.Helper()
	s, err := storageproxy.Sign(key, r)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEveryOperationVerifies(t *testing.T) {
	key := testKey(t, 1)
	v := verifier(t, key)
	rs := requests()
	for _, op := range storageproxy.Operations() {
		r, ok := rs[op]
		if !ok {
			t.Fatalf("no sample request for %s", op)
		}
		got, err := v.Verify(signed(t, key, r), signedAt())
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if got != r {
			t.Fatalf("%s: verified request differs: %+v", op, got)
		}
	}
}

func TestTamperedFieldFailsVerification(t *testing.T) {
	key := testKey(t, 1)
	v := verifier(t, key)
	other := uuid.MustParse("00000000-0000-7000-8000-0000000000ff")
	for op, r := range requests() {
		data := signed(t, key, r)
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		// Every field of the request, including a field of the other operations, is set to a
		// different value that is still well formed, and the HMAC stays.
		changes := map[string]any{
			"operation_id":     strings.Replace(r.OperationID, "vol1", "vol2", 1) + "x",
			"operation":        string(storageproxy.OperationRefreshUsage),
			"attempt":          r.Attempt + 1,
			"storage_proxy_id": other.String(),
			"volume":           "vol2",
			"vfolder_id":       other.String(),
			"quota_scope_id":   other.String(),
			"clone_source":     "ab/other",
			"limit":            r.Limit + 1,
			"path":             "ab/other",
			"requester_uid":    r.RequesterUID + 1,
			"expires_at":       r.ExpiresAt + 1,
			"hmac":             strings.Repeat("0", 64),
		}
		for name, value := range changes {
			if m[name] == value {
				continue
			}
			tampered := map[string]any{}
			for k, x := range m {
				tampered[k] = x
			}
			tampered[name] = value
			body, err := json.Marshal(tampered)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := v.Verify(body, signedAt()); err == nil {
				t.Errorf("%s: changing %s was accepted", op, name)
			}
		}
	}
}

func TestSignatureErrors(t *testing.T) {
	key := testKey(t, 1)
	r := requests()[storageproxy.OperationCreateFolder]

	t.Run("another key", func(t *testing.T) {
		_, err := verifier(t, testKey(t, 2)).Verify(signed(t, key, r), signedAt())
		if !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("tampered limit", func(t *testing.T) {
		data := strings.Replace(string(signed(t, key, r)), `"limit":1073741824`, `"limit":0`, 1)
		_, err := verifier(t, key).Verify([]byte(data), signedAt())
		if !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("hmac that is not hex", func(t *testing.T) {
		s, err := storageproxy.Sign(key, r)
		if err != nil {
			t.Fatal(err)
		}
		s.HMAC = "zz"
		data, err := s.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := verifier(t, key).Verify(data, signedAt()); !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestExpiry(t *testing.T) {
	key := testKey(t, 1)
	v := verifier(t, key)
	r := requests()[storageproxy.OperationCreateFolder]
	data := signed(t, key, r)
	last := time.Unix(r.ExpiresAt-1, 0)
	if _, err := v.Verify(data, last); err != nil {
		t.Fatalf("one second before the expiry: %v", err)
	}
	for _, now := range []time.Time{time.Unix(r.ExpiresAt, 0), time.Unix(r.ExpiresAt+3600, 0)} {
		if _, err := v.Verify(data, now); !errors.Is(err, storageproxy.ErrExpired) {
			t.Fatalf("at %v: got %v", now.Unix(), err)
		}
	}
}

func TestCanonicalIsStable(t *testing.T) {
	r := requests()[storageproxy.OperationCloneFolder]
	want := `{"operation_id":"clone_folder:00000000-0000-7000-8000-000000000002","operation":"clone_folder","attempt":2,` +
		`"storage_proxy_id":"00000000-0000-7000-8000-000000000001","volume":"vol1",` +
		`"vfolder_id":"00000000-0000-7000-8000-000000000002","quota_scope_id":"00000000-0000-7000-8000-000000000003",` +
		`"clone_source":"ab/cd/source","limit":1073741824,"path":"","requester_uid":1000,"expires_at":1800000060}`
	got, err := r.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("canonical form changed:\n got %s\nwant %s", got, want)
	}
}

func TestFieldOrderAndSpellingDoNotChangeTheSignedBytes(t *testing.T) {
	key := testKey(t, 1)
	v := verifier(t, key)
	r := requests()[storageproxy.OperationPurgeFolder]
	s, err := storageproxy.Sign(key, r)
	if err != nil {
		t.Fatal(err)
	}
	// The same request with the keys in the reverse order, the unused fields left out, the
	// ids in upper case and white space between the tokens.
	reordered := `{ "hmac": "` + s.HMAC + `", "expires_at": ` + "1800000060" + `, "path": "ab/cd/target",
	  "vfolder_id": "` + strings.ToUpper(vfolder().String()) + `", "volume": "vol1",
	  "storage_proxy_id": "` + strings.ToUpper(proxyID().String()) + `", "attempt": 1,
	  "operation": "purge_folder", "operation_id": "` + r.OperationID + `" }`
	got, err := v.Verify([]byte(reordered), signedAt())
	if err != nil {
		t.Fatal(err)
	}
	if got != r {
		t.Fatalf("got %+v", got)
	}
	a, _ := r.Canonical()
	b, _ := got.Canonical()
	if string(a) != string(b) {
		t.Fatalf("canonical forms differ:\n%s\n%s", a, b)
	}
}

func TestStrictParse(t *testing.T) {
	key := testKey(t, 1)
	v := verifier(t, key)
	good := string(signed(t, key, requests()[storageproxy.OperationRefreshUsage]))
	cases := map[string]string{
		"unknown field":   strings.Replace(good, `{`, `{"extra":1,`, 1),
		"trailing data":   good + " {}",
		"second value":    good + good,
		"empty":           "",
		"not an object":   "[]",
		"null":            "null",
		"too large":       good[:len(good)-1] + `,"x":"` + strings.Repeat("a", 70<<10) + `"}`,
		"text":            "create_folder",
		"unknown op":      strings.Replace(good, `"refresh_usage","attempt"`, `"delete_path","attempt"`, 1),
		"unused field":    strings.Replace(good, `"path":""`, `"path":"a/b"`, 1),
		"attempt zero":    strings.Replace(good, `"attempt":1`, `"attempt":0`, 1),
		"traversal":       strings.Replace(good, `"path":""`, `"path":"../x"`, 1),
		"file name chars": strings.Replace(good, `refresh_usage:vol1`, `refresh_usage/vol1`, 1),
	}
	for name, data := range cases {
		if _, err := v.Verify([]byte(data), signedAt()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSignRejectsInvalidRequests(t *testing.T) {
	key := testKey(t, 1)
	good := requests()
	cases := map[string]storageproxy.Request{}
	add := func(name string, op storageproxy.Operation, edit func(*storageproxy.Request)) {
		r := good[op]
		edit(&r)
		cases[name] = r
	}
	add("no volume", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.Volume = "" })
	add("no vfolder()", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.VFolderID = uuid.Nil })
	add("clone without source", storageproxy.OperationCloneFolder, func(r *storageproxy.Request) { r.CloneSource = "" })
	add("create with a source", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.CloneSource = "a" })
	add("purge with a limit", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Limit = 1 })
	add("usage with a vfolder()", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.VFolderID = vfolder() })
	add("negative limit", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.Limit = -1 })
	add("no proxy", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.StorageProxyID = uuid.Nil })
	add("no expiry", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.ExpiresAt = 0 })
	add("absolute path", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "/ab" })
	add("dot segment", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab/./cd" })
	add("empty segment", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab//cd" })
	add("user directory outside .users", storageproxy.OperationCreateUserDirectory, func(r *storageproxy.Request) { r.Path = "ab/cd/" + userID().String() })
	add("user directory without a user id", storageproxy.OperationCreateUserDirectory, func(r *storageproxy.Request) { r.Path = "ab/cd.users/x" })
	add("operation id with a slash", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.OperationID = "a/b" })
	add("operation id with a dot", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.OperationID = "a.b" })
	add("hidden volume", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.Volume = ".bai" })
	for name, r := range cases {
		if _, err := storageproxy.Sign(key, r); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := storageproxy.NewKey([]byte("short")); err == nil {
		t.Error("a short key was accepted")
	}
	if _, err := storageproxy.Sign(storageproxy.Key{}, good[storageproxy.OperationRefreshUsage]); err == nil {
		t.Error("the zero key signed")
	}
}

func TestFileName(t *testing.T) {
	name := storageproxy.FileName("create_folder:abc", 3)
	if name != "create_folder:abc.3" {
		t.Fatalf("got %q", name)
	}
	id, err := storageproxy.ParseFileName(name)
	if err != nil || id.OperationID != "create_folder:abc" || id.Attempt != 3 {
		t.Fatalf("got %+v %v", id, err)
	}
	for _, bad := range []string{"", "abc", "abc.", "abc.0", "abc.01", "abc.x", ".1", "a/b.1", "a.b.1", "../x.1"} {
		if _, err := storageproxy.ParseFileName(bad); err == nil {
			t.Errorf("%q: accepted", bad)
		}
	}
}

func TestStateFile(t *testing.T) {
	o, err := storageproxy.Options{}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	valid := map[storageproxy.State]storageproxy.OperationState{
		storageproxy.StateRunning:   {OperationID: "create_folder:a", Attempt: 1, State: storageproxy.StateRunning},
		storageproxy.StateSucceeded: {OperationID: "create_folder:a", Attempt: 1, State: storageproxy.StateSucceeded, RelativePath: "ab/cd/x"},
		storageproxy.StateFailed:    {OperationID: "create_folder:a", Attempt: 2, State: storageproxy.StateFailed, ErrorCode: "quota_exceeded", Message: "no space"},
	}
	for _, st := range storageproxy.States() {
		s, ok := valid[st]
		if !ok {
			t.Fatalf("no sample for %s", st)
		}
		signed, err := storageproxy.SignState(testKey(t, 1), s)
		if err != nil {
			t.Fatalf("%s: %v", st, err)
		}
		data, err := signed.Encode()
		if err != nil {
			t.Fatal(err)
		}
		got, err := o.ParseState(data)
		if err != nil || got != signed {
			t.Fatalf("%s: got %+v %v", st, got, err)
		}
	}
	for name, s := range map[string]storageproxy.OperationState{
		"unknown state":        {OperationID: "a", Attempt: 1, State: "done"},
		"running with a path":  {OperationID: "a", Attempt: 1, State: storageproxy.StateRunning, RelativePath: "a"},
		"failed without code":  {OperationID: "a", Attempt: 1, State: storageproxy.StateFailed},
		"succeeded with error": {OperationID: "a", Attempt: 1, State: storageproxy.StateSucceeded, ErrorCode: "x"},
		"path traversal":       {OperationID: "a", Attempt: 1, State: storageproxy.StateSucceeded, RelativePath: "../x"},
		"attempt zero":         {OperationID: "a", State: storageproxy.StateRunning},
	} {
		if err := s.Validate(); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := o.ParseState([]byte(`{"operation_id":"a","attempt":1,"state":"running","extra":1}`)); err == nil {
		t.Error("an unknown field was accepted")
	}
	if _, err := storageproxy.SignState(testKey(t, 1), storageproxy.OperationState{}); !errors.Is(err, storageproxy.ErrInvalid) {
		t.Errorf("an empty state was signed: %v", err)
	}
}

func TestHeartbeat(t *testing.T) {
	o, err := storageproxy.Options{}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	h, err := o.ParseHeartbeat([]byte(`{"updated_at":1800000000}`))
	if err != nil || !h.Time().Equal(signedAt()) {
		t.Fatalf("got %+v %v", h, err)
	}
	for _, bad := range []string{`{}`, `{"updated_at":0}`, `{"updated_at":1,"x":2}`, `1`} {
		if _, err := o.ParseHeartbeat([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

func TestOptions(t *testing.T) {
	o, err := storageproxy.Options{}.Complete()
	if err != nil || o.MaxFileSize == 0 {
		t.Fatalf("got %+v %v", o, err)
	}
	for _, n := range []int{-1, 1, 1 << 30} {
		if _, err := (storageproxy.Options{MaxFileSize: n}).Complete(); err == nil {
			t.Errorf("%d: accepted", n)
		}
	}
	if _, err := storageproxy.NewVerifier(storageproxy.Key{}, storageproxy.Options{}); err == nil {
		t.Error("a verifier with no key")
	}
}

func TestParseRequestNeedsNoKey(t *testing.T) {
	key := testKey(t, 1)
	r := requests()[storageproxy.OperationCloneFolder]
	o, err := storageproxy.Options{}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	// The body of the OpenAPI schema leaves out the fields the operation does not use.
	body := `{"operation_id":"` + r.OperationID + `","operation":"clone_folder","attempt":2,"storage_proxy_id":"` +
		proxyID().String() + `","volume":"vol1","vfolder_id":"` + vfolder().String() + `","quota_scope_id":"` + scope().String() +
		`","clone_source":"ab/cd/source","limit":1073741824,"requester_uid":1000,"expires_at":1800000060,"hmac":"` +
		strings.Repeat("a", 64) + `"}`
	s, err := o.ParseRequest([]byte(body))
	if err != nil || s.Request != r {
		t.Fatalf("got %+v %v", s, err)
	}
	if _, err := verifier(t, key).Verify([]byte(body), signedAt()); !errors.Is(err, storageproxy.ErrBadSignature) {
		t.Fatalf("a body with a wrong HMAC: %v", err)
	}
	if _, err := o.ParseRequest([]byte(strings.Replace(body, `"vol1"`, `""`, 1))); !errors.Is(err, storageproxy.ErrInvalid) {
		t.Fatalf("a body with no volume: %v", err)
	}
}

func signedStateFile(t *testing.T, key storageproxy.Key, s storageproxy.OperationState) []byte {
	t.Helper()
	signed, err := storageproxy.SignState(key, s)
	if err != nil {
		t.Fatal(err)
	}
	data, err := signed.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestStateVerification(t *testing.T) {
	key := testKey(t, 1)
	v := verifier(t, key)
	succeeded := storageproxy.OperationState{
		OperationID: "create_folder:a", Attempt: 1, State: storageproxy.StateSucceeded, RelativePath: "ab/cd/x",
	}
	failed := storageproxy.OperationState{
		OperationID: "create_folder:a", Attempt: 1, State: storageproxy.StateFailed, ErrorCode: "quota_exceeded", Message: "no space",
	}
	for name, s := range map[string]storageproxy.OperationState{"succeeded": succeeded, "failed": failed} {
		got, err := v.VerifyState(signedStateFile(t, key, s))
		if err != nil || got != s {
			t.Fatalf("%s: got %+v %v", name, got, err)
		}
	}

	// Every field of a state, set to another well formed value with the HMAC left, fails.
	data := signedStateFile(t, key, succeeded)
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	changes := map[string]any{
		"operation_id":  "create_folder:b",
		"attempt":       2,
		"state":         string(storageproxy.StateFailed),
		"relative_path": "ab/cd/y",
		"error_code":    "x",
		"message":       "x",
		"hmac":          strings.Repeat("0", 64),
	}
	for name, value := range changes {
		tampered := map[string]any{}
		for k, x := range m {
			tampered[k] = x
		}
		tampered[name] = value
		body, err := json.Marshal(tampered)
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.VerifyState(body)
		if err == nil || got.State == storageproxy.StateSucceeded {
			t.Errorf("changing %s was accepted: %+v", name, got)
		}
	}

	t.Run("another key", func(t *testing.T) {
		if _, err := verifier(t, testKey(t, 2)).VerifyState(data); !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a request signature is not a state signature", func(t *testing.T) {
		req, err := storageproxy.Sign(key, requests()[storageproxy.OperationRefreshUsage])
		if err != nil {
			t.Fatal(err)
		}
		forged := `{"operation_id":"x","attempt":1,"state":"succeeded","relative_path":"ab/cd/x","error_code":"","message":"","hmac":"` + req.HMAC + `"}`
		if _, err := v.VerifyState([]byte(forged)); !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no signature", func(t *testing.T) {
		body := `{"operation_id":"create_folder:a","attempt":1,"state":"succeeded","relative_path":"ab/cd/x","error_code":"","message":""}`
		if _, err := v.VerifyState([]byte(body)); !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("the api passes the state through", func(t *testing.T) {
		o, err := storageproxy.Options{}.Complete()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := o.ParseState(data)
		if err != nil {
			t.Fatal(err)
		}
		again, err := parsed.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.VerifyState(again); err != nil {
			t.Fatalf("a passed through state: %v", err)
		}
	})
}
