package storageproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// The names of the management directory of a volume and of what it holds.
const (
	ManagementDir     = ".bai"
	RequestsDir       = "requests"
	StateDir          = "state"
	HeartbeatFileName = "heartbeat"
)

// ErrInvalid is wrapped by the error of a request, a state file or a file name that breaks a rule.
var ErrInvalid = errors.New("storage proxy: invalid")

const (
	maxOperationIDLen = 128
	maxVolumeLen      = 64
	maxPathLen        = 4096
	maxAttempt        = 1 << 20
	userDirectorySfx  = ".users"
)

// Operation is the kind of an operation request.
type Operation string

// The operations that a request file carries. ListOperations and the heartbeat are queries
// of the Storage Proxy api and have no request file.
const (
	OperationCreateFolder        Operation = "create_folder"
	OperationCloneFolder         Operation = "clone_folder"
	OperationPurgeFolder         Operation = "purge_folder"
	OperationCreateUserDirectory Operation = "create_user_directory"
	OperationRefreshUsage        Operation = "refresh_usage"
)

// Operations lists every operation.
func Operations() []Operation {
	return []Operation{
		OperationCreateFolder,
		OperationCloneFolder,
		OperationPurgeFolder,
		OperationCreateUserDirectory,
		OperationRefreshUsage,
	}
}

// Request is the body of an operation request. Every field is written to the request file
// and to the signed bytes; a field the operation does not use is the zero value.
//
//   - OperationID is the idempotency key of the operation, `<operation>:<vfolder id>` for the
//     operations of a vfolder and `refresh_usage:<volume id>:<request time>` for the usage.
//   - Attempt is the number of the try, starting at 1.
//   - StorageProxyID is the Storage Proxy that runs the request.
//   - Volume is the volume the operation runs on.
//   - VFolderID is the vfolder of the operation.
//   - QuotaScopeID is the quota scope that holds the new vfolder or user directory.
//   - CloneSource is the path of the source vfolder, relative to the volume root.
//   - Limit is the size limit of the quota scope in bytes. Zero means no limit.
//   - Path is the path the operation works on, relative to the volume root: the vfolder to
//     purge, or the user directory `<vfolder path>.users/<user id>` to create.
//   - RequesterUID is the uid that owns the created directory.
//   - ExpiresAt is the time after which the request is not run, in Unix seconds.
type Request struct {
	OperationID    string    `json:"operation_id"`
	Operation      Operation `json:"operation"`
	Attempt        int       `json:"attempt"`
	StorageProxyID uuid.UUID `json:"storage_proxy_id"`
	Volume         string    `json:"volume"`
	VFolderID      uuid.UUID `json:"vfolder_id"`
	QuotaScopeID   uuid.UUID `json:"quota_scope_id"`
	CloneSource    string    `json:"clone_source"`
	Limit          int64     `json:"limit"`
	Path           string    `json:"path"`
	RequesterUID   uint32    `json:"requester_uid"`
	ExpiresAt      int64     `json:"expires_at"`
}

// SignedRequest is the content of a request file: the request and the HMAC of its
// canonical form, in hex.
type SignedRequest struct {
	Request
	HMAC string `json:"hmac"`
}

type field uint8

const (
	fieldVolume field = 1 << iota
	fieldVFolder
	fieldQuotaScope
	fieldCloneSource
	fieldLimit
	fieldPath
	fieldRequesterUID
)

// fieldRule is the set of fields an operation must have (required) and may have (optional).
// Any other field must be the zero value.
type fieldRule struct {
	required field
	optional field
}

func ruleOf(op Operation) (fieldRule, bool) {
	switch op {
	case OperationCreateFolder:
		return fieldRule{
			required: fieldVolume | fieldVFolder | fieldQuotaScope,
			optional: fieldLimit | fieldRequesterUID,
		}, true
	case OperationCloneFolder:
		return fieldRule{
			required: fieldVolume | fieldVFolder | fieldQuotaScope | fieldCloneSource,
			optional: fieldLimit | fieldRequesterUID,
		}, true
	case OperationPurgeFolder:
		return fieldRule{required: fieldVolume | fieldVFolder | fieldPath}, true
	case OperationCreateUserDirectory:
		return fieldRule{
			required: fieldVolume | fieldVFolder | fieldQuotaScope | fieldPath,
			optional: fieldRequesterUID,
		}, true
	case OperationRefreshUsage:
		return fieldRule{required: fieldVolume}, true
	}
	return fieldRule{}, false
}

func (r Request) present() field {
	var f field
	for _, p := range []struct {
		on bool
		f  field
	}{
		{r.Volume != "", fieldVolume},
		{r.VFolderID != uuid.Nil, fieldVFolder},
		{r.QuotaScopeID != uuid.Nil, fieldQuotaScope},
		{r.CloneSource != "", fieldCloneSource},
		{r.Limit != 0, fieldLimit},
		{r.Path != "", fieldPath},
		{r.RequesterUID != 0, fieldRequesterUID},
	} {
		if p.on {
			f |= p.f
		}
	}
	return f
}

