package notificationchannelstore

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/notificationchannel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Switcher is the store of the enabled states of the entity extensions
// (internal/store/api/entityext).
type Switcher interface {
	// ListsAll tells whether the acting user sees every entity extension, the disabled ones too.
	ListsAll(ctx context.Context) (bool, error)
	Enable(ctx context.Context, kind entityext.Kind, name entityext.Name) (entityext.State, error)
	Disable(ctx context.Context, kind entityext.Kind, name entityext.Name) (entityext.State, error)
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
	// Registry holds the entity extensions of the channel types.
	Registry *notificationchannel.Registry
	// Secrets encrypts the secret column.
	Secrets *secret.Pool
	// Switcher is the store of the enabled states of the entity extensions.
	Switcher Switcher
}

// Store runs the operations of the notification channel. Build it with New.
type Store struct {
	std      standard.Env
	rows     channelRows
	graph    *graph.Writer
	global   entity.RuntimeID
	registry *notificationchannel.Registry
	secret   *secretcol.Column
	switcher Switcher
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[notificationchannel.Channel]
	orders   search.OrderMap[notificationchannel.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("notification channel store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("notification channel store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("notification channel store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("notification channel store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("notification channel store: Positions is required")
	case d.Registry == nil:
		return nil, errors.New("notification channel store: Registry is required")
	case d.Switcher == nil:
		return nil, errors.New("notification channel store: Switcher is required")
	}
	col, err := secretcol.New(d.Secrets, schema.NotificationChannelsSecret)
	if err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.NotificationChannels,
		Entity:    notificationchannel.Type(),
		ID:        schema.NotificationChannelsID,
		CreatedAt: schema.NotificationChannelsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		registry: d.Registry,
		secret:   col,
		switcher: d.Switcher,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, channelScanner{}),
		// The channels have no index on name or updated_at: the table is small.
		orders: search.OrderMap[notificationchannel.OrderField]{
			notificationchannel.OrderCreatedAt: search.Col(schema.NotificationChannelsCreatedAt),
			notificationchannel.OrderUpdatedAt: search.Col(schema.NotificationChannelsUpdatedAt),
			notificationchannel.OrderName:      search.Col(schema.NotificationChannelsName),
		},
	}
	s.rows = channelRows{s: s}
	return s, nil
}

// channelColumns are the columns channelScanner reads, in order. The secret is not one of them.
func channelColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.NotificationChannelsID, schema.NotificationChannelsName, schema.NotificationChannelsDescription,
		schema.NotificationChannelsType, schema.NotificationChannelsSettings, schema.NotificationChannelsEnabled,
		schema.NotificationChannelsCreatedBy, schema.NotificationChannelsCreatedAt, schema.NotificationChannelsUpdatedAt,
	}
}

// channelScanner reads a row of notification_channels. The secret fields are set by Fill.
type channelScanner struct{}

func (channelScanner) Scan(r search.Row) (notificationchannel.Channel, error) {
	var v notificationchannel.Channel
	var settings []byte
	if err := r.Scan(&v.ID, &v.Name, &v.Description, &v.Type, &settings, &v.Enabled, &v.CreatedBy, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return notificationchannel.Channel{}, err
	}
	s, err := entityext.NewSettings(settings)
	if err != nil {
		return notificationchannel.Channel{}, err
	}
	v.Settings = s
	v.SecretFields = []string{}
	return v, nil
}

// toChannel converts a row of a query. The secret fields are set by the caller.
func toChannel(r sqlgen.NotificationChannel) notificationchannel.Channel {
	var desc *string
	if r.Description.Valid {
		desc = &r.Description.String
	}
	return notificationchannel.Channel{
		ID:           r.ID,
		Name:         r.Name,
		Description:  desc,
		Type:         r.Type,
		Settings:     r.Settings,
		SecretFields: []string{},
		Enabled:      r.Enabled,
		CreatedBy:    r.CreatedBy,
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}
}
