package storageproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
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
	maxMessageLen     = 4096
	maxErrorCodeLen   = 64
	maxAttempt        = 1 << 20
	maxKeyVersion     = 1 << 20
	userDirectorySfx  = ".users"
	usageTimeLayout   = "2006-01-02T15:04:05Z"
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
//   - OperationID is the idempotency key of the operation (ParseOperationID).
//   - Attempt is the number of the try, starting at 1.
//   - KeyVersion is the version of the worker key that signed the request. Sign sets it.
//   - StorageProxyID is the Storage Proxy that runs the request.
//   - Volume is the volume the operation runs on.
//   - VFolderID is the vfolder of the operation.
//   - QuotaScopeID is the quota scope that holds the new vfolder or user directory, `user:<id>`
//     or `project:<id>` (ParseQuotaScopeID).
//   - CloneSource is the path of the source vfolder, relative to the volume root.
//   - Limit is the size limit of the quota scope in bytes. Zero means no limit.
//   - Path is the path the operation works on, relative to the volume root: the vfolder to
//     purge, or the user directory `<vfolder path>.users/<user id>` to create.
//   - RequesterUID is the uid that owns the created directory. It is not zero.
//   - ExpiresAt is the time after which the request is not run, in Unix seconds.
type Request struct {
	OperationID    string           `json:"operation_id"`
	Operation      Operation        `json:"operation"`
	Attempt        int              `json:"attempt"`
	KeyVersion     int              `json:"key_version"`
	StorageProxyID uuid.UUID        `json:"storage_proxy_id"`
	Volume         string           `json:"volume"`
	VFolderID      entity.VFolderID `json:"vfolder_id"`
	QuotaScopeID   string           `json:"quota_scope_id"`
	CloneSource    string           `json:"clone_source"`
	Limit          int64            `json:"limit"`
	Path           string           `json:"path"`
	RequesterUID   uint32           `json:"requester_uid"`
	ExpiresAt      int64            `json:"expires_at"`
}

// SignedRequest is the content of a request file: the request and the HMAC of its
// canonical form, in lower case hex.
type SignedRequest struct {
	Request
	HMAC string `json:"hmac"`
}

// OperationIDParts is what an operation id holds. VFolderID is set for the operations of a
// vfolder, UserID for the user directory, Volume and RequestedAt for the usage.
type OperationIDParts struct {
	Operation   Operation
	VFolderID   entity.VFolderID
	UserID      entity.UserID
	Volume      string
	RequestedAt time.Time
}

// ParseOperationID checks the format of an operation id and returns its parts:
//
//   - `<operation>:<vfolder id>` for create_folder, clone_folder and purge_folder
//   - `create_user_directory:<vfolder id>:<user id>`
//   - `refresh_usage:<volume>:<time>`, with the time in UTC as `2006-01-02T15:04:05Z`, so the
//     Storage Proxy worker picks the latest request of a volume by it
//
// An id is at most 128 characters of ASCII letters, digits, `_`, `:` and `-`.
func ParseOperationID(id string) (OperationIDParts, error) {
	if err := validateName(id, maxOperationIDLen, "_:-"); err != nil {
		return OperationIDParts{}, fmt.Errorf("%w: operation id: %w", ErrInvalid, err)
	}
	name, rest, _ := strings.Cut(id, ":")
	parts := OperationIDParts{Operation: Operation(name)}
	var err error
	switch parts.Operation {
	case OperationCreateFolder, OperationCloneFolder, OperationPurgeFolder:
		parts.VFolderID, err = parseVFolderID(rest)
	case OperationCreateUserDirectory:
		vf, user, ok := strings.Cut(rest, ":")
		if !ok {
			err = errors.New("no user id")
			break
		}
		if parts.VFolderID, err = parseVFolderID(vf); err != nil {
			break
		}
		var u uuid.UUID
		if u, err = parseCanonicalUUID(user); err == nil {
			parts.UserID = entity.NewID[entity.UserKind](u)
		}
	case OperationRefreshUsage:
		parts, err = parseUsageSuffix(rest)
	default:
		err = fmt.Errorf("operation %q", name)
	}
	if err != nil {
		return OperationIDParts{}, fmt.Errorf("%w: operation id %q: %w", ErrInvalid, id, err)
	}
	return parts, nil
}

