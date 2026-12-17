package resolver

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/notificationruleapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// notificationRuleResolvers is the part of the Resolver the NotificationRule resolvers read:
// its Ops and its node loaders.
type notificationRuleResolvers struct {
	// NotificationRules runs the operations of the notification rule.
	NotificationRules notificationruleapi.Ops
	// NotificationRuleTester sends the test message of a notification rule.
	NotificationRuleTester notificationruleapi.Tester
}

// UseNotificationRules sets the Ops of the notification rule.
func (r *Resolver) UseNotificationRules(ops notificationruleapi.Ops) { r.NotificationRules = ops }

// UseNotificationRuleTester sets the sender of the test messages of the notification rule.
func (r *Resolver) UseNotificationRuleTester(t notificationruleapi.Tester) {
	r.NotificationRuleTester = t
}

func (*notificationRuleResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[notificationRuleTypeName] = dataloadgen.NewLoader(r.notificationRuleNodes, opts...)
}

// notificationRuleTypeName is the GraphQL type name of a notification rule, the type name of
// its Relay id.
const notificationRuleTypeName = "NotificationRule"

func notificationRuleID(id uuid.UUID) entity.NotificationRuleID {
	return entity.NewID[entity.NotificationRuleKind](id)
}

func notificationRuleIDs(ids []uuid.UUID) []entity.NotificationRuleID {
	out := make([]entity.NotificationRuleID, len(ids))
	for i, id := range ids {
		out[i] = notificationRuleID(id)
	}
	return out
}

func notificationRuleNode(v notificationrule.Rule) *gen.NotificationRule {
	out := &gen.NotificationRule{
		ID:              compat.EncodeID(notificationRuleTypeName, v.ID),
		EntityID:        v.ID.UUID(),
		Name:            v.Name,
		Description:     v.Description,
		RuleType:        v.RuleType,
		ChannelID:       v.ChannelID.UUID(),
		MessageTemplate: v.MessageTemplate,
		Enabled:         v.Enabled,
		CreatedAt:       v.CreatedAt,
		UpdatedAt:       v.UpdatedAt,
	}
	if v.CreatedBy != nil {
		id := v.CreatedBy.UUID()
		out.CreatedBy = &id
	}
	return out
}

func notificationRulePage(res query.Result[notificationrule.Rule]) *gen.NotificationRulePage {
	out := &gen.NotificationRulePage{Items: make([]*gen.NotificationRule, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, notificationRuleNode(v))
	}
	return out
}

func notificationRulePayload(res query.Partial[entity.NotificationRuleID, notificationrule.Rule]) *gen.PartialBulkNotificationRulePayload {
	out := &gen.PartialBulkNotificationRulePayload{
		Successes: make([]*gen.NotificationRule, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, notificationRuleNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: notificationruleapi.FailureMessage(f.Err)})
	}
	return out
}

func notificationDeliveryPage(res query.Result[notificationrule.Delivery]) (*gen.NotificationDeliveryPage, error) {
	out := &gen.NotificationDeliveryPage{Items: make([]*gen.NotificationDelivery, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		status, err := deliveryStatus(d.Status)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, &gen.NotificationDelivery{
			RuleID:       d.RuleID.UUID(),
			HistoryID:    d.HistoryID,
			TargetType:   d.TargetType,
			TargetID:     d.TargetID,
			Status:       status,
			Attempts:     d.Attempts,
			ErrorMessage: d.ErrorMessage,
			CreatedAt:    d.CreatedAt,
			UpdatedAt:    d.UpdatedAt,
		})
	}
	return out, nil
}

// deliveryStatus returns an error for a status the schema does not have, as the REST handler does.
func deliveryStatus(s notificationrule.DeliveryStatus) (gen.NotificationDeliveryStatus, error) {
	switch s {
	case notificationrule.DeliverySucceeded:
		return gen.NotificationDeliveryStatusSucceeded, nil
	case notificationrule.DeliveryFailed:
		return gen.NotificationDeliveryStatusFailed, nil
	case notificationrule.DeliveryPending:
		return gen.NotificationDeliveryStatusPending, nil
	}
	return "", fmt.Errorf("unknown notification delivery status %q", s)
}

func notificationRuleUpdateInput(in gen.UpdateNotificationRuleInput) notificationrule.UpdateInput {
	out := notificationrule.UpdateInput{Name: in.Name, MessageTemplate: in.MessageTemplate, Enabled: in.Enabled}
	if v, ok := in.Description.ValueOK(); ok {
		out.Description = nullable(v)
	}
	return out
}

func notificationRuleOrders(keys []*gen.NotificationRuleOrderBy) []query.Order[notificationrule.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[notificationrule.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field notificationrule.OrderField
			dir   *gen.OrderDirection
		}{
			{notificationrule.OrderCreatedAt, k.CreatedAt}, {notificationrule.OrderUpdatedAt, k.UpdatedAt},
			{notificationrule.OrderName, k.Name},
		} {
			if e.dir != nil {
				out = append(out, query.Order[notificationrule.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// notificationRuleFilter converts the filter of the rules of a channel.
func notificationRuleFilter(f gen.NotificationRuleFilter) notificationrule.Filter {
	return notificationrule.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), RuleType: stringFilter(f.RuleType),
		ChannelID: uuidFilter(f.ChannelID), Enabled: f.Enabled,
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
}

func adminNotificationRuleFilter(f gen.AdminNotificationRuleFilter) (notificationrule.Filter, error) {
	out := notificationrule.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), RuleType: stringFilter(f.RuleType),
		ChannelID: uuidFilter(f.ChannelID), Enabled: f.Enabled,
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt), Labels: entityLabelRelationFilter(f.Labels),
	}
	if c := f.Channel; c != nil {
		rel, err := deploymentRelation(c.Some, c.Every, c.None, c.Exists, notificationRuleChannelFilter)
		if err != nil {
			return out, err
		}
		out.Channel = rel
	}
	for _, m := range []struct {
		dst *[]notificationrule.Filter
		src []*gen.AdminNotificationRuleFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]notificationrule.Filter, len(m.src))
		for i, n := range m.src {
			c, err := adminNotificationRuleFilter(*n)
			if err != nil {
				return out, err
			}
			list[i] = c
		}
		*m.dst = list
	}
	return out, nil
}

// notificationRuleSearchInput converts the arguments of the search of the rules.
func notificationRuleSearchInput(ctx context.Context, filter *gen.AdminNotificationRuleFilter, orderBy []*gen.NotificationRuleOrderBy, limit, offset *int) (notificationrule.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return notificationrule.SearchInput{}, err
	}
	in := notificationrule.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		if in.Filter, err = adminNotificationRuleFilter(*filter); err != nil {
			return in, err
		}
	}
	if orderBy != nil {
		in.Order = notificationRuleOrders(orderBy)
	}
	return in, nil
}

// notificationRuleNodes is the batch function of the NotificationRule loader: it reads the
// rules of keys in one bulk get and answers one node per key, in the order of keys. A rule that
// is missing or unreadable is a nil node and no error.
func (r *Resolver) notificationRuleNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.NotificationRuleID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, notificationRuleID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.NotificationRules.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.NotificationRule, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = notificationRuleNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// notificationRuleChannelFilter converts the filter of the channel of a rule.
func notificationRuleChannelFilter(f gen.NotificationChannelFilter) (notificationrule.ChannelFilter, error) {
	return notificationrule.ChannelFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Type: stringFilter(f.Type), Enabled: f.Enabled,
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}, nil
}
