package datasource

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxNameLength is the longest name in characters.
const MaxNameLength = 64

// MaxBulkItems is the number of items a bulk operation takes at most.
const MaxBulkItems = 100

// Type is the entity type the errors and the audit entries of a data source name.
func Type() entity.Type { return datasourceentity.Kind{}.Type() }

// DataSource is a data source as the API reads it. It holds no secret value.
type DataSource struct {
	ID        datasourceentity.DataSourceID
	Name      string
	Signal    Signal
	Kind      string
	Config    entityext.Settings
	HasSecret bool
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateInput is the input of the create. Secret is the JSON object of the secret values, nil
// for none. Do not log it.
type CreateInput struct {
	Name      string
	Signal    Signal
	Kind      string
	Config    json.RawMessage
	Secret    json.RawMessage
	IsDefault bool
}

// UpdateInput is the input of the update: a field left out stays. Signal and kind do not
// change. A secret sent as null removes the secret; an object replaces the keys it holds, a key
// sent as null is removed. Do not log it.
type UpdateInput struct {
	Name      *string
	Config    json.RawMessage
	Secret    patch.Value[json.RawMessage]
	IsDefault *bool
}

// IsEmpty reports an input that changes no field.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.Config == nil && in.Secret.IsOmitted() && in.IsDefault == nil
}

// Validate checks the fields that need no stored row.
func (in UpdateInput) Validate() error {
	if in.Name == nil {
		return nil
	}
	return validateName(errcode.Update, *in.Name)
}

// Validate checks the fields of the create that need no plugin.
func (in CreateInput) Validate() error {
	if err := validateName(errcode.Create, in.Name); err != nil {
		return err
	}
	switch in.Signal {
	case SignalMetric, SignalLog:
		return nil
	}
	return InvalidField(errcode.Create, Field{Path: "signal", Rule: "enum", Msg: "signal is metric or log"})
}

func validateName(op errcode.Operation, name string) error {
	if n := len([]rune(name)); n < 1 || n > MaxNameLength {
		return InvalidField(op, Field{Path: "name", Rule: "size", Msg: fmt.Sprintf("name has 1 to %d characters", MaxNameLength)})
	}
	return nil
}

// Field is one invalid field of a write.
type Field = entityext.FieldError

// InvalidField is the invalid input of one field. Its message holds no value of the input.
func InvalidField(op errcode.Operation, f Field) error {
	return InvalidFields(op, entityext.FieldErrors{f})
}

// InvalidFields is InvalidField of several fields.
func InvalidFields(op errcode.Operation, fields entityext.FieldErrors) error {
	msg := "invalid data source"
	if len(fields) > 0 {
		msg = fields[0].Msg
	}
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg).Wrap(fields)
}

// PluginInput is what the plugin of a kind checks of a write. Secret is the whole secret the
// row will hold, nil for none. Do not log it.
type PluginInput struct {
	Signal Signal
	Kind   string
	Config json.RawMessage
	Secret json.RawMessage
}

// Kinds checks a write against the registered data source plugins. datasourceplugin
// implements it. The errors are those of InvalidFields, with the paths `kind`, `config...` and
// `secret...`.
type Kinds interface {
	Validate(op errcode.Operation, in PluginInput) (entityext.Settings, error)
}

