package storageproxyapi_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	storageproxyapi "github.com/lablup/backend.ai/internal/api/storageproxy"
	"github.com/lablup/backend.ai/internal/api/storageproxy/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

func id(n byte) uuid.UUID {
	return uuid.UUID{0, 0, 0, 0, 0, 0, 0x70, 0, 0x80, 0, 0, 0, 0, 0, 0, n}
}

func samples() []storageproxy.Request {
	vf := entity.NewID[entity.VFolderKind](id(2))
	base := storageproxy.Request{
		Attempt: 3, StorageProxyID: id(1), Volume: "vol1", ExpiresAt: time.Unix(1_800_000_060, 0).Unix(),
	}
	with := func(op storageproxy.Operation, opID string, edit func(*storageproxy.Request)) storageproxy.Request {
		r := base
		r.Operation, r.OperationID = op, opID
		edit(&r)
		return r
	}
	return []storageproxy.Request{
		with(storageproxy.OperationCreateFolder, "create_folder:"+id(2).String(), func(r *storageproxy.Request) {
			r.VFolderID, r.QuotaScopeID, r.Limit, r.RequesterUID = vf, "project:"+id(3).String(), 7, 1000
		}),
		with(storageproxy.OperationCloneFolder, "clone_folder:"+id(2).String(), func(r *storageproxy.Request) {
			r.VFolderID, r.QuotaScopeID, r.CloneSource, r.RequesterUID = vf, "user:"+id(3).String(), "a/b", 1000
		}),
		with(storageproxy.OperationPurgeFolder, "purge_folder:"+id(2).String(), func(r *storageproxy.Request) {
			r.VFolderID, r.Path = vf, "a/b"
		}),
		with(storageproxy.OperationCreateUserDirectory, "create_user_directory:"+id(2).String()+":"+id(4).String(), func(r *storageproxy.Request) {
			r.VFolderID, r.QuotaScopeID, r.Path, r.RequesterUID = vf, "project:"+id(3).String(), "a/b.users/"+id(4).String(), 2000
		}),
		with(storageproxy.OperationRefreshUsage, "refresh_usage:vol1:2027-01-15T08:00:00Z", func(*storageproxy.Request) {}),
	}
}

// convert decodes the request file as the OpenAPI body of its operation, as the Storage Proxy
// api does, and converts it back to the signed request.
func convert(t *testing.T, r storageproxy.Request, data []byte) (storageproxy.SignedRequest, error) {
	t.Helper()
	switch r.Operation {
	case storageproxy.OperationCreateFolder:
		var b gen.CreateFolderRequest
		decode(t, data, &b)
		return storageproxyapi.CreateFolderRequest(b)
	case storageproxy.OperationCloneFolder:
		var b gen.CloneFolderRequest
		decode(t, data, &b)
		return storageproxyapi.CloneFolderRequest(b)
	case storageproxy.OperationPurgeFolder:
		var b gen.PurgeFolderRequest
		decode(t, data, &b)
		return storageproxyapi.PurgeFolderRequest(b)
	case storageproxy.OperationCreateUserDirectory:
		var b gen.CreateUserDirectoryRequest
		decode(t, data, &b)
		return storageproxyapi.CreateUserDirectoryRequest(b)
	case storageproxy.OperationRefreshUsage:
		var b gen.RefreshUsageRequest
		decode(t, data, &b)
		return storageproxyapi.RefreshUsageRequest(b)
	}
	t.Fatalf("no conversion for %s", r.Operation)
	return storageproxy.SignedRequest{}, nil
}

func decode[T any](t *testing.T, data []byte, v *T) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatal(err)
	}
}

// The request the Manager worker signs goes through the generated type of its operation, the
// conversion and Encode, and the Storage Proxy worker verifies the file that comes out.
func TestGeneratedTypeToVerify(t *testing.T) {
	key, err := storageproxy.NewKey(1, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	v, err := storageproxy.NewVerifier([]storageproxy.Key{key}, storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	covered := make(map[storageproxy.Operation]bool)
	for _, r := range samples() {
		signed, err := storageproxy.Sign(key, r)
		if err != nil {
			t.Fatalf("%s: %v", r.Operation, err)
		}
		sent, err := signed.Encode()
		if err != nil {
			t.Fatal(err)
		}
		converted, err := convert(t, r, sent)
		if err != nil {
			t.Fatalf("%s: %v", r.Operation, err)
		}
		file, err := converted.Encode()
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.Verify(file, storageproxy.FileID{OperationID: r.OperationID, Attempt: r.Attempt}, now)
		if err != nil {
			t.Fatalf("%s: %v", r.Operation, err)
		}
		want := r
		want.KeyVersion = 1
		if got != want {
			t.Errorf("%s: got %+v, want %+v", r.Operation, got, want)
		}
		covered[r.Operation] = true
	}
	for _, op := range storageproxy.Operations() {
		if !covered[op] {
			t.Errorf("%s has no conversion test", op)
		}
	}
}

func TestConversionRejectsAnInvalidBody(t *testing.T) {
	over := int64(1) << 33
	base := gen.CreateFolderRequest{
		Operation: gen.CreateFolder, OperationId: "create_folder:" + id(2).String(), Attempt: 1, KeyVersion: 1,
		StorageProxyId: id(1), Volume: "vol1", VfolderId: id(2), QuotaScopeId: "project:" + id(3).String(),
		ExpiresAt: 1, RequesterUid: 1000, Hmac: strings.Repeat("a", 64),
	}
	if _, err := storageproxyapi.CreateFolderRequest(base); err != nil {
		t.Fatalf("the base body: %v", err)
	}
	cases := map[string]func(*gen.CreateFolderRequest){
		"uid over 32 bits":                func(b *gen.CreateFolderRequest) { b.RequesterUid = over },
		"no uid":                          func(b *gen.CreateFolderRequest) { b.RequesterUid = 0 },
		"operation id of another vfolder": func(b *gen.CreateFolderRequest) { b.OperationId = "create_folder:" + id(5).String() },
		"quota scope as a bare id":        func(b *gen.CreateFolderRequest) { b.QuotaScopeId = id(3).String() },
		"operation of another path":       func(b *gen.CreateFolderRequest) { b.Operation = "purge_folder" },
	}
	for name, edit := range cases {
		b := base
		edit(&b)
		if _, err := storageproxyapi.CreateFolderRequest(b); !errors.Is(err, storageproxy.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestHeartbeat(t *testing.T) {
	at := time.Unix(1_800_000_000, 0).UTC()
	if got := storageproxyapi.Heartbeat(storageproxy.Heartbeat{UpdatedAt: at}); !got.UpdatedAt.Equal(at) {
		t.Fatalf("got %v", got.UpdatedAt)
	}
}

func TestOperationIDs(t *testing.T) {
	good := gen.ListOperationsRequest{OperationIds: []string{"create_folder:" + id(2).String(), "refresh_usage:vol1:2027-01-15T08:00:00Z"}}
	if got, err := storageproxyapi.OperationIDs(good); err != nil || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
	bad := gen.ListOperationsRequest{OperationIds: []string{"create_folder:" + id(2).String(), "create_folder:x"}}
	if _, err := storageproxyapi.OperationIDs(bad); err == nil {
		t.Error("an invalid id was accepted")
	}
}