func parseCanonicalUUID(s string) (uuid.UUID, error) {
	u, err := uuid.Parse(s)
	if err != nil || u == uuid.Nil || u.String() != s {
		return uuid.Nil, fmt.Errorf("%q is not a lower case id", s)
	}
	return u, nil
}

func parseVFolderID(s string) (entity.VFolderID, error) {
	u, err := parseCanonicalUUID(s)
	if err != nil {
		return entity.VFolderID{}, err
	}
	return entity.NewID[entity.VFolderKind](u), nil
}

func parseUsageSuffix(rest string) (OperationIDParts, error) {
	parts := OperationIDParts{Operation: OperationRefreshUsage}
	n := len(usageTimeLayout)
	if len(rest) < n+2 || rest[len(rest)-n-1] != ':' {
		return parts, errors.New("not <volume>:<time>")
	}
	volume, stamp := rest[:len(rest)-n-1], rest[len(rest)-n:]
	if err := validateVolume(volume); err != nil {
		return parts, err
	}
	at, err := time.Parse(usageTimeLayout, stamp)
	if err != nil || at.Format(usageTimeLayout) != stamp {
		return parts, fmt.Errorf("time %q", stamp)
	}
	parts.Volume, parts.RequestedAt = volume, at
	return parts, nil
}

