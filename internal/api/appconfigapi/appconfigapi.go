package appconfigapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// DefinitionOps are the operations of the definition the API calls. The store methods
// document the permission and the failures of each.
type DefinitionOps interface {
	capability.Creator[appconfig.DefinitionCreateInput, appconfig.Definition]
	capability.Getter[entity.AppConfigDefinitionID, appconfig.Definition]
	capability.GlobalOffsetSearcher[appconfig.DefinitionSearchInput, appconfig.Definition]
	Purge(ctx context.Context, id entity.AppConfigDefinitionID) (appconfig.Definition, error)
	PartialBulkPurge(ctx context.Context, ids []entity.AppConfigDefinitionID) (query.Partial[entity.AppConfigDefinitionID, appconfig.Definition], error)
}

// AllowListItemOps are the operations of the allow list item the API calls.
type AllowListItemOps interface {
	capability.Creator[appconfig.AllowListItemCreateInput, appconfig.AllowListItem]
	capability.Getter[entity.AppConfigAllowListItemID, appconfig.AllowListItem]
	capability.Updater[entity.AppConfigAllowListItemID, appconfig.AllowListItemUpdateInput, appconfig.AllowListItemUpdateItem, appconfig.AllowListItem]
	capability.GlobalOffsetSearcher[appconfig.AllowListItemSearchInput, appconfig.AllowListItem]
	Purge(ctx context.Context, id entity.AppConfigAllowListItemID) (appconfig.AllowListItem, error)
	PartialBulkPurge(ctx context.Context, ids []entity.AppConfigAllowListItemID) (query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem], error)
}

// FragmentOps are the operations of the fragment the API calls. Create makes a public
// fragment and CreateScoped one in a domain or a user.
type FragmentOps interface {
	Create(ctx context.Context, in appconfig.FragmentCreateInput) (appconfig.Fragment, error)
	CreateScoped(ctx context.Context, in appconfig.FragmentCreateInput) (appconfig.Fragment, error)
	capability.Getter[entity.AppConfigFragmentID, appconfig.Fragment]
	capability.Updater[entity.AppConfigFragmentID, appconfig.FragmentUpdateInput, appconfig.FragmentUpdateItem, appconfig.Fragment]
	capability.GlobalOffsetSearcher[appconfig.FragmentSearchInput, appconfig.Fragment]
	ScopedSearch(ctx context.Context, in appconfig.FragmentScopedSearchInput) (query.Result[appconfig.Fragment], error)
	capability.Purger[entity.AppConfigFragmentID, appconfig.Fragment]
}

// MergedOps is the merged read of the settings of the logged-in user.
type MergedOps interface {
	ReadMerged(ctx context.Context, names []string) ([]appconfig.Merged, error)
}

// Stores are the stores the API of the app config calls.
type Stores struct {
	Definitions DefinitionOps
	AllowList   AllowListItemOps
	Fragments   FragmentOps
	Merged      MergedOps
}

// UnsupportedLabels is the message of a filter that sets labels: the search has no condition on them.
const UnsupportedLabels = "the labels condition of a filter is not supported"

// UnsupportedFragmentRelations is the message of a fragment filter that sets labels or
// definition: the search has no condition on them.
const UnsupportedFragmentRelations = "the labels and definition conditions of a fragment filter are not supported"

// FragmentScopeFromAPI turns the domain id or the user id of a scope input into the scope;
// exactly one of them is set.
func FragmentScopeFromAPI(domainID, userID *uuid.UUID) appconfig.FragmentScope {
	if domainID != nil {
		return appconfig.FragmentScope{Type: appconfig.ScopeDomain, ID: *domainID}
	}
	return appconfig.FragmentScope{Type: appconfig.ScopeUser, ID: *userID}
}

// FragmentCreateInput builds the create input from the parts of the API input. A nil scope is
// the public one.
func FragmentCreateInput(def *uuid.UUID, name *string, scope *appconfig.FragmentScope, settings []byte) appconfig.FragmentCreateInput {
	in := appconfig.FragmentCreateInput{Name: name, Scope: scope, Settings: settings}
	if def != nil {
		id := entity.NewID[entity.AppConfigDefinitionKind](*def)
		in.DefinitionID = &id
	}
	return in
}

// Raw encodes the settings value of an API input as JSON.
func Raw[T any](v T, op errcode.Operation) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, InvalidSettings(op)
	}
	return raw, nil
}

// InvalidSettings is the error of settings that are not JSON.
func InvalidSettings(op errcode.Operation) error {
	return errcode.NewEntity(appconfig.FragmentType(), op, errcode.InvalidInput).WithMsg("settings must be a JSON object")
}

// UnsupportedRankOperators is the message of a rank filter that sets a range operator: the
// search compares the rank for equality only.
const UnsupportedRankOperators = "the range operators of a rank filter are not supported"

// ScopeTypeFromAPI converts a scope type of the API: lower case in REST, upper case in GraphQL.
func ScopeTypeFromAPI(s string) appconfig.ScopeType { return appconfig.ScopeType(strings.ToLower(s)) }

// ScopeTypeToAPI converts a scope type to the upper case value of the API.
func ScopeTypeToAPI(t appconfig.ScopeType) string { return strings.ToUpper(string(t)) }

// Rank narrows the rank of a request to int32; a value outside the range is invalid input.
func Rank(t entity.Type, op errcode.Operation, v int) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, errcode.NewEntity(t, op, errcode.InvalidInput).WithMsg("rank is out of the 32 bit integer range")
	}
	return int32(v), nil
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator:
// query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(t entity.Type, msg string) error {
	return errcode.NewEntity(t, errcode.Search, errcode.InvalidInput).WithMsg(msg)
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

// ValidEnum is a generated enum type: the request validation does not check its values.
type ValidEnum interface {
	~string
	Valid() bool
}

// EnumOperands are the operators of a generated enum filter.
type EnumOperands[G ValidEnum] struct {
	Equals, NotEquals *G
	In, NotIn         *[]G
}

// EnumFilter converts the operators of a generated enum filter to the filter of the domain
// type D. A value that is not a member of the enum is invalid input.
func EnumFilter[G ValidEnum, D ~string](t entity.Type, o EnumOperands[G]) (*query.EnumFilter[D], error) {
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, InvalidFilter(t, fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]D, len(*vs))
		for i := range *vs {
			c, err := one(&(*vs)[i])
			if err != nil {
				return nil, err
			}
			out[i] = *c
		}
		return out, nil
	}
	var out query.EnumFilter[D]
	var err error
	if out.Equals, err = one(o.Equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(o.NotEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(o.In); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(o.NotIn); err != nil {
		return nil, err
	}
	return &out, nil
}
