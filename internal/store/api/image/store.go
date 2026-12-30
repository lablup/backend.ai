package imagestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/image/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool, which every write uses, and the standby pool a read
	// declared ReadStandby may use.
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	History   *history.Writer
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the image entity and its aliases. Build it with New.
type Store struct {
	std           standard.Env
	gate          *rbacstore.Gate
	rows          imageRows
	q             *sqlgen.Queries
	spec          *search.Spec
	searcher      *search.Searcher[image.Image]
	aliasSearcher *search.Searcher[image.Alias]
	orders        search.OrderMap[image.OrderField]

	sessionSpec     *search.Spec
	sessionSearcher *search.Searcher[session.Session]
	sessionOrders   search.OrderMap[session.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("image store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("image store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("image store: Audit is required")
	case d.History == nil:
		return nil, errors.New("image store: History is required")
	case d.Positions == nil:
		return nil, errors.New("image store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("image store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Images,
		Entity:    image.EntityType(),
		ID:        schema.ImagesID,
		CreatedAt: schema.ImagesCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.ContainerRegistryNamespaceKind{}.Type(): schema.ImagesNamespaceID},
	})
	if err != nil {
		return nil, err
	}
	aliasSpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.ImageAliases,
		Entity: image.EntityType(),
		Key:    []schema.AnyCol{schema.ImageAliasesID},
	})
	if err != nil {
		return nil, err
	}
	sessionSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Sessions,
		Entity:    session.Type(),
		ID:        schema.SessionsID,
		CreatedAt: schema.SessionsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		sessionSpec:     sessionSpec,
		sessionSearcher: search.New(sessionSpec, sessionScanner{}),
		sessionOrders:   sessionOrderMap(),
		std:             standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		gate:            d.Gate,
		q:               sqlgen.New(),
		spec:            spec,
		searcher:        search.New(spec, imageScanner{}),
		aliasSearcher:   search.New(aliasSpec, aliasScanner{}),
		orders: search.OrderMap[image.OrderField]{
			image.OrderCreatedAt:    search.Col(schema.ImagesCreatedAt),
			image.OrderUpdatedAt:    search.Col(schema.ImagesUpdatedAt),
			image.OrderName:         search.Col(schema.ImagesName),
			image.OrderImage:        search.Col(schema.ImagesImage),
			image.OrderRegistryHost: search.Col(schema.ImagesRegistry),
			image.OrderArchitecture: search.Col(schema.ImagesArchitecture),
			image.OrderLastUsedAt:   search.Col(schema.ImagesLastUsedAt),
		},
	}
	s.rows = imageRows{s: s}
	return s, nil
}

// toImage converts the row of GetImage. The resource limits come from fillLimits.
func toImage(r sqlgen.GetImageRow) (image.Image, error) {
	img := image.Image{
		ID:           r.ID,
		Name:         r.Name,
		RegistryHost: r.Registry,
		Image:        r.Image,
		Architecture: r.Architecture,
		SizeBytes:    r.SizeBytes,
		IsLocal:      r.IsLocal,
		Customized:   r.Customized,
		Entrypoint:   r.Entrypoint,
		Cmd:          r.Cmd,
		CreatorID:    r.CreatorID,
		NamespaceID:  r.NamespaceID,
		DesiredState: lifecycle.DesiredState(r.DesiredState.String),
		LastUsedAt:   r.LastUsedAt.Time,
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}
	if r.Project.Valid {
		img.Project = &r.Project.String
	}
	if r.Tag.Valid {
		img.Tag = &r.Tag.String
	}
	var accelerators *string
	if r.Accelerators.Valid {
		accelerators = &r.Accelerators.String
	}
	return finish(img, scanned{
		typ: r.Type, state: r.State, digest: r.ConfigDigest, accelerators: accelerators,
		labels: r.Labels, overrides: r.LabelOverrides,
	})
}

// scanned is the part of an image row that needs a conversion: the text columns and the
// JSON columns.
type scanned struct {
	typ, state, digest string
	accelerators       *string
	labels, overrides  []byte
}

func finish(img image.Image, s scanned) (image.Image, error) {
	var err error
	if img.Labels, err = parseLabels(s.labels); err != nil {
		return image.Image{}, err
	}
	if img.LabelOverrides, err = parseOverrides(s.overrides); err != nil {
		return image.Image{}, err
	}
	img.ConfigDigest = strings.TrimRight(s.digest, " ")
	img.Type = image.Type(strings.ToLower(s.typ))
	img.State = lifecycle.State(s.state)
	img.Accelerators = []string{}
	if s.accelerators != nil {
		img.Accelerators = image.ParseAccelerators(*s.accelerators)
	}
	img.ResourceLimits = []image.ResourceLimit{}
	return img, nil
}

// parseLabels reads the stored labels, a JSON object of strings, in the order of the keys.
func parseLabels(raw []byte) ([]image.Label, error) {
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errcode.NewEntity(image.EntityType(), errcode.Read, errcode.Internal).Wrap(fmt.Errorf("decode the labels of an image: %w", err))
	}
	out := make([]image.Label, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, image.Label{Key: k, Value: m[k]})
	}
	return out, nil
}

