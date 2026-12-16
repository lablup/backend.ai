// Package artifactstorageapi holds what the REST handler and the GraphQL resolvers of the
// artifact storage share: the operations they call and the errors of a request that breaks a
// rule the schema cannot state.
package artifactstorageapi

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Ops are the operations of the artifact storage the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[artifactstorage.CreateInput, artifactstorage.Storage]
	capability.Getter[entity.ArtifactStorageID, artifactstorage.Storage]
	capability.Updater[entity.ArtifactStorageID, artifactstorage.UpdateInput, artifactstorage.UpdateItem, artifactstorage.Storage]
	capability.Purger[entity.ArtifactStorageID, artifactstorage.Storage]
	capability.GlobalOffsetSearcher[artifactstorage.SearchInput, artifactstorage.Storage]
	capability.GlobalAggregator[artifactstorage.AggregateInput]
	// Types lists the entity extensions of the storage types.
	Types(ctx context.Context) ([]artifactstorage.TypeInfo, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(artifactstorage.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(artifactstorage.Type(), op, errcode.InvalidInput).WithMsg(msg)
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

// SettingsConds converts the `settings` condition of a filter, a JSON object such as
// `{"region": "us-east-1"}`, to equality conditions on query keys in key order. A value that
// is not a string, a boolean or an integer, and an empty object, are invalid.
func SettingsConds(raw json.RawMessage) ([]entityext.KeyValue, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || len(obj) == 0 {
		return nil, InvalidFilter("settings of a filter must be an object with at least one key")
	}
	out := make([]entityext.KeyValue, 0, len(obj))
	for _, k := range slices.Sorted(maps.Keys(obj)) {
		v, err := queryValue(obj[k])
		if err != nil {
			return nil, InvalidFilter("settings key " + strconv.Quote(k) + " must be a string, an integer or a boolean")
		}
		out = append(out, entityext.KeyValue{Key: k, Value: v})
	}
	return out, nil
}

func queryValue(raw json.RawMessage) (entityext.QueryValue, error) {
	var zero entityext.QueryValue
	switch {
	case len(raw) == 0:
		return zero, errors.New("empty value")
	case raw[0] == '"':
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return zero, err
		}
		return entityext.StringValue(v), nil
	case string(raw) == "true" || string(raw) == "false":
		return entityext.BooleanValue(string(raw) == "true"), nil
	}
	n, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return zero, err
	}
	return entityext.IntegerValue(n), nil
}
