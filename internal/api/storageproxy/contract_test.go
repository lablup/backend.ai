package storageproxyapi_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/storageproxy/gen"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// The request file the Manager worker writes is the body of the OpenAPI request: the
// fields the schema of an operation names carry the same values in the file.
func TestRequestFileMatchesSchema(t *testing.T) {
	key, err := storageproxy.NewKey(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.MustParse("00000000-0000-7000-8000-000000000001")
	expires := time.Unix(1_800_000_060, 0).Unix()
	base := storageproxy.Request{
		OperationID: "op:1", Attempt: 3, StorageProxyID: id, Volume: "vol1", ExpiresAt: expires,
	}
	for _, op := range storageproxy.Operations() {
		r := base
		r.Operation = op
		switch op {
		case storageproxy.OperationCreateFolder:
			r.VFolderID, r.QuotaScopeID, r.Limit = id, id, 7
		case storageproxy.OperationCloneFolder:
			r.VFolderID, r.QuotaScopeID, r.CloneSource = id, id, "a/b"
		case storageproxy.OperationPurgeFolder:
			r.VFolderID, r.Path = id, "a/b"
		case storageproxy.OperationCreateUserDirectory:
			r.VFolderID, r.QuotaScopeID, r.Path = id, id, "a/b.users/"+id.String()
		case storageproxy.OperationRefreshUsage:
		}
		s, err := storageproxy.Sign(key, r)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		data, err := s.Encode()
		if err != nil {
			t.Fatal(err)
		}
		var got gen.OperationRequestBase
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if got.OperationId != r.OperationID || got.Attempt != r.Attempt || got.ExpiresAt != r.ExpiresAt ||
			got.Volume != r.Volume || got.Hmac != s.HMAC || uuid.UUID(got.StorageProxyId) != id {
			t.Errorf("%s: common fields differ: %+v", op, got)
		}
		var named struct {
			Operation string `json:"operation"`
		}
		if err := json.Unmarshal(data, &named); err != nil || named.Operation != string(op) {
			t.Errorf("%s: operation is %q", op, named.Operation)
		}
	}
}
