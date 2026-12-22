package server

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/lablup/backend.ai/internal/api/storageproxy/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	// folderDomain is the domain of the error of a vfolder whose folder cannot be opened, so it is
	// not taken for a file that is missing.
	folderDomain errcode.ErrorDomain = "storage-proxy-folder"
	// fileSizeDomain is the domain of the error of a file over the read limit.
	fileSizeDomain errcode.ErrorDomain = "storage-proxy-file-size"
)

// ReadFolderFile answers the content of a regular file of a vfolder.
func (h *Handler) ReadFolderFile(_ context.Context, r gen.ReadFolderFileRequestObject) (gen.ReadFolderFileResponseObject, error) {
	data, err := h.readFolderFile(*r.Body)
	if err != nil {
		return nil, err
	}
	return gen.ReadFolderFile200ApplicationoctetStreamResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

func (h *Handler) readFolderFile(r gen.ReadFolderFileRequest) ([]byte, error) {
	scope, err := storageproxy.ParseQuotaScopeID(r.QuotaScopeId)
	if err != nil {
		return nil, invalid(err)
	}
	if !vfolder.ValidFilePath(r.Path) {
		return nil, errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.InvalidInput).WithMsg("the path is not a path inside the vfolder")
	}
	root, ok := h.volumes[r.Volume]
	if !ok {
		return nil, errcode.NewSystem(volumeDomain, errcode.Read, errcode.NotFound).WithMsg(fmt.Sprintf("volume %q is not served by this Storage Proxy", r.Volume))
	}
	spec := volume.TreeSpec{VolumeRoot: root, Scope: scope, VFolder: entity.NewID[entity.VFolderKind](r.VfolderId)}
	if r.RelativePath != nil {
		spec.RelativePath = *r.RelativePath
	}
	tree, err := volume.OpenTree(spec)
	if err != nil {
		return nil, errcode.NewSystem(folderDomain, errcode.Read, errcode.NotFound).WithMsg("the folder of the vfolder cannot be opened").Wrap(err)
	}
	defer func() { _ = tree.Close() }()
	file, err := tree.OpenFile(r.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if file.Size > h.readMax {
		return nil, h.tooLarge()
	}
	// The file may grow while it is read.
	data, err := io.ReadAll(io.LimitReader(file, h.readMax+1))
	if err != nil {
		return nil, internal(errcode.Read, err)
	}
	if int64(len(data)) > h.readMax {
		return nil, h.tooLarge()
	}
	return data, nil
}

func (h *Handler) tooLarge() error {
	return errcode.NewSystem(fileSizeDomain, errcode.Read, errcode.InvalidInput).WithMsg(fmt.Sprintf("the file is over %d bytes", h.readMax))
}
