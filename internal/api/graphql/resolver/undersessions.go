package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// underSessionSearchInput is the input of the sessions field of an entity (an image, a vfolder):
// the nested filter has no relation conditions, so it reads as the admin filter with none set.
func underSessionSearchInput(ctx context.Context, filter *gen.SessionFilter, orderBy []*gen.SessionOrderBy, limit, offset *int) (session.SearchInput, error) {
	in, err := sessionSearchInput(ctx, orderBy, limit, offset)
	if err != nil || filter == nil {
		return in, err
	}
	in.Filter, err = nestedSessionFilter(*filter)
	return in, err
}

// nestedSessionFilter converts the filter of a session of a relation or of an entity: it has no
// relation conditions, so it reads as the admin filter with none set.
func nestedSessionFilter(filter gen.SessionFilter) (session.Filter, error) {
	return sessionFilter(gen.AdminSessionFilter{
		EntityID: filter.EntityID, Name: filter.Name, SessionType: filter.SessionType, Tier: filter.Tier,
		Priority: filter.Priority, IsPreemptible: filter.IsPreemptible, ClusterSize: filter.ClusterSize, Tag: filter.Tag,
		State: filter.State, DesiredState: filter.DesiredState, Result: filter.Result, NetworkType: filter.NetworkType,
		NetworkID: filter.NetworkID, ProjectID: filter.ProjectID, UserID: filter.UserID,
		ResourceGroupID: filter.ResourceGroupID, SessionGroupID: filter.SessionGroupID, ReplicaID: filter.ReplicaID,
		BatchTimeoutSec: filter.BatchTimeoutSec, RequestedStartsAt: filter.RequestedStartsAt, StartedAt: filter.StartedAt,
		TerminatedAt: filter.TerminatedAt, CreatedAt: filter.CreatedAt, UpdatedAt: filter.UpdatedAt,
	})
}
