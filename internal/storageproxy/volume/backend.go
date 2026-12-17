package volume

import (
	"context"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// The error codes of a Failure, which the Storage Proxy worker writes to the failed state.
const (
	CodeInvalidPath       = "invalid_path"
	CodePathConflict      = "path_conflict"
	CodeSourceNotFound    = "source_not_found"
	CodeVFolderNotFound   = "vfolder_not_found"
	CodeOwnerMismatch     = "owner_mismatch"
	CodePermissionDenied  = "permission_denied"
	CodeUnsupportedFile   = "unsupported_file"
	CodeInternal          = "internal"
	CodeBadSignature      = "bad_signature"
	CodeUnknownKeyVersion = "unknown_key_version"
	CodeTTLTooLong        = "ttl_too_long"
	CodeTargetMismatch    = "target_mismatch"
	CodeVolumeMismatch    = "volume_mismatch"
	CodeSuperseded        = "superseded"
)

// Failure is an error with the error code of a failed state.
type Failure struct {
	Code string
	Msg  string
	Err  error
}

func (f *Failure) Error() string {
	if f.Err != nil {
		return fmt.Sprintf("%s: %s: %v", f.Code, f.Msg, f.Err)
	}
	return fmt.Sprintf("%s: %s", f.Code, f.Msg)
}

// Unwrap returns the cause.
func (f *Failure) Unwrap() error { return f.Err }

// Fail returns a Failure of the code with the message and the cause.
func Fail(code, msg string, cause error) error {
	return &Failure{Code: code, Msg: msg, Err: cause}
}

// Folder is the input of the creation of a vfolder.
type Folder struct {
	Scope   storageproxy.QuotaScope
	VFolder entity.VFolderID
	// Limit is the size limit of the quota scope in bytes. Zero means no limit.
	Limit int64
	// UID is the uid of the requester.
	UID uint32
}

// Clone is the input of the copy of a vfolder into a new one.
type Clone struct {
	Folder
	// Source is the path of the source vfolder, relative to the volume root.
	Source string
}

// Purge is the input of the deletion of a vfolder.
type Purge struct {
	VFolder entity.VFolderID
	// Path is the path of the vfolder, relative to the volume root.
	Path string
}

// UserDirectory is the input of the creation of the directory of a user in a vfolder.
type UserDirectory struct {
	Scope   storageproxy.QuotaScope
	VFolder entity.VFolderID
	// Path is `<vfolder path>.users/<user id>`, relative to the volume root.
	Path string
	// UID is the uid of the user, the owner of the directory.
	UID uint32
}

// Usage is the usage file of a volume: the bytes of each quota scope, by its id.
type Usage struct {
	Volume    string           `json:"volume"`
	UpdatedAt time.Time        `json:"updated_at"`
	Scopes    map[string]int64 `json:"scopes"`
}

// Backend runs the operations of a volume. Every operation is idempotent: running it again on its
// result succeeds, so the Storage Proxy worker can run a new attempt of an operation whose
// earlier attempt ended midway.
type Backend interface {
	// CreateFolder makes the vfolder and returns its path relative to the volume root.
	CreateFolder(ctx context.Context, in Folder) (string, error)
	// CloneFolder copies the source vfolder into a new vfolder and returns its path.
	CloneFolder(ctx context.Context, in Clone) (string, error)
	// PurgeFolder deletes the vfolder and its user directories.
	PurgeFolder(ctx context.Context, in Purge) error
	// CreateUserDirectory makes the directory of a user, or checks and fixes the mode of one
	// that exists. A directory of another owner is a Failure with CodeOwnerMismatch.
	CreateUserDirectory(ctx context.Context, in UserDirectory) error
	// RefreshUsage computes the usage of each quota scope and writes the usage file.
	RefreshUsage(ctx context.Context) error
	// Close releases the volume.
	Close() error
}
