package resolver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/notificationchannelapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// notificationChannelResolvers is the part of the Resolver the NotificationChannel resolvers
// read: its Ops and its node loaders.
type notificationChannelResolvers struct {
	// NotificationChannels runs the operations of the notification channel.
	NotificationChannels notificationchannelapi.Ops
	// NotificationChannelTester sends the test message of a notification channel.
	NotificationChannelTester notificationchannelapi.Tester
}

// UseNotificationChannels sets the Ops of the notification channel.
func (r *Resolver) UseNotificationChannels(ops notificationchannelapi.Ops) {
	r.NotificationChannels = ops
}

// UseNotificationChannelTester sets the sender of the test messages of the notification channel.
func (r *Resolver) UseNotificationChannelTester(t notificationchannelapi.Tester) {
	r.NotificationChannelTester = t
}

func (*notificationChannelResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[notificationChannelTypeName] = dataloadgen.NewLoader(r.notificationChannelNodes, opts...)
}

// notificationChannelTypeName is the GraphQL type name of a notification channel, the type name
// of its Relay id.
const notificationChannelTypeName = "NotificationChannel"

func notificationChannelID(id uuid.UUID) entity.NotificationChannelID {
	return entity.NewID[entity.NotificationChannelKind](id)
}

func notificationChannelIDs(ids []uuid.UUID) []entity.NotificationChannelID {
	out := make([]entity.NotificationChannelID, len(ids))
	for i, id := range ids {
		out[i] = notificationChannelID(id)
	}
	return out
}

func notificationChannelNode(v notificationchannel.Channel) *gen.NotificationChannel {
	out := &gen.NotificationChannel{
		ID:           compat.EncodeID(notificationChannelTypeName, v.ID),
		EntityID:     v.ID.UUID(),
		Name:         v.Name,
		Description:  v.Description,
		Type:         v.Type,
		Settings:     v.Settings.JSON(),
		SecretFields: v.SecretFields,
		Enabled:      v.Enabled,
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if v.CreatedBy != nil {
		id := v.CreatedBy.UUID()
		out.CreatedBy = &id
	}
	return out
}

func notificationChannelPage(res query.Result[notificationchannel.Channel]) *gen.NotificationChannelPage {
	out := &gen.NotificationChannelPage{Items: make([]*gen.NotificationChannel, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, notificationChannelNode(v))
	}
	return out
}

func notificationChannelPayload(res query.Partial[entity.NotificationChannelID, notificationchannel.Channel]) *gen.PartialBulkNotificationChannelPayload {
	out := &gen.PartialBulkNotificationChannelPayload{
		Successes: make([]*gen.NotificationChannel, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, notificationChannelNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: notificationchannelapi.FailureMessage(f.Err)})
	}
	return out
}

func notificationChannelTypeNode(d entityext.Description) *gen.NotificationChannelType {
	out := &gen.NotificationChannelType{
		Name:           string(d.Name),
		Enabled:        d.Enabled,
		SettingsSchema: d.SettingsSchema,
		SecretSchema:   d.SecretSchema,
		SecretFields:   d.SecretFields,
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if d.SecretSchema == nil {
		out.SecretSchema = json.RawMessage(`{}`)
	}
	return out
}

// notificationChannelJSON converts a settings or secret value of an input to JSON.
func notificationChannelJSON(op errcode.Operation, field string, v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, notificationchannelapi.InvalidInput(op, field+" is not valid JSON")
	}
	return raw, nil
}

// notificationChannelUpdateInput converts an update input. A field left out is omitted.
func notificationChannelUpdateInput(in gen.UpdateNotificationChannelInput) (notificationchannel.UpdateInput, error) {
	out := notificationchannel.UpdateInput{Name: in.Name, Enabled: in.Enabled}
	if v, ok := in.Description.ValueOK(); ok {
		out.Description = nullable(v)
	}
	var err error
	if in.Settings != nil {
		if out.Settings, err = notificationChannelJSON(errcode.Update, "settings", in.Settings); err != nil {
			return out, err
		}
	}
	if in.Secret != nil {
		if out.Secret, err = notificationChannelJSON(errcode.Update, "secret", in.Secret); err != nil {
			return out, err
		}
	}
	return out, nil
}

func notificationChannelOrders(keys []*gen.NotificationChannelOrderBy) []query.Order[notificationchannel.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[notificationchannel.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field notificationchannel.OrderField
			dir   *gen.OrderDirection
		}{
			{notificationchannel.OrderCreatedAt, k.CreatedAt}, {notificationchannel.OrderUpdatedAt, k.UpdatedAt},
			{notificationchannel.OrderName, k.Name},
		} {
			if e.dir != nil {
				out = append(out, query.Order[notificationchannel.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func notificationChannelRuleRelation(f *gen.NotificationRuleRelationFilter) *notificationchannel.RuleRelationFilter {
	if f == nil {
		return nil
	}
	out := &notificationchannel.RuleRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **notificationchannel.RuleFilter
		src *gen.NotificationRuleFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := notificationchannel.RuleFilter{
			EntityID: uuidFilter(m.src.EntityID), Name: stringFilter(m.src.Name), RuleType: stringFilter(m.src.RuleType),
			ChannelID: uuidFilter(m.src.ChannelID), Enabled: m.src.Enabled,
			CreatedAt: timeFilter(m.src.CreatedAt), UpdatedAt: timeFilter(m.src.UpdatedAt),
		}
		*m.dst = &c
	}
	return out
}

func adminNotificationChannelFilter(f gen.AdminNotificationChannelFilter) notificationchannel.Filter {
	out := notificationchannel.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Type: stringFilter(f.Type), Enabled: f.Enabled,
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Rules: notificationChannelRuleRelation(f.Rules), Labels: entityLabelRelationFilter(f.Labels),
	}
	for _, m := range []struct {
		dst *[]notificationchannel.Filter
		src []*gen.AdminNotificationChannelFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]notificationchannel.Filter, len(m.src))
		for i, n := range m.src {
			list[i] = adminNotificationChannelFilter(*n)
		}
		*m.dst = list
	}
	return out
}

// notificationChannelSearchInput converts the arguments of the search.
func notificationChannelSearchInput(ctx context.Context, filter *gen.AdminNotificationChannelFilter, orderBy []*gen.NotificationChannelOrderBy, limit, offset *int) (notificationchannel.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return notificationchannel.SearchInput{}, err
	}
	in := notificationchannel.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = adminNotificationChannelFilter(*filter)
	}
	if orderBy != nil {
		in.Order = notificationChannelOrders(orderBy)
	}
	return in, nil
}

// notificationChannelNodes is the batch function of the NotificationChannel loader: it reads
// the channels of keys in one bulk get and answers one node per key, in the order of keys. A
// channel that is missing or unreadable is a nil node and no error.
func (r *Resolver) notificationChannelNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.NotificationChannelID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, notificationChannelID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.NotificationChannels.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.NotificationChannel, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = notificationChannelNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