// parseOverrides reads the stored label overrides, a JSON object of strings and nulls, in the
// order of the keys.
func parseOverrides(raw []byte) ([]image.LabelOverride, error) {
	var m map[string]*string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errcode.NewEntity(image.EntityType(), errcode.Read, errcode.Internal).Wrap(fmt.Errorf("decode the label overrides of an image: %w", err))
	}
	out := make([]image.LabelOverride, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, image.LabelOverride{Key: k, Value: m[k]})
	}
	return out, nil
}

// fillLimits reads the resource limits of the images of the lists in one statement.
func (s *Store) fillLimits(ctx context.Context, tx pgx.Tx, lists ...[]image.Image) error {
	var ids []uuid.UUID
	for _, list := range lists {
		for _, img := range list {
			ids = append(ids, img.ID.UUID())
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.ListImageLimits(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, image.EntityType(), errcode.Read)
	}
	limits := make(map[entity.ImageID][]image.ResourceLimit, len(ids))
	for _, r := range rows {
		l := image.ResourceLimit{SlotName: r.SlotName}
		if r.Min != "" {
			l.Min = &r.Min
		}
		if r.Max != "" {
			l.Max = &r.Max
		}
		limits[r.ImageID] = append(limits[r.ImageID], l)
	}
	for _, list := range lists {
		for i := range list {
			if l, ok := limits[list[i].ID]; ok {
				list[i].ResourceLimits = l
			}
		}
	}
	return nil
}

// get reads one image with its resource limits; an image that does not exist is NotFound
// with op.
func (s *Store) get(ctx context.Context, tx pgx.Tx, id entity.ImageID, op errcode.Operation) (image.Image, error) {
	r, err := s.q.GetImage(ctx, tx, id)
	if err != nil {
		return image.Image{}, db.TranslateError(err, image.EntityType(), op)
	}
	img, err := toImage(r)
	if err != nil {
		return image.Image{}, err
	}
	list := []image.Image{img}
	if err := s.fillLimits(ctx, tx, list); err != nil {
		return image.Image{}, err
	}
	return list[0], nil
}

// getMany reads the images of ids that exist, with their resource limits, in one statement
// for each table. An image whose row does not convert is left out.
func (s *Store) getMany(ctx context.Context, tx pgx.Tx, ids []entity.ImageID, op errcode.Operation) (map[entity.ImageID]image.Image, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListImagesByID(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, image.EntityType(), op)
	}
	list := make([]image.Image, 0, len(rows))
	for _, r := range rows {
		// The single read of an image that is left out answers its error, so one bad row
		// does not fail the others.
		if img, err := toImage(sqlgen.GetImageRow(r)); err == nil {
			list = append(list, img)
		}
	}
	if err := s.fillLimits(ctx, tx, list); err != nil {
		return nil, err
	}
	out := make(map[entity.ImageID]image.Image, len(list))
	for _, img := range list {
		out[img.ID] = img
	}
	return out, nil
}

// searchColumns are the columns imageScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ImagesID, schema.ImagesName, schema.ImagesRegistry, schema.ImagesProject, schema.ImagesImage,
		schema.ImagesTag, schema.ImagesArchitecture, schema.ImagesConfigDigest, schema.ImagesSizeBytes,
		schema.ImagesIsLocal, schema.ImagesType, schema.ImagesAccelerators, schema.ImagesLabels,
		schema.ImagesLabelOverrides, schema.ImagesCustomized, schema.ImagesCreatorID, schema.ImagesNamespaceID,
		schema.ImagesDesiredState, schema.ImagesState, schema.ImagesLastUsedAt, schema.ImagesCreatedAt,
		schema.ImagesUpdatedAt, schema.ImagesEntrypoint, schema.ImagesCmd,
	}
}

// imageScanner reads a row of images.
type imageScanner struct{}

func (imageScanner) Scan(r search.Row) (image.Image, error) {
	var img image.Image
	var sc scanned
	var desired *string
	if err := r.Scan(&img.ID, &img.Name, &img.RegistryHost, &img.Project, &img.Image, &img.Tag,
		&img.Architecture, &sc.digest, &img.SizeBytes, &img.IsLocal, &sc.typ, &sc.accelerators, &sc.labels,
		&sc.overrides, &img.Customized, &img.CreatorID, &img.NamespaceID, &desired, &sc.state,
		&img.LastUsedAt, &img.CreatedAt, &img.UpdatedAt, &img.Entrypoint, &img.Cmd); err != nil {
		return image.Image{}, err
	}
	if desired != nil {
		img.DesiredState = lifecycle.DesiredState(*desired)
	}
	return finish(img, sc)
}

// aliasColumns are the columns aliasScanner reads, in order.
func aliasColumns() []schema.AnyCol {
	return []schema.AnyCol{schema.ImageAliasesID, schema.ImageAliasesImageID, schema.ImageAliasesAlias}
}

// aliasScanner reads a row of image_aliases.
type aliasScanner struct{}

func (aliasScanner) Scan(r search.Row) (image.Alias, error) {
	var a image.Alias
	var id uuid.UUID
	if err := r.Scan(&id, &a.ImageID, &a.Alias); err != nil {
		return image.Alias{}, err
	}
	a.ID = entity.NewFieldID[entity.ImageAliasKind](id)
	return a, nil
}
