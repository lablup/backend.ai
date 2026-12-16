package notificationrulestore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/notificationrule/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
}

// Store runs the operations of the notification rule. Build it with New.
type Store struct {
	std      standard.Env
	rows     ruleRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[notificationrule.Rule]
	orders   search.OrderMap[notificationrule.OrderField]

	deliverySpec     *search.Spec
	deliverySearcher *search.Searcher[notificationrule.Delivery]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("notification rule store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("notification rule store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("notification rule store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("notification rule store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("notification rule store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.NotificationRules,
		Entity:    notificationrule.Type(),
		ID:        schema.NotificationRulesID,
		CreatedAt: schema.NotificationRulesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	deliverySpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.NotificationDeliveries,
		Entity: notificationrule.Type(),
		Key:    []schema.AnyCol{schema.NotificationDeliveriesRuleID, schema.NotificationDeliveriesHistoryID},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, ruleScanner{}),
		// The rules have no index on name or updated_at: the table is small.
		orders: search.OrderMap[notificationrule.OrderField]{
			notificationrule.OrderCreatedAt: search.Col(schema.NotificationRulesCreatedAt),
			notificationrule.OrderUpdatedAt: search.Col(schema.NotificationRulesUpdatedAt),
			notificationrule.OrderName:      search.Col(schema.NotificationRulesName),
		},
		deliverySpec:     deliverySpec,
		deliverySearcher: search.New(deliverySpec, deliveryScanner{}),
	}
	s.rows = ruleRows{s: s}
	return s, nil
}

// ruleColumns are the columns ruleScanner reads, in order.
func ruleColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.NotificationRulesID, schema.NotificationRulesName, schema.NotificationRulesDescription,
		schema.NotificationRulesRuleType, schema.NotificationRulesChannelID, schema.NotificationRulesMessageTemplate,
		schema.NotificationRulesEnabled, schema.NotificationRulesCreatedBy, schema.NotificationRulesCreatedAt,
		schema.NotificationRulesUpdatedAt,
	}
}

// ruleScanner reads a row of notification_rules.
type ruleScanner struct{}

func (ruleScanner) Scan(r search.Row) (notificationrule.Rule, error) {
	var v notificationrule.Rule
	if err := r.Scan(&v.ID, &v.Name, &v.Description, &v.RuleType, &v.ChannelID, &v.MessageTemplate, &v.Enabled,
		&v.CreatedBy, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return notificationrule.Rule{}, err
	}
	return v, nil
}

// deliveryColumns are the columns deliveryScanner reads, in order.
func deliveryColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.NotificationDeliveriesRuleID, schema.NotificationDeliveriesHistoryID, schema.NotificationDeliveriesTargetType,
		schema.NotificationDeliveriesTargetID, schema.NotificationDeliveriesStatus, schema.NotificationDeliveriesAttempts,
		schema.NotificationDeliveriesErrorMessage, schema.NotificationDeliveriesCreatedAt, schema.NotificationDeliveriesUpdatedAt,
	}
}

// deliveryScanner reads a row of notification_deliveries.
type deliveryScanner struct{}

func (deliveryScanner) Scan(r search.Row) (notificationrule.Delivery, error) {
	var v notificationrule.Delivery
	var status string
	if err := r.Scan(&v.RuleID, &v.HistoryID, &v.TargetType, &v.TargetID, &status, &v.Attempts, &v.ErrorMessage,
		&v.CreatedAt, &v.UpdatedAt); err != nil {
		return notificationrule.Delivery{}, err
	}
	v.Status = notificationrule.DeliveryStatus(status)
	return v, nil
}

// toRule converts a row of a query.
func toRule(r sqlgen.NotificationRule) notificationrule.Rule {
	var desc *string
	if r.Description.Valid {
		desc = &r.Description.String
	}
	return notificationrule.Rule{
		ID:              r.ID,
		Name:            r.Name,
		Description:     desc,
		RuleType:        r.RuleType,
		ChannelID:       r.ChannelID,
		MessageTemplate: r.MessageTemplate,
		Enabled:         r.Enabled,
		CreatedBy:       r.CreatedBy,
		CreatedAt:       r.CreatedAt.Time,
		UpdatedAt:       r.UpdatedAt.Time,
	}
}
