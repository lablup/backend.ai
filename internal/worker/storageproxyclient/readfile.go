package storageproxyclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

const pathReadFile = "/v1/folders/read-file"

// The error codes of readFolderFile (the Storage Proxy api contract).
const (
	codeFileNotFound   = "storage-proxy-file_read_not-found"
	codeFileRefused    = "storage-proxy-file_read_bad-request"
	codeFileForbidden  = "storage-proxy-file_read_forbidden"
	codeFileTooLarge   = "storage-proxy-file-size_read_bad-request"
	codeVolumeNotFound = "storage-proxy-volume_read_not-found"
)

// ReadFile reads the file at path, relative to the vfolder root, of the vfolder. The error is a
// Storage Proxy that cannot serve the request at all: it cannot be reached, refuses the component
// token or does not serve the volume. A call that times out and every other answer are in the
// state of the content.
func (c *Client) ReadFile(ctx context.Context, folder vfolder.Folder, path string) (vfolder.FileContent, error) {
	t, err := c.target(folder.VolumeName)
	if err != nil {
		return vfolder.FileContent{}, err
	}
	body, err := json.Marshal(struct {
		Volume       string    `json:"volume"`
		QuotaScopeID string    `json:"quota_scope_id"`
		VFolderID    uuid.UUID `json:"vfolder_id"`
		RelativePath string    `json:"relative_path,omitempty"`
		Path         string    `json:"path"`
	}{folder.VolumeName, folder.QuotaScopeID, folder.VFolderID.UUID(), folder.RelativePath, path})
	if err != nil {
		return vfolder.FileContent{}, fmt.Errorf("encode the file read: %w", err)
	}
	res, err := c.call(ctx, t, pathReadFile, body)
	if res.timedOut {
		return vfolder.FileContent{State: vfolder.FileTimedOut, Reason: err.Error()}, nil
	}
	if res.tooLarge {
		// The read limit of the Storage Proxy is over what this client takes.
		return vfolder.FileContent{State: vfolder.FileTooLarge, Reason: err.Error()}, nil
	}
	if err != nil {
		return vfolder.FileContent{}, err
	}
	if res.status == http.StatusOK {
		return vfolder.FileContent{State: vfolder.FileRead, Data: res.body}, nil
	}
	failure := res.failure(t, "the file read")
	if res.status == http.StatusUnauthorized || res.problem.code == codeVolumeNotFound {
		return vfolder.FileContent{}, failure
	}
	out := vfolder.FileContent{State: vfolder.FileUnavailable, Reason: failure.Error()}
	switch res.problem.code {
	case codeFileNotFound:
		out.State = vfolder.FileMissing
	case codeFileRefused, codeFileForbidden:
		out.State = vfolder.FileRefused
	case codeFileTooLarge:
		out.State = vfolder.FileTooLarge
	}
	return out, nil
}
