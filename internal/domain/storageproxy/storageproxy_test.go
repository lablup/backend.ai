package storageproxy_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

func proxyID() uuid.UUID  { return uuid.MustParse("00000000-0000-7000-8000-000000000001") }
func vfolderU() uuid.UUID { return uuid.MustParse("00000000-0000-7000-8000-000000000002") }
func scope() uuid.UUID    { return uuid.MustParse("00000000-0000-7000-8000-000000000003") }
func userU() uuid.UUID    { return uuid.MustParse("00000000-0000-7000-8000-000000000004") }
func scopeID() string     { return "project:" + scope().String() }
func signedAt() time.Time { return time.Unix(1_800_000_000, 0) }
func vfolder() entity.VFolderID {
	return entity.NewID[entity.VFolderKind](vfolderU())
}

func testKey(t *testing.T, version int, fill byte) storageproxy.Key {
	t.Helper()
	b := make([]byte, 32)
	for i := range b {
		b[i] = fill
	}
	key, err := storageproxy.NewKey(version, b)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func requests() map[storageproxy.Operation]storageproxy.Request {
	expires := signedAt().Add(time.Minute).Unix()
	return map[storageproxy.Operation]storageproxy.Request{
		storageproxy.OperationCreateFolder: {
			OperationID: "create_folder:" + vfolderU().String(), Operation: storageproxy.OperationCreateFolder,
			Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(), QuotaScopeID: scopeID(),
			Limit: 1 << 30, RequesterUID: 1000, ExpiresAt: expires,
		},
		storageproxy.OperationCloneFolder: {
			OperationID: "clone_folder:" + vfolderU().String(), Operation: storageproxy.OperationCloneFolder,
			Attempt: 2, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(), QuotaScopeID: scopeID(),
			CloneSource: "ab/cd/source", Limit: 1 << 30, RequesterUID: 1000, ExpiresAt: expires,
		},
		storageproxy.OperationPurgeFolder: {
			OperationID: "purge_folder:" + vfolderU().String(), Operation: storageproxy.OperationPurgeFolder,
			Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(),
			Path: "ab/cd/target", ExpiresAt: expires,
		},
		storageproxy.OperationCreateUserDirectory: {
			OperationID: "create_user_directory:" + vfolderU().String() + ":" + userU().String(),
			Operation:   storageproxy.OperationCreateUserDirectory,
			Attempt:     1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", VFolderID: vfolder(), QuotaScopeID: scopeID(),
			Path: "ab/cd/target.users/" + userU().String(), RequesterUID: 2000, ExpiresAt: expires,
		},
		storageproxy.OperationRefreshUsage: {
			OperationID: "refresh_usage:vol1:2027-01-15T08:00:00Z", Operation: storageproxy.OperationRefreshUsage,
			Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", ExpiresAt: expires,
		},
	}
}

func fileID(r storageproxy.Request) storageproxy.FileID {
	return storageproxy.FileID{OperationID: r.OperationID, Attempt: r.Attempt}
}

func verifier(t *testing.T, keys ...storageproxy.Key) *storageproxy.Verifier {
	t.Helper()
	v, err := storageproxy.NewVerifier(keys, storageproxy.Options{})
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
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	rs := requests()
	for _, op := range storageproxy.Operations() {
		r, ok := rs[op]
		if !ok {
			t.Fatalf("no sample request for %s", op)
		}
		got, err := v.Verify(signed(t, key, r), fileID(r), signedAt())
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if got != r {
			t.Fatalf("%s: verified request differs: %+v", op, got)
		}
	}
}

func TestTamperedFieldFailsVerification(t *testing.T) {
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	p, err := storageproxy.NewParser(storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	other := uuid.MustParse("00000000-0000-7000-8000-0000000000ff")
	badSignatures := 0
	for op, r := range requests() {
		data := signed(t, key, r)
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		// Every field of the request, including a field of the other operations, is set to a
		// different value, and the HMAC stays.
		changes := map[string]any{
			"operation_id":     strings.Replace(r.OperationID, "vol1", "vol2", 1) + "x",
			"operation":        string(storageproxy.OperationRefreshUsage),
			"attempt":          r.Attempt + 1,
			"key_version":      2,
			"storage_proxy_id": other.String(),
			"volume":           "vol2",
			"vfolder_id":       other.String(),
			"quota_scope_id":   "user:" + other.String(),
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
			_, err = v.Verify(body, fileID(r), signedAt())
			if _, parseErr := p.ParseRequest(body); parseErr != nil {
				if !errors.Is(err, storageproxy.ErrInvalid) {
					t.Errorf("%s: changing %s to an invalid request: got %v", op, name, err)
				}
				continue
			}
			badSignatures++
			if !errors.Is(err, storageproxy.ErrBadSignature) {
				t.Errorf("%s: changing %s: got %v, want ErrBadSignature", op, name, err)
			}
		}
	}
	if badSignatures < 30 {
		t.Errorf("only %d tampers reached the signature check", badSignatures)
	}
}

func TestFileNameIsBoundToTheContent(t *testing.T) {
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	r := requests()[storageproxy.OperationCreateFolder]
	data := signed(t, key, r)
	for name, id := range map[string]storageproxy.FileID{
		"attempt 2":    {OperationID: r.OperationID, Attempt: 2},
		"another id":   {OperationID: "purge_folder:" + vfolderU().String(), Attempt: r.Attempt},
		"empty":        {},
		"both differ ": {OperationID: "purge_folder:" + vfolderU().String(), Attempt: 9},
	} {
		if _, err := v.Verify(data, id, signedAt()); !errors.Is(err, storageproxy.ErrNameMismatch) {
			t.Errorf("request under %s: got %v", name, err)
		}
	}

	st := storageproxy.OperationState{
		OperationID: r.OperationID, Attempt: 1, StorageProxyID: proxyID(), Volume: "vol1",
		State: storageproxy.StateSucceeded, RelativePath: "ab/cd/x",
	}
	stateData := signedStateFile(t, key, st)
	want := expected(st)
	want.Attempt = 2
	if _, err := v.VerifyState(stateData, want); !errors.Is(err, storageproxy.ErrNameMismatch) {
		t.Errorf("state under attempt 2: got %v", err)
	}
	want = expected(st)
	if _, err := v.VerifyState(stateData, want); err != nil {
		t.Errorf("state under its own name: %v", err)
	}
}

func TestSignatureErrors(t *testing.T) {
	key := testKey(t, 1, 1)
	r := requests()[storageproxy.OperationCreateFolder]

	t.Run("another key", func(t *testing.T) {
		_, err := verifier(t, testKey(t, 1, 2)).Verify(signed(t, key, r), fileID(r), signedAt())
		if !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	for name, edit := range map[string]func(string) string{
		"upper case hex":  strings.ToUpper,
		"all zero":        func(s string) string { return strings.Repeat("0", len(s)) },
		"not hex":         func(string) string { return "zz" },
		"truncated":       func(s string) string { return s[:len(s)-2] },
		"empty":           func(string) string { return "" },
		"trailing spaces": func(s string) string { return s + " " },
	} {
		t.Run(name, func(t *testing.T) {
			s, err := storageproxy.Sign(key, r)
			if err != nil {
				t.Fatal(err)
			}
			s.HMAC = edit(s.HMAC)
			data, err := s.Encode()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := verifier(t, key).Verify(data, fileID(r), signedAt()); !errors.Is(err, wantErr(name)) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestKeyVersions(t *testing.T) {
	v1, v2 := testKey(t, 1, 1), testKey(t, 2, 2)
	r := requests()[storageproxy.OperationCreateFolder]
	byV2 := signed(t, v2, r)
	if got, err := verifier(t, v1, v2).Verify(byV2, fileID(r), signedAt()); err != nil || got.KeyVersion != 2 {
		t.Fatalf("a key set with both versions: %+v %v", got, err)
	}
	if _, err := verifier(t, v2).Verify(byV2, fileID(r), signedAt()); err != nil {
		t.Fatalf("a key set with the new version only: %v", err)
	}
	// The retired version is rejected, and so is a body that names a version it was not signed with.
	if _, err := verifier(t, v1).Verify(byV2, fileID(r), signedAt()); !errors.Is(err, storageproxy.ErrBadSignature) {
		t.Fatalf("a key set without the version: %v", err)
	}
	relabeled := strings.Replace(string(byV2), `"key_version":2`, `"key_version":1`, 1)
	if _, err := verifier(t, v1, v2).Verify([]byte(relabeled), fileID(r), signedAt()); !errors.Is(err, storageproxy.ErrBadSignature) {
		t.Fatalf("a relabeled version: %v", err)
	}
	if _, err := storageproxy.NewVerifier([]storageproxy.Key{v1, testKey(t, 1, 9)}, storageproxy.Options{}); err == nil {
		t.Error("the same version twice")
	}
	if _, err := storageproxy.NewVerifier(nil, storageproxy.Options{}); err == nil {
		t.Error("no key")
	}
	if _, err := storageproxy.NewKey(0, make([]byte, 32)); err == nil {
		t.Error("version 0")
	}
}

func TestExpiry(t *testing.T) {
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	r := requests()[storageproxy.OperationCreateFolder]
	data := signed(t, key, r)
	if _, err := v.Verify(data, fileID(r), time.Unix(r.ExpiresAt-1, 0)); err != nil {
		t.Fatalf("one second before the expiry: %v", err)
	}
	for _, now := range []time.Time{time.Unix(r.ExpiresAt, 0), time.Unix(r.ExpiresAt+3600, 0)} {
		if _, err := v.Verify(data, fileID(r), now); !errors.Is(err, storageproxy.ErrExpired) {
			t.Fatalf("at %v: got %v", now.Unix(), err)
		}
	}
}

func TestMaxRequestTTL(t *testing.T) {
	key := testKey(t, 1, 1)
	r := requests()[storageproxy.OperationCreateFolder]
	v, err := storageproxy.NewVerifier([]storageproxy.Key{key}, storageproxy.Options{MaxRequestTTL: 10 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	at := func(ttl time.Duration) (storageproxy.Request, []byte) {
		x := r
		x.ExpiresAt = signedAt().Add(ttl).Unix()
		return x, signed(t, key, x)
	}
	x, data := at(10 * time.Minute)
	if _, err := v.Verify(data, fileID(x), signedAt()); err != nil {
		t.Fatalf("the longest ttl: %v", err)
	}
	x, data = at(10*time.Minute + time.Second)
	if _, err := v.Verify(data, fileID(x), signedAt()); !errors.Is(err, storageproxy.ErrTTLTooLong) {
		t.Fatalf("a ttl over the limit: %v", err)
	}
	// The default is one hour.
	x, data = at(time.Hour + time.Second)
	if _, err := verifier(t, key).Verify(data, fileID(x), signedAt()); !errors.Is(err, storageproxy.ErrTTLTooLong) {
		t.Fatalf("a ttl over the default: %v", err)
	}
}

func TestCanonicalIsStable(t *testing.T) {
	r := requests()[storageproxy.OperationCloneFolder]
	want := "{\"operation_id\":\"clone_folder:00000000-0000-7000-8000-000000000002\",\"operation\":\"clone_folder\"," +
		"\"attempt\":2,\"key_version\":1," +
		"\"storage_proxy_id\":\"00000000-0000-7000-8000-000000000001\",\"volume\":\"vol1\"," +
		"\"vfolder_id\":\"00000000-0000-7000-8000-000000000002\",\"quota_scope_id\":\"project:00000000-0000-7000-8000-000000000003\"," +
		"\"clone_source\":\"ab/cd/source\",\"limit\":1073741824,\"path\":\"\",\"requester_uid\":1000,\"expires_at\":1800000060}"
	got, err := r.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("canonical form changed:\n got %s\nwant %s", got, want)
	}

	// Characters JSON escapes by default stay as they are.
	p := requests()[storageproxy.OperationPurgeFolder]
	p.Path = "a&b<c>/哈"
	got, err = p.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "\"path\":\"a&b<c>/哈\"") {
		t.Fatalf("canonical form escapes the path: %s", got)
	}
}

func TestFieldOrderAndSpellingDoNotChangeTheSignedBytes(t *testing.T) {
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	r := requests()[storageproxy.OperationPurgeFolder]
	s, err := storageproxy.Sign(key, r)
	if err != nil {
		t.Fatal(err)
	}
	// The same request with the keys in the reverse order, the unused fields left out, the
	// ids in the urn form and white space between the tokens.
	reordered := `{ "hmac": "` + s.HMAC + `", "expires_at": 1800000060, "path": "ab/cd/target",
	  "vfolder_id": "` + "urn:uuid:" + vfolderU().String() + `", "volume": "vol1",
	  "storage_proxy_id": "` + "urn:uuid:" + proxyID().String() + `", "key_version": 1, "attempt": 1,
	  "operation": "purge_folder", "operation_id": "` + r.OperationID + `" }`
	got, err := v.Verify([]byte(reordered), fileID(r), signedAt())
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
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	r := requests()[storageproxy.OperationRefreshUsage]
	good := string(signed(t, key, r))
	cases := map[string]string{
		"unknown field":   strings.Replace(good, `{`, `{"extra":1,`, 1),
		"trailing data":   good + " {}",
		"trailing brace":  good + "}",
		"second value":    good + good,
		"empty":           "",
		"not an object":   "[]",
		"null":            "null",
		"text":            "create_folder",
		"unknown op":      strings.Replace(good, `"refresh_usage","attempt"`, `"delete_path","attempt"`, 1),
		"unused field":    strings.Replace(good, `"path":""`, `"path":"a/b"`, 1),
		"attempt zero":    strings.Replace(good, `"attempt":1`, `"attempt":0`, 1),
		"traversal":       strings.Replace(good, `"path":""`, `"path":"../x"`, 1),
		"file name chars": strings.Replace(good, `refresh_usage:vol1`, `refresh_usage/vol1`, 1),
	}
	for name, data := range cases {
		if _, err := v.Verify([]byte(data), fileID(r), signedAt()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFileSize(t *testing.T) {
	key := testKey(t, 1, 1)
	v, err := storageproxy.NewVerifier([]storageproxy.Key{key}, storageproxy.Options{MaxFileSize: 1024})
	if err != nil {
		t.Fatal(err)
	}
	r := requests()[storageproxy.OperationRefreshUsage]
	good := string(signed(t, key, r))
	// White space after the value is valid JSON, so only the size can reject the longer file.
	exact := good + strings.Repeat(" ", 1024-len(good))
	if _, err := v.Verify([]byte(exact), fileID(r), signedAt()); err != nil {
		t.Fatalf("a file of the limit size: %v", err)
	}
	_, err = v.Verify([]byte(exact+" "), fileID(r), signedAt())
	if !errors.Is(err, storageproxy.ErrInvalid) || !strings.Contains(err.Error(), "file size 1025 is not 1 to 1024") {
		t.Fatalf("a file over the limit: %v", err)
	}
	if v.MaxFileSize() != 1024 {
		t.Fatalf("MaxFileSize is %d", v.MaxFileSize())
	}
}

func TestSignRejectsInvalidRequests(t *testing.T) {
	key := testKey(t, 1, 1)
	good := requests()
	cases := map[string]storageproxy.Request{}
	add := func(name string, op storageproxy.Operation, edit func(*storageproxy.Request)) {
		r := good[op]
		edit(&r)
		cases[name] = r
	}
	add("create without a requester uid", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.RequesterUID = 0 })
	add("clone without a requester uid", storageproxy.OperationCloneFolder, func(r *storageproxy.Request) { r.RequesterUID = 0 })
	add("user directory without a requester uid", storageproxy.OperationCreateUserDirectory, func(r *storageproxy.Request) { r.RequesterUID = 0 })
	add("quota scope as a bare id", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.QuotaScopeID = scope().String() })
	add("quota scope of a group", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.QuotaScopeID = "group:" + scope().String() })
	add("management directory in upper case", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = ".BAI/requests" })
	add("no volume", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.Volume = "" })
	add("no vfolder", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.VFolderID = entity.VFolderID{} })
	add("clone without source", storageproxy.OperationCloneFolder, func(r *storageproxy.Request) { r.CloneSource = "" })
	add("create with a source", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.CloneSource = "a" })
	add("purge with a limit", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Limit = 1 })
	add("usage with a vfolder", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.VFolderID = vfolder() })
	add("negative limit", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.Limit = -1 })
	add("no proxy", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.StorageProxyID = uuid.Nil })
	add("no expiry", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.ExpiresAt = 0 })
	add("absolute path", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "/ab" })
	add("dot segment", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab/./cd" })
	add("empty segment", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab//cd" })
	add("backslash", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab\\cd" })
	add("invalid utf-8 path", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab/\xffcd" })
	add("newline in a path", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab/c\nd" })
	add("tab in a source", storageproxy.OperationCloneFolder, func(r *storageproxy.Request) { r.CloneSource = "ab/c\td" })
	add("nul in a path", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = "ab/c\x00d" })
	add("management directory", storageproxy.OperationPurgeFolder, func(r *storageproxy.Request) { r.Path = ".bai/requests" })
	add("management directory source", storageproxy.OperationCloneFolder, func(r *storageproxy.Request) { r.CloneSource = ".bai" })
	add("user directory outside .users", storageproxy.OperationCreateUserDirectory, func(r *storageproxy.Request) { r.Path = "ab/cd/" + userU().String() })
	add("user directory without a user id", storageproxy.OperationCreateUserDirectory, func(r *storageproxy.Request) { r.Path = "ab/cd.users/x" })
	add("user directory of another user", storageproxy.OperationCreateUserDirectory, func(r *storageproxy.Request) { r.Path = "ab/cd.users/" + scope().String() })
	add("operation id with a slash", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.OperationID = "a/b" })
	add("operation id of another operation", storageproxy.OperationCloneFolder, func(r *storageproxy.Request) { r.OperationID = "create_folder:" + vfolderU().String() })
	add("operation id of another vfolder", storageproxy.OperationCreateFolder, func(r *storageproxy.Request) { r.OperationID = "create_folder:" + scope().String() })
	add("usage id of another volume", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.Volume = "vol2" })
	add("hidden volume", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) {
		r.Volume = ".bai"
		r.OperationID = "refresh_usage:.bai:2027-01-15T08:00:00Z"
	})
	add("volume with a colon", storageproxy.OperationRefreshUsage, func(r *storageproxy.Request) { r.Volume = "a:b" })
	for name, r := range cases {
		if _, err := storageproxy.Sign(key, r); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := storageproxy.NewKey(1, []byte("short")); err == nil {
		t.Error("a short key was accepted")
	}
	if _, err := storageproxy.Sign(storageproxy.Key{}, good[storageproxy.OperationRefreshUsage]); err == nil {
		t.Error("the zero key signed")
	}
}

func TestParseOperationID(t *testing.T) {
	vf, user := vfolderU().String(), userU().String()
	for _, op := range []storageproxy.Operation{storageproxy.OperationCreateFolder, storageproxy.OperationCloneFolder, storageproxy.OperationPurgeFolder} {
		p, err := storageproxy.ParseOperationID(string(op) + ":" + vf)
		if err != nil || p.Operation != op || p.VFolderID != vfolder() {
			t.Errorf("%s: got %+v %v", op, p, err)
		}
	}
	p, err := storageproxy.ParseOperationID("create_user_directory:" + vf + ":" + user)
	if err != nil || p.VFolderID != vfolder() || p.UserID.UUID() != userU() {
		t.Errorf("user directory: got %+v %v", p, err)
	}
	p, err = storageproxy.ParseOperationID("refresh_usage:ceph-fs_1:2027-01-15T08:00:00Z")
	if err != nil || p.Volume != "ceph-fs_1" || !p.RequestedAt.Equal(time.Unix(1_800_000_000, 0)) {
		t.Errorf("usage: got %+v %v", p, err)
	}
	for _, bad := range []string{
		"", "create_folder", "create_folder:", "create_folder:abc", "create_folder:00000000-0000-7000-8000-00000000000A",
		"create_folder:" + vf + ":x", "delete_path:" + vf, "create_user_directory:" + vf,
		"create_user_directory:" + vf + ":" + vf + ":x", "create_folder:00000000-0000-0000-0000-000000000000",
		"refresh_usage:vol1", "refresh_usage::2027-01-15T08:00:00Z", "refresh_usage:vol1:1800000000",
		"refresh_usage:vol1:2027-01-15T08:00:00+09:00", "refresh_usage:vol1:2027-01-15T08:00:00.5Z",
		"refresh_usage:a.b:2027-01-15T08:00:00Z", "refresh_usage:vol1:2027-02-31T08:00:00Z",
		"create_folder:" + vf + strings.Repeat("a", 100),
	} {
		if _, err := storageproxy.ParseOperationID(bad); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("%q: got %v", bad, err)
		}
	}
}