func validateVolume(v string) error {
	if err := validateName(v, maxVolumeLen, "_-"); err != nil {
		return fmt.Errorf("volume %q: %w", v, err)
	}
	return nil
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
			required: fieldVolume | fieldVFolder | fieldQuotaScope | fieldRequesterUID,
			optional: fieldLimit,
		}, true
	case OperationCloneFolder:
		return fieldRule{
			required: fieldVolume | fieldVFolder | fieldQuotaScope | fieldCloneSource | fieldRequesterUID,
			optional: fieldLimit,
		}, true
	case OperationPurgeFolder:
		return fieldRule{required: fieldVolume | fieldVFolder | fieldPath}, true
	case OperationCreateUserDirectory:
		return fieldRule{
			required: fieldVolume | fieldVFolder | fieldQuotaScope | fieldPath | fieldRequesterUID,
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
		{!r.VFolderID.IsZero(), fieldVFolder},
		{r.QuotaScopeID != "", fieldQuotaScope},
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
	parts, err := ParseOperationID(r.OperationID)
	if err != nil {
		return err
	}
	if parts.Operation != r.Operation {
		return fmt.Errorf("%w: operation id %q is not of %s", ErrInvalid, r.OperationID, r.Operation)
	}
	if r.Attempt < 1 || r.Attempt > maxAttempt {
		return fmt.Errorf("%w: attempt %d is not 1 to %d", ErrInvalid, r.Attempt, maxAttempt)
	}
	if r.KeyVersion < 1 || r.KeyVersion > maxKeyVersion {
		return fmt.Errorf("%w: key version %d is not 1 to %d", ErrInvalid, r.KeyVersion, maxKeyVersion)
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
	if r.QuotaScopeID != "" {
		if _, err := ParseQuotaScopeID(r.QuotaScopeID); err != nil {
			return err
		}
	}
	if r.Volume != "" {
		if err := validateVolume(r.Volume); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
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
	return r.validateOperationFields(parts)
}

func (r Request) validateOperationFields(parts OperationIDParts) error {
	switch r.Operation {
	case OperationCreateFolder, OperationCloneFolder, OperationPurgeFolder:
		if parts.VFolderID != r.VFolderID {
			return fmt.Errorf("%w: operation id %q is not of vfolder %s", ErrInvalid, r.OperationID, r.VFolderID)
		}
	case OperationCreateUserDirectory:
		if parts.VFolderID != r.VFolderID {
			return fmt.Errorf("%w: operation id %q is not of vfolder %s", ErrInvalid, r.OperationID, r.VFolderID)
		}
		user, err := userDirectoryUser(r.Path)
		if err != nil {
			return err
		}
		if user != parts.UserID.UUID() {
			return fmt.Errorf("%w: operation id %q is not of the user of path %q", ErrInvalid, r.OperationID, r.Path)
		}
	case OperationRefreshUsage:
		if parts.Volume != r.Volume {
			return fmt.Errorf("%w: operation id %q is not of volume %q", ErrInvalid, r.OperationID, r.Volume)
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

// validText checks valid UTF-8 with no control character.
func validText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// ValidateRelativePath checks a path relative to a volume root: valid UTF-8, no control
// character or backslash, no leading slash, no empty, `.` or `..` segment, and not inside the
// management directory `.bai`.
func ValidateRelativePath(p string) error {
	if p == "" || len(p) > maxPathLen || !validText(p) || strings.ContainsRune(p, '\\') || strings.HasPrefix(p, "/") {
		return fmt.Errorf("%w: path %q", ErrInvalid, p)
	}
	for i, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || (i == 0 && strings.EqualFold(seg, ManagementDir)) {
			return fmt.Errorf("%w: path %q", ErrInvalid, p)
		}
	}
	return nil
}

// userDirectoryUser returns the user id of `<vfolder path>.users/<user id>`.
// UserDirectoryPath returns the path of the directory of the user in the vfolder at folder, both
// relative to the volume root: `<folder>.users/<user id>`.
func UserDirectoryPath(folder string, user uuid.UUID) string {
	return folder + userDirectorySfx + "/" + user.String()
}

func userDirectoryUser(p string) (uuid.UUID, error) {
	i := strings.LastIndexByte(p, '/')
	if i <= len(userDirectorySfx) || !strings.HasSuffix(p[:i], userDirectorySfx) {
		return uuid.Nil, fmt.Errorf("%w: user directory path %q is not <vfolder path>%s/<user id>", ErrInvalid, p, userDirectorySfx)
	}
	id, err := parseCanonicalUUID(p[i+1:])
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: user directory path %q does not end with a user id", ErrInvalid, p)
	}
	return id, nil
}

// The kinds of a quota scope.
const (
	QuotaScopeUser    = "user"
	QuotaScopeProject = "project"
)

// QuotaScope is a parsed quota scope id: the kind and the id of the user or the project.
type QuotaScope struct {
	Kind string
	ID   uuid.UUID
}

// ParseQuotaScopeID checks a quota scope id, `user:<id>` or `project:<id>` with a lower case id,
// and returns its kind and id.
func ParseQuotaScopeID(s string) (QuotaScope, error) {
	kind, id, ok := strings.Cut(s, ":")
	if !ok || (kind != QuotaScopeUser && kind != QuotaScopeProject) {
		return QuotaScope{}, fmt.Errorf("%w: quota scope id %q is not user:<id> or project:<id>", ErrInvalid, s)
	}
	u, err := parseCanonicalUUID(id)
	if err != nil {
		return QuotaScope{}, fmt.Errorf("%w: quota scope id %q: %w", ErrInvalid, s, err)
	}
	return QuotaScope{Kind: kind, ID: u}, nil
}

// canonicalJSON is the JSON of v with no space and no HTML escape.
func canonicalJSON[T any](v T) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Canonical returns the normalized body that the HMAC covers: the JSON of every field in
// the order of Request, with no space and no HTML escape. A request that fails Validate
// has no canonical form.
func (r Request) Canonical() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return canonicalJSON(r)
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
	if _, err := ParseOperationID(name[:i]); err != nil {
		return FileID{}, err
	}
	return FileID{OperationID: name[:i], Attempt: attempt}, nil
}
