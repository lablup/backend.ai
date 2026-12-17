package storageproxyapi

import (
	"fmt"
	"math"

	"github.com/lablup/backend.ai/internal/api/storageproxy/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// signed is the part of a request body every operation has.
func signed(op storageproxy.Operation, body gen.OperationRequestBase) storageproxy.SignedRequest {
	return storageproxy.SignedRequest{
		Request: storageproxy.Request{
			OperationID:    body.OperationId,
			Operation:      op,
			Attempt:        body.Attempt,
			KeyVersion:     body.KeyVersion,
			StorageProxyID: body.StorageProxyId,
			Volume:         body.Volume,
			ExpiresAt:      body.ExpiresAt,
		},
		HMAC: body.Hmac,
	}
}

func finish(s storageproxy.SignedRequest) (storageproxy.SignedRequest, error) {
	if err := s.Validate(); err != nil {
		return storageproxy.SignedRequest{}, err
	}
	return s, nil
}

func uid(v *gen.RequesterUID) (uint32, error) {
	if v == nil {
		return 0, nil
	}
	if *v < 0 || *v > math.MaxUint32 {
		return 0, fmt.Errorf("%w: requester uid %d", storageproxy.ErrInvalid, *v)
	}
	return uint32(*v), nil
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
	s := signed(storageproxy.OperationCreateFolder, gen.OperationRequestBase{
		Attempt: b.Attempt, ExpiresAt: b.ExpiresAt, Hmac: b.Hmac, KeyVersion: b.KeyVersion,
		OperationId: b.OperationId, StorageProxyId: b.StorageProxyId, Volume: b.Volume,
	})
	var err error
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
	s := signed(storageproxy.OperationCloneFolder, gen.OperationRequestBase{
		Attempt: b.Attempt, ExpiresAt: b.ExpiresAt, Hmac: b.Hmac, KeyVersion: b.KeyVersion,
		OperationId: b.OperationId, StorageProxyId: b.StorageProxyId, Volume: b.Volume,
	})
	var err error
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
	s := signed(storageproxy.OperationPurgeFolder, gen.OperationRequestBase{
		Attempt: b.Attempt, ExpiresAt: b.ExpiresAt, Hmac: b.Hmac, KeyVersion: b.KeyVersion,
		OperationId: b.OperationId, StorageProxyId: b.StorageProxyId, Volume: b.Volume,
	})
	s.VFolderID = entity.NewID[entity.VFolderKind](b.VfolderId)
	s.Path = b.Path
	return finish(s)
}

// CreateUserDirectoryRequest converts the body of createUserDirectory, as CreateFolderRequest.
func CreateUserDirectoryRequest(b gen.CreateUserDirectoryRequest) (storageproxy.SignedRequest, error) {
	s := signed(storageproxy.OperationCreateUserDirectory, gen.OperationRequestBase{
		Attempt: b.Attempt, ExpiresAt: b.ExpiresAt, Hmac: b.Hmac, KeyVersion: b.KeyVersion,
		OperationId: b.OperationId, StorageProxyId: b.StorageProxyId, Volume: b.Volume,
	})
	var err error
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
	return finish(signed(storageproxy.OperationRefreshUsage, gen.OperationRequestBase{
		Attempt: b.Attempt, ExpiresAt: b.ExpiresAt, Hmac: b.Hmac, KeyVersion: b.KeyVersion,
		OperationId: b.OperationId, StorageProxyId: b.StorageProxyId, Volume: b.Volume,
	}))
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