func TestFileName(t *testing.T) {
	op := "create_folder:" + vfolderU().String()
	name := storageproxy.FileName(op, 3)
	id, err := storageproxy.ParseFileName(name)
	if err != nil || id.OperationID != op || id.Attempt != 3 {
		t.Fatalf("got %+v %v", id, err)
	}
	for _, bad := range []string{"", "abc", "abc.", op + ".0", op + ".01", op + ".x", ".1", "a/b.1", "a.b.1", "../x.1", "abc.1"} {
		if _, err := storageproxy.ParseFileName(bad); err == nil {
			t.Errorf("%q: accepted", bad)
		}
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

func states() map[storageproxy.State]storageproxy.OperationState {
	id := "create_folder:" + vfolderU().String()
	return map[storageproxy.State]storageproxy.OperationState{
		storageproxy.StateRunning:   {OperationID: id, Attempt: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateRunning},
		storageproxy.StateSucceeded: {OperationID: id, Attempt: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateSucceeded, RelativePath: "ab/cd/x"},
		storageproxy.StateFailed:    {OperationID: id, Attempt: 2, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateFailed, ErrorCode: "quota_exceeded", Message: "no space"},
	}
}

func TestStateFile(t *testing.T) {
	key := testKey(t, 1, 1)
	p, err := storageproxy.NewParser(storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	v := verifier(t, key)
	for _, st := range storageproxy.States() {
		s, ok := states()[st]
		if !ok {
			t.Fatalf("no sample for %s", st)
		}
		data := signedStateFile(t, key, s)
		parsed, err := p.ParseState(data)
		if err != nil || parsed.State != st {
			t.Fatalf("%s: got %+v %v", st, parsed, err)
		}
		got, err := v.VerifyState(data, expected(s))
		s.KeyVersion = 1
		if err != nil || got != s {
			t.Fatalf("%s: got %+v %v", st, got, err)
		}
	}
	id := "create_folder:" + vfolderU().String()
	for name, s := range map[string]storageproxy.OperationState{
		"unknown state":         {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: "done"},
		"running with a path":   {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateRunning, RelativePath: "a"},
		"failed without code":   {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateFailed},
		"succeeded with error":  {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateSucceeded, ErrorCode: "x"},
		"path traversal":        {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateSucceeded, RelativePath: "../x"},
		"management directory":  {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateSucceeded, RelativePath: ".bai/x"},
		"attempt zero":          {OperationID: id, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateRunning},
		"bad operation id":      {OperationID: "a", Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateRunning},
		"no key version":        {OperationID: id, Attempt: 1, State: storageproxy.StateRunning},
		"message with newline":  {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateFailed, ErrorCode: "x", Message: "a\nb"},
		"message not utf-8":     {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateFailed, ErrorCode: "x", Message: "a\xffb"},
		"message too long":      {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateFailed, ErrorCode: "x", Message: strings.Repeat("a", 5000)},
		"error code with space": {OperationID: id, Attempt: 1, KeyVersion: 1, StorageProxyID: proxyID(), Volume: "vol1", State: storageproxy.StateFailed, ErrorCode: "a b"},
	} {
		if err := s.Validate(); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := storageproxy.SignState(key, storageproxy.OperationState{}); !errors.Is(err, storageproxy.ErrInvalid) {
		t.Errorf("an empty state was signed: %v", err)
	}
	if _, err := p.ParseState([]byte(`{"operation_id":"a","attempt":1,"state":"running","extra":1}`)); err == nil {
		t.Error("an unknown field was accepted")
	}
}

func TestStateVerification(t *testing.T) {
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	p, err := storageproxy.NewParser(storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	succeeded := states()[storageproxy.StateSucceeded]
	name := expected(succeeded)
	data := signedStateFile(t, key, succeeded)

	// Every field of a state, set to another value with the HMAC left, is not read.
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	changes := map[string]any{
		"operation_id":     "create_folder:" + scope().String(),
		"attempt":          2,
		"key_version":      2,
		"storage_proxy_id": scope().String(),
		"volume":           "vol2",
		"state":            string(storageproxy.StateFailed),
		"relative_path":    "ab/cd/y",
		"error_code":       "x",
		"message":          "x",
		"hmac":             strings.Repeat("0", 64),
	}
	for field, value := range changes {
		tampered := map[string]any{}
		for k, x := range m {
			tampered[k] = x
		}
		tampered[field] = value
		body, err := json.Marshal(tampered)
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.VerifyState(body, name)
		if _, parseErr := p.ParseState(body); parseErr == nil {
			if !errors.Is(err, storageproxy.ErrBadSignature) {
				t.Errorf("changing %s: got %v, want ErrBadSignature", field, err)
			}
		} else if !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("changing %s to an invalid state: got %v", field, err)
		}
		if got.State == storageproxy.StateSucceeded {
			t.Errorf("changing %s: the state was read as succeeded", field)
		}
	}

	t.Run("another key", func(t *testing.T) {
		if _, err := verifier(t, testKey(t, 1, 2)).VerifyState(data, name); !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a request signature is not a state signature", func(t *testing.T) {
		r := requests()[storageproxy.OperationCreateFolder]
		req, err := storageproxy.Sign(key, r)
		if err != nil {
			t.Fatal(err)
		}
		forged := `{"operation_id":"` + succeeded.OperationID + `","attempt":1,"key_version":1,"storage_proxy_id":"` + proxyID().String() + `","volume":"vol1","state":"succeeded","relative_path":"ab/cd/x","error_code":"","message":"","hmac":"` + req.HMAC + `"}`
		if _, err := v.VerifyState([]byte(forged), name); !errors.Is(err, storageproxy.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no signature", func(t *testing.T) {
		body := `{"operation_id":"` + succeeded.OperationID + `","attempt":1,"key_version":1,"storage_proxy_id":"` + proxyID().String() + `","volume":"vol1","state":"succeeded","relative_path":"ab/cd/x","error_code":"","message":""}`
		if _, err := v.VerifyState([]byte(body), name); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("the api passes the state through", func(t *testing.T) {
		parsed, err := p.ParseState(data)
		if err != nil {
			t.Fatal(err)
		}
		again, err := parsed.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.VerifyState(again, name); err != nil {
			t.Fatalf("a passed through state: %v", err)
		}
	})
}

func TestHeartbeat(t *testing.T) {
	p, err := storageproxy.NewParser(storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := p.ParseHeartbeat([]byte(`{"updated_at":"2027-01-15T08:00:00Z"}`))
	if err != nil || !h.UpdatedAt.Equal(signedAt()) {
		t.Fatalf("got %+v %v", h, err)
	}
	for _, bad := range []string{`{}`, `{"updated_at":null}`, `{"updated_at":0}`, `{"updated_at":"1970-01-01T00:00:00Z"}`, `{"updated_at":"2027-01-15T08:00:00Z","x":2}`, `1`} {
		if _, err := p.ParseHeartbeat([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

func TestOptions(t *testing.T) {
	o, err := storageproxy.Options{}.Complete()
	if err != nil || o.MaxFileSize == 0 || o.MaxRequestTTL != time.Hour {
		t.Fatalf("got %+v %v", o, err)
	}
	for _, o := range []storageproxy.Options{
		{MaxFileSize: -1}, {MaxFileSize: 1}, {MaxFileSize: 1 << 30},
		{MaxRequestTTL: -time.Second}, {MaxRequestTTL: time.Second}, {MaxRequestTTL: 100 * time.Hour},
	} {
		if _, err := storageproxy.NewParser(o); err == nil {
			t.Errorf("%+v: accepted", o)
		}
		if _, err := storageproxy.NewVerifier([]storageproxy.Key{testKey(t, 1, 1)}, o); err == nil {
			t.Errorf("%+v: verifier accepted", o)
		}
	}
}

// wantErr is the error of a damaged HMAC: a well formed one that does not match is a bad
// signature, and one that is not 64 lower case hex characters is an invalid file.
func wantErr(name string) error {
	if name == "all zero" {
		return storageproxy.ErrBadSignature
	}
	return storageproxy.ErrInvalid
}

func expected(s storageproxy.OperationState) storageproxy.ExpectedState {
	return storageproxy.ExpectedState{
		FileID:         storageproxy.FileID{OperationID: s.OperationID, Attempt: s.Attempt},
		StorageProxyID: s.StorageProxyID,
		Volume:         s.Volume,
	}
}

func TestStateIsOfTheRequestedTarget(t *testing.T) {
	key := testKey(t, 1, 1)
	v := verifier(t, key)
	s := states()[storageproxy.StateSucceeded]
	data := signedStateFile(t, key, s)
	want := expected(s)
	if _, err := v.VerifyState(data, want); err != nil {
		t.Fatal(err)
	}
	other := want
	other.StorageProxyID = scope()
	if _, err := v.VerifyState(data, other); !errors.Is(err, storageproxy.ErrTargetMismatch) {
		t.Errorf("another storage proxy: %v", err)
	}
	other = want
	other.Volume = "vol2"
	if _, err := v.VerifyState(data, other); !errors.Is(err, storageproxy.ErrTargetMismatch) {
		t.Errorf("another volume: %v", err)
	}
}

func TestQuotaScopeID(t *testing.T) {
	for _, good := range []string{"user:" + userU().String(), "project:" + scope().String()} {
		if q, err := storageproxy.ParseQuotaScopeID(good); err != nil || q.Kind == "" || q.ID == uuid.Nil || !strings.HasPrefix(good, q.Kind+":"+q.ID.String()) {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{
		"", scope().String(), "group:" + scope().String(), "user:", "user:x", "User:" + scope().String(),
		"project:00000000-0000-7000-8000-00000000000A", "project:" + scope().String() + "x", ":" + scope().String(),
		"user:00000000-0000-0000-0000-000000000000",
	} {
		if _, err := storageproxy.ParseQuotaScopeID(bad); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("%q: got %v", bad, err)
		}
	}
}

func TestErrorCodes(t *testing.T) {
	if got := storageproxy.NewRequestConflict().Code(); got != "storage-proxy-request_create_conflict" {
		t.Errorf("got %s", got)
	}
	if got := storageproxy.NewTargetMismatch().Code(); got != "storage-proxy-target_create_conflict" {
		t.Errorf("got %s", got)
	}
}

func TestErrorCodesAreValidInAFailedState(t *testing.T) {
	for _, code := range []string{
		storageproxy.CodeInvalidPath, storageproxy.CodePathConflict, storageproxy.CodeSourceNotFound,
		storageproxy.CodeVFolderNotFound, storageproxy.CodeOwnerMismatch, storageproxy.CodePermissionDenied,
		storageproxy.CodeUnsupportedFile, storageproxy.CodeChanged, storageproxy.CodeInternal,
		storageproxy.CodeBadSignature, storageproxy.CodeUnknownKeyVersion, storageproxy.CodeTTLTooLong,
		storageproxy.CodeTargetMismatch, storageproxy.CodeVolumeMismatch, storageproxy.CodeSuperseded,
		storageproxy.CodeInterrupted, storageproxy.CodeExpired,
		storageproxy.CodeTooDeep,
		storageproxy.CodePurgeStalled,
	} {
		s := storageproxy.OperationState{
			OperationID: "refresh_usage:vol1:2027-01-15T08:00:00Z", Attempt: 1, KeyVersion: 1,
			StorageProxyID: uuid.UUID{1}, Volume: "vol1", State: storageproxy.StateFailed, ErrorCode: code,
			Message: strings.Repeat("m", storageproxy.MaxMessageLen),
		}
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
}