// MergeSecret applies the secret patch of an update to the stored JSON object current, nil for
// none: a key that is not null replaces the key, one that is null removes it, and one the patch
// leaves out stays. The result is nil when no key is left.
func MergeSecret(op errcode.Operation, current, change json.RawMessage) (json.RawMessage, error) {
	merged := map[string]json.RawMessage{}
	if current != nil {
		if err := json.Unmarshal(current, &merged); err != nil {
			return nil, errcode.NewEntity(Type(), op, errcode.Internal).WithMsg("the stored secret is not an object")
		}
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(change, &keys); err != nil || keys == nil {
		return nil, InvalidField(op, Field{Path: "secret", Rule: "type", Msg: "secret must be an object"})
	}
	for k, v := range keys {
		if string(v) == "null" {
			delete(merged, k)
			continue
		}
		merged[k] = v
	}
	if len(merged) == 0 {
		return nil, nil
	}
	return json.Marshal(merged)
}

// Filter is the filter of a data source search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Signal    *query.EnumFilter[Signal]
	Kind      *query.StringFilter
	IsDefault *bool
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of the data source search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// AgentPair is one data source and one agent, the two ends of a link. AgentID is the first
// field so that a bulk write runs the pairs by agent (pipeline.WriteBulk orders the items by
// their printed form): a link change locks its agent until the end of the transaction.
type AgentPair struct {
	AgentID      entity.AgentID
	DataSourceID datasourceentity.DataSourceID
}

// Ends are the two entities of the pair.
func (p AgentPair) Ends() []entity.RuntimeID {
	return []entity.RuntimeID{p.DataSourceID.Runtime(), p.AgentID.Runtime()}
}

// AgentLink is the data source an agent sends a signal to.
type AgentLink struct {
	AgentPair
	Signal Signal
}

// AgentFilter is the filter of the links.
type AgentFilter struct {
	DataSourceID *query.UUIDFilter
	AgentID      *query.UUIDFilter
	Signal       *query.EnumFilter[Signal]

	And []AgentFilter
	Or  []AgentFilter
	Not []AgentFilter
}

// AgentSearchInput is the input of the link search. The order is the agent id, then the signal.
type AgentSearchInput struct {
	Filter AgentFilter
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in AgentSearchInput) OffsetPage() query.Page { return in.Page }

// AgentList is one page of the links of one data source.
type AgentList struct {
	DataSourceID datasourceentity.DataSourceID
	Page         query.Result[AgentLink]
}

// AgentLinks is the data sources of one agent, at most one for each signal, the signal first.
type AgentLinks struct {
	AgentID entity.AgentID
	Links   []AgentLink
}

// ValidatePairs checks the pairs of a bulk operation: at least one, at most MaxBulkItems.
func ValidatePairs(op errcode.Operation, pairs []AgentPair) error {
	if len(pairs) == 0 || len(pairs) > MaxBulkItems {
		return InvalidField(op, Field{Path: "items", Rule: "size", Msg: fmt.Sprintf("a bulk operation takes from 1 to %d pairs", MaxBulkItems)})
	}
	return nil
}

// ValidateIDs checks the ids of a bulk get: at least one, at most MaxBulkItems, each once.
func ValidateIDs(op errcode.Operation, ids []datasourceentity.DataSourceID) error {
	if len(ids) == 0 || len(ids) > MaxBulkItems {
		return InvalidField(op, Field{Path: "ids", Rule: "size", Msg: fmt.Sprintf("a bulk operation takes from 1 to %d ids", MaxBulkItems)})
	}
	got := map[datasourceentity.DataSourceID]struct{}{}
	for _, id := range ids {
		if _, ok := got[id]; ok {
			return InvalidField(op, Field{Path: "ids", Rule: "unique", Msg: "an id is named twice"})
		}
		got[id] = struct{}{}
	}
	return nil
}

// AgentListInput is the input of the links under several data sources.
type AgentListInput struct {
	DataSources []datasourceentity.DataSourceID
	Page        query.Page
	Skip        query.Skip
}

// PublicDataSource is a data source as any signed-in user reads it, to choose one of a query. It
// is a type of its own so that a field added to DataSource does not reach them: it holds no
// kind, config, secret or agent.
type PublicDataSource struct {
	ID        datasourceentity.DataSourceID
	Name      string
	Signal    Signal
	IsDefault bool
}

// PublicFilter is the filter of the search of every signed-in user. The conditions that are set
// apply together.
type PublicFilter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Signal    *query.EnumFilter[Signal]
	IsDefault *bool
}

// PublicSearchInput is the input of the search of every signed-in user. The order is the newest
// data source first.
type PublicSearchInput struct {
	Filter PublicFilter
	Page   query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in PublicSearchInput) OffsetPage() query.Page { return in.Page }
