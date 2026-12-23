package server

import (
	"bytes"
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/api/storageproxy/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	// usageDomain is the domain of the error of a volume with no usage file.
	usageDomain errcode.ErrorDomain = "storage-proxy-usage"
	// usageSizeDomain is the domain of the error of a usage file over the size limit.
	usageSizeDomain errcode.ErrorDomain = "storage-proxy-usage-size"
)

// ReadUsage answers the usage file of a volume as it is.
func (h *Handler) ReadUsage(_ context.Context, r gen.ReadUsageRequestObject) (gen.ReadUsageResponseObject, error) {
	data, err := h.readUsage(r.Params.Volume)
	if err != nil {
		return nil, err
	}
	return gen.ReadUsage200ApplicationoctetStreamResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

func (h *Handler) readUsage(name string) ([]byte, error) {
	root, ok := h.volumes[name]
	if !ok {
		return nil, errcode.NewSystem(volumeDomain, errcode.Read, errcode.NotFound).WithMsg(fmt.Sprintf("volume %q is not served by this Storage Proxy", name))
	}
	dir, err := volume.OpenDir(root, volume.UsageDir)
	if err != nil {
		return nil, internal(errcode.Read, err)
	}
	defer func() { _ = dir.Close() }()
	file, err := volume.ReadFile(dir, storageproxy.UsageFileName, storageproxy.MaxUsageSize)
	if isNotExist(err) {
		return nil, errcode.NewSystem(usageDomain, errcode.Read, errcode.NotFound).WithMsg("the volume has no usage file")
	}
	if err != nil {
		return nil, internal(errcode.Read, err)
	}
	if len(file.Data) > storageproxy.MaxUsageSize {
		return nil, errcode.NewSystem(usageSizeDomain, errcode.Read, errcode.InvalidInput).WithMsg(fmt.Sprintf("the usage file is over %d bytes", storageproxy.MaxUsageSize))
	}
	return file.Data, nil
}
