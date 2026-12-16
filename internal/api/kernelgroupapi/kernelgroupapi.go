// Package kernelgroupapi holds the operations of the rows under a kernel group that the REST
// handlers and the GraphQL resolvers call.
package kernelgroupapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the reads under a kernel group. Each needs the READ of the session of the kernel
// group; the store methods document the failures.
type Ops interface {
	// SearchEnvirons reads one page of the environment variables of a kernel group.
	SearchEnvirons(ctx context.Context, id entity.KernelGroupID, in kernelgroup.EnvironSearchInput) (query.Result[kernelgroup.Environ], error)
	// SearchResourceSlots reads one page of the requested resource slots of a kernel group.
	SearchResourceSlots(ctx context.Context, id entity.KernelGroupID, in kernelgroup.ResourceSlotSearchInput) (query.Result[kernelgroup.ResourceSlot], error)
	// SearchVFolderMounts reads one page of the virtual folder mounts of a kernel group.
	SearchVFolderMounts(ctx context.Context, id entity.KernelGroupID, in kernelgroup.VFolderMountSearchInput) (query.Result[kernelgroup.VFolderMount], error)
}

// InvalidFilter is the error of a filter or an order the kernel group API does not take.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(kernelgroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