// Validate checks the request against the rules of its operation. It does not check the
// expiry or the HMAC.
func (r Request) Validate() error {
	rule, ok := ruleOf(r.Operation)
	if !ok {
		return fmt.Errorf("%w: operation %q", ErrInvalid, r.Operation)
	}
	if err := validateName(r.OperationID, maxOperationIDLen, "_:-"); err != nil {
		return fmt.Errorf("%w: operation id: %w", ErrInvalid, err)
	}
	if r.Attempt < 1 || r.Attempt > maxAttempt {
		return fmt.Errorf("%w: attempt %d is not 1 to %d", ErrInvalid, r.Attempt, maxAttempt)
	}
	if r.StorageProxyID == uuid.Nil {
		return fmt.Errorf("%w: storage proxy id is empty", ErrInvalid)
	}
	if r.ExpiresAt <= 0 {
		return fmt.Errorf("%w: expires at %d is not positive", ErrInvalid, r.ExpiresAt)
	}
	if r.Limit < 0 {
		return fmt.Errorf("%w: limit %d is negative", ErrInvalid, r.Limit)
	}
	present := r.present()
	if missing := rule.required &^ present; missing != 0 {
		return fmt.Errorf("%w: %s needs %s", ErrInvalid, r.Operation, fieldNames(missing))
	}
	if extra := present &^ (rule.required | rule.optional); extra != 0 {
		return fmt.Errorf("%w: %s does not take %s", ErrInvalid, r.Operation, fieldNames(extra))
	}
	if r.Volume != "" {
		if err := validateName(r.Volume, maxVolumeLen, "_:.-"); err != nil || r.Volume[0] == '.' {
			return fmt.Errorf("%w: volume %q", ErrInvalid, r.Volume)
		}
	}
	for _, p := range []string{r.CloneSource, r.Path} {
		if p == "" {
			continue
		}
		if err := ValidateRelativePath(p); err != nil {
			return err
		}
	}
	if r.Operation == OperationCreateUserDirectory {
		if err := validateUserDirectoryPath(r.Path); err != nil {
			return err
		}
	}
	return nil
}

func fieldNames(f field) string {
	var names []string
	for _, n := range []struct {
		f    field
		name string
	}{
		{fieldVolume, "volume"},
		{fieldVFolder, "vfolder_id"},
		{fieldQuotaScope, "quota_scope_id"},
		{fieldCloneSource, "clone_source"},
		{fieldLimit, "limit"},
		{fieldPath, "path"},
		{fieldRequesterUID, "requester_uid"},
	} {
		if f&n.f != 0 {
			names = append(names, n.name)
		}
	}
	return strings.Join(names, ", ")
}

// validateName checks a non-empty name of at most limit bytes made of ASCII letters, digits
// and the characters of extra.
func validateName(s string, limit int, extra string) error {
	if s == "" || len(s) > limit {
		return fmt.Errorf("length %d is not 1 to %d", len(s), limit)
	}
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte(extra, c) >= 0:
		default:
			return fmt.Errorf("character %q is not allowed", c)
		}
	}
	return nil
}

// ValidateRelativePath checks a path relative to a volume root: no leading slash, no
// empty, `.` or `..` segment and no NUL.
func ValidateRelativePath(p string) error {
	if p == "" || len(p) > maxPathLen || strings.ContainsRune(p, 0) || strings.HasPrefix(p, "/") {
		return fmt.Errorf("%w: path %q", ErrInvalid, p)
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%w: path %q", ErrInvalid, p)
		}
	}
	return nil
}

func validateUserDirectoryPath(p string) error {
	i := strings.LastIndexByte(p, '/')
	if i <= len(userDirectorySfx) || !strings.HasSuffix(p[:i], userDirectorySfx) {
		return fmt.Errorf("%w: user directory path %q is not <vfolder path>%s/<user id>", ErrInvalid, p, userDirectorySfx)
	}
	id, err := uuid.Parse(p[i+1:])
	if err != nil || id.String() != p[i+1:] {
		return fmt.Errorf("%w: user directory path %q does not end with a user id", ErrInvalid, p)
	}
	return nil
}

// Canonical returns the normalized body that the HMAC covers: the JSON of every field in
// the order of Request, with no space and no HTML escape. A request that fails Validate
// has no canonical form.
func (r Request) Canonical() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// FileName is the name of the request file and of the state file: `<operation id>.<attempt>`.
func FileName(operationID string, attempt int) string {
	return operationID + "." + strconv.Itoa(attempt)
}

// FileID is what a request or state file name holds.
type FileID struct {
	OperationID string
	Attempt     int
}

// ParseFileName splits a file name into the operation id and the attempt.
func ParseFileName(name string) (FileID, error) {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return FileID{}, fmt.Errorf("%w: file name %q has no attempt", ErrInvalid, name)
	}
	attempt, err := strconv.Atoi(name[i+1:])
	if err != nil || attempt < 1 || attempt > maxAttempt || strconv.Itoa(attempt) != name[i+1:] {
		return FileID{}, fmt.Errorf("%w: file name %q attempt", ErrInvalid, name)
	}
	if err := validateName(name[:i], maxOperationIDLen, "_:-"); err != nil {
		return FileID{}, fmt.Errorf("%w: file name %q: %w", ErrInvalid, name, err)
	}
	return FileID{OperationID: name[:i], Attempt: attempt}, nil
}
