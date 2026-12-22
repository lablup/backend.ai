package vfolder

import (
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// FileOperation is a file operation the Storage Proxy runs for the holder of a file token.
type FileOperation string

// The file operations. The first two read the files, the others change them.
const (
	FileList     FileOperation = "list"
	FileDownload FileOperation = "download"
	FileMkdir    FileOperation = "mkdir"
	FileRename   FileOperation = "rename"
	FileUpload   FileOperation = "upload"
	FileDelete   FileOperation = "delete"
)

// The lifetime of a file token: the shortest of the operations it allows.
const (
	FileTokenReadTTL        = 5 * time.Minute
	FileTokenWriteTTL       = 2 * time.Minute
	FileTokenDestructiveTTL = time.Minute
)

// MaxPathPrefixBytes is the longest path prefix.
const MaxPathPrefixBytes = 4096

// RootPath is the path prefix of a token that is not limited to a subtree.
const RootPath = "."

// Reads reports whether the operation reads the files.
func (o FileOperation) Reads() bool { return o == FileList || o == FileDownload }

// Known reports whether o is a file operation.
func (o FileOperation) Known() bool {
	switch o {
	case FileList, FileDownload, FileMkdir, FileRename, FileUpload, FileDelete:
		return true
	}
	return false
}

// TTL is the lifetime of a token that allows only this operation.
func (o FileOperation) TTL() time.Duration {
	switch {
	case o.Reads():
		return FileTokenReadTTL
	case o == FileDelete:
		return FileTokenDestructiveTTL
	}
	return FileTokenWriteTTL
}

// FileTokenInput is the input of the issue of a file token.
type FileTokenInput struct {
	Operations []string
	// PathPrefix limits the operations to a subtree. Nil is RootPath.
	PathPrefix *string
}

// FileGrant is a valid FileTokenInput: the operations once each, in the order of first
// appearance, and the cleaned path prefix.
type FileGrant struct {
	Operations []FileOperation
	PathPrefix string
}

// Validate checks the input and returns its grant. An unknown operation, no operation and a
// path prefix that is absolute or leaves the vfolder are invalid input.
func (in FileTokenInput) Validate() (FileGrant, error) {
	if len(in.Operations) == 0 {
		return FileGrant{}, invalid(errcode.Create, "operations needs at least one operation")
	}
	var g FileGrant
	for _, s := range in.Operations {
		op := FileOperation(s)
		if !op.Known() {
			return FileGrant{}, invalid(errcode.Create, "unknown file operation "+s)
		}
		if !slices.Contains(g.Operations, op) {
			g.Operations = append(g.Operations, op)
		}
	}
	g.PathPrefix = RootPath
	if in.PathPrefix != nil && *in.PathPrefix != "" {
		if len(*in.PathPrefix) > MaxPathPrefixBytes {
			return FileGrant{}, invalid(errcode.Create, "path_prefix is too long")
		}
		if strings.ContainsFunc(*in.PathPrefix, unicode.IsControl) {
			return FileGrant{}, invalid(errcode.Create, "path_prefix must not hold a control character")
		}
		p := path.Clean(*in.PathPrefix)
		if path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") {
			return FileGrant{}, invalid(errcode.Create, "path_prefix must be a path inside the vfolder")
		}
		g.PathPrefix = p
	}
	return g, nil
}

// ReadOnly reports whether the grant has no operation that changes the files.
func (g FileGrant) ReadOnly() bool { return !g.Writes() }

// Reads reports whether the grant has an operation that reads the files.
func (g FileGrant) Reads() bool { return slices.ContainsFunc(g.Operations, FileOperation.Reads) }

// Writes reports whether the grant has an operation that changes the files.
func (g FileGrant) Writes() bool {
	return slices.ContainsFunc(g.Operations, func(o FileOperation) bool { return !o.Reads() })
}

// TTL is the lifetime of the token: the shortest of its operations.
func (g FileGrant) TTL() time.Duration {
	ttl := FileTokenReadTTL
	for _, o := range g.Operations {
		ttl = min(ttl, o.TTL())
	}
	return ttl
}

// FileTarget is where the files of a vfolder are: the volume the Storage Proxy serves them
// from.
type FileTarget struct {
	VFolderID    entity.VFolderID
	VolumeName   string
	QuotaScopeID string
	// RelativePath is the stored folder relative to the volume root. Empty when none is stored.
	RelativePath string
}

// The permissions of a storage policy a file operation needs, as the storage policy names them.
const (
	PolicyUploadFile    = "upload-file"
	PolicyDownloadFile  = "download-file"
	PolicyModifyVFolder = "modify-vfolder"
)

// StoragePermissions are the permissions of the storage policy the grant needs on the volume:
// upload-file for an upload, download-file for a download and modify-vfolder for a mkdir, a
// rename and a delete. A list needs none, as in main.
func (g FileGrant) StoragePermissions() []string {
	var out []string
	add := func(p string) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	for _, o := range g.Operations {
		switch o {
		case FileList:
		case FileUpload:
			add(PolicyUploadFile)
		case FileDownload:
			add(PolicyDownloadFile)
		case FileMkdir, FileRename, FileDelete:
			add(PolicyModifyVFolder)
		}
	}
	return out
}

// CheckFileAccessible fails when the files of a vfolder in the state cannot be worked on, or
// the vfolder has no volume. A vfolder under a purge request is a conflict.
func CheckFileAccessible(state lifecycle.State, desired lifecycle.DesiredState, volume string) error {
	if state != lifecycle.StateReady || desired != lifecycle.NoRequest || volume == "" {
		return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg("the files of the vfolder are not available")
	}
	return nil
}

// FileToken is an issued file token: the signed token, the address of the Storage Proxy to send
// it to and the time it expires.
type FileToken struct {
	Token     string
	URL       string
	ExpiresAt time.Time
}
