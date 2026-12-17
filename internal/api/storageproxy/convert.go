package storageproxyapi

import (
	"fmt"
	"math"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/storageproxy/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// head is the part of a request body every operation has, and the operation the body names.
type head struct {
	operation      string
	operationID    string
	attempt        int
	keyVersion     int
	storageProxyID uuid.UUID
	volume         string
	expiresAt      int64
	hmac           string
}

// signed returns the request of the operation a path serves, with the fields of head. It
// rejects a body whose operation is not that of the path.
func (h head) signed(op storageproxy.Operation) (storageproxy.SignedRequest, error) {
	if h.operation != string(op) {
		return storageproxy.SignedRequest{}, fmt.Errorf("%w: operation %q on the path of %s", storageproxy.ErrInvalid, h.operation, op)
	}
	return storageproxy.SignedRequest{
		Request: storageproxy.Request{
			OperationID:    h.operationID,
			Operation:      op,
			Attempt:        h.attempt,
			KeyVersion:     h.keyVersion,
			StorageProxyID: h.storageProxyID,
			Volume:         h.volume,
			ExpiresAt:      h.expiresAt,
		},
		HMAC: h.hmac,
	}, nil
}

func finish(s storageproxy.SignedRequest) (storageproxy.SignedRequest, error) {
	if err := s.Validate(); err != nil {
		return storageproxy.SignedRequest{}, err
	}
	return s, nil
}

func uid(v gen.RequesterUID) (uint32, error) {
	if v < 0 || v > math.MaxUint32 {
		return 0, fmt.Errorf("%w: requester uid %d", storageproxy.ErrInvalid, v)
	}
	return uint32(v), nil
}

func limit(v *gen.QuotaLimit) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// CreateFolderRequest converts the body of createFolder to the signed request that goes to
// the request file. It validates the request, not the HMAC.
func CreateFolderRequest(b gen.CreateFolderRequest) (storageproxy.SignedRequest, error) {
	s, err := head{
		string(b.Operation), b.OperationId, b.Attempt, b.KeyVersion, b.StorageProxyId, b.Volume, b.ExpiresAt, b.Hmac,
	}.signed(storageproxy.OperationCreateFolder)
	if err != nil {
		return s, err
	}
	if s.RequesterUID, err = uid(b.RequesterUid); err != nil {
		return storageproxy.SignedRequest{}, err
	}
	s.VFolderID = entity.NewID[entity.VFolderKind](b.VfolderId)
	s.QuotaScopeID = b.QuotaScopeId
	s.Limit = limit(b.Limit)
	return finish(s)
}

// CloneFolderRequest converts the body of cloneFolder, as CreateFolderRequest.
func CloneFolderRequest(b gen.CloneFolderRequest) (storageproxy.SignedRequest, error) {
	s, err := head{
		string(b.Operation), b.OperationId, b.Attempt, b.KeyVersion, b.StorageProxyId, b.Volume, b.ExpiresAt, b.Hmac,
	}.signed(storageproxy.OperationCloneFolder)
	if err != nil {
		return s, err
	}
	if s.RequesterUID, err = uid(b.RequesterUid); err != nil {
		return storageproxy.SignedRequest{}, err
	}
	s.VFolderID = entity.NewID[entity.VFolderKind](b.VfolderId)
	s.QuotaScopeID = b.QuotaScopeId
	s.CloneSource = b.CloneSource
	s.Limit = limit(b.Limit)
	return finish(s)
}

// PurgeFolderRequest converts the body of purgeFolder, as CreateFolderRequest.
func PurgeFolderRequest(b gen.PurgeFolderRequest) (storageproxy.SignedRequest, error) {
	s, err := head{
		string(b.Operation), b.OperationId, b.Attempt, b.KeyVersion, b.StorageProxyId, b.Volume, b.ExpiresAt, b.Hmac,
	}.signed(storageproxy.OperationPurgeFolder)
	if err != nil {
		return s, err
	}
	s.VFolderID = entity.NewID[entity.VFolderKind](b.VfolderId)
	s.Path = b.Path
	return finish(s)
}

// CreateUserDirectoryRequest converts the body of createUserDirectory, as CreateFolderRequest.
func CreateUserDirectoryRequest(b gen.CreateUserDirectoryRequest) (storageproxy.SignedRequest, error) {
	s, err := head{
		string(b.Operation), b.OperationId, b.Attempt, b.KeyVersion, b.StorageProxyId, b.Volume, b.ExpiresAt, b.Hmac,
	}.signed(storageproxy.OperationCreateUserDirectory)
	if err != nil {
		return s, err
	}
	if s.RequesterUID, err = uid(b.RequesterUid); err != nil {
		return storageproxy.SignedRequest{}, err
	}
	s.VFolderID = entity.NewID[entity.VFolderKind](b.VfolderId)
	s.QuotaScopeID = b.QuotaScopeId
	s.Path = b.Path
	return finish(s)
}

// RefreshUsageRequest converts the body of refreshUsage, as CreateFolderRequest.
func RefreshUsageRequest(b gen.RefreshUsageRequest) (storageproxy.SignedRequest, error) {
	s, err := head{
		string(b.Operation), b.OperationId, b.Attempt, b.KeyVersion, b.StorageProxyId, b.Volume, b.ExpiresAt, b.Hmac,
	}.signed(storageproxy.OperationRefreshUsage)
	if err != nil {
		return s, err
	}
	return finish(s)
}

// OperationIDs checks the format of every operation id of the body of listOperations with
// storageproxy.ParseOperationID and returns them.
func OperationIDs(b gen.ListOperationsRequest) ([]string, error) {
	for _, id := range b.OperationIds {
		if _, err := storageproxy.ParseOperationID(id); err != nil {
			return nil, err
		}
	}
	return b.OperationIds, nil
}

// Heartbeat converts the heartbeat file to the response field: both are an RFC 3339 time.
func Heartbeat(h storageproxy.Heartbeat) gen.Heartbeat {
	return gen.Heartbeat{UpdatedAt: h.UpdatedAt}
}
