package schedulingprofileapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
)

// Ops are the operations of the scheduling profile the API calls. The store methods document
// the permission and the failures of each. A scheduling profile has no partial bulk update or
// purge.
type Ops interface {
	capability.Creator[schedulingprofile.CreateInput, schedulingprofile.Profile]
	capability.Getter[entity.SchedulingProfileID, schedulingprofile.Profile]
	capability.GlobalOffsetSearcher[schedulingprofile.SearchInput, schedulingprofile.Profile]
	capability.GlobalAggregator[schedulingprofile.AggregateInput]
	Update(ctx context.Context, id entity.SchedulingProfileID, in schedulingprofile.UpdateInput) (schedulingprofile.Profile, error)
	ReplaceWeights(ctx context.Context, id entity.SchedulingProfileID, in schedulingprofile.ReplaceWeightsInput) (schedulingprofile.Profile, error)
	Purge(ctx context.Context, id entity.SchedulingProfileID) (schedulingprofile.Profile, error)
	// ListSchedulers and ListAgentSelectors describe the kinds a profile may name.
	ListSchedulers(ctx context.Context) ([]entityext.Description, error)
	ListAgentSelectors(ctx context.Context) ([]entityext.Description, error)
}

// Stores are the stores the API of the scheduling profile calls.
type Stores struct {
	SchedulingProfiles Ops
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(schedulingprofile.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ParseSettings checks the settings or the handler options of a request of the operation op.
// The error keeps the field errors of the cause.
func ParseSettings(op errcode.Operation, raw []byte) (entityext.Settings, error) {
	s, err := entityext.NewSettings(raw)
	if err != nil {
		return entityext.Settings{}, errcode.NewEntity(schedulingprofile.Type(), op, errcode.InvalidInput).WithMsg(FailureMessage(err)).Wrap(err)
	}
	return s, nil
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(schedulingprofile.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
