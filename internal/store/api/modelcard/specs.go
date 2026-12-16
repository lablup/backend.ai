package modelcardstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/modelcard/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toCard(r sqlgen.GetModelCardRow) modelcard.ModelCard {
	return modelcard.ModelCard{
		ID: r.ID, Name: r.Name, ProjectID: r.ProjectID, VFolderID: r.VfolderID, CreatorID: r.CreatorID,
		Author: textPtr(r.Author), Title: textPtr(r.Title), ModelVersion: textPtr(r.ModelVersion),
		Description: textPtr(r.Description), Task: textPtr(r.Task), Category: textPtr(r.Category),
		Architecture: textPtr(r.Architecture), License: textPtr(r.License), Readme: textPtr(r.Readme),
		Framework: r.Framework, Label: r.Label, AccessLevel: modelcard.AccessLevel(r.AccessLevel),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func textSet(v patch.Value[string]) pgtype.Text {
	s, ok := v.Get()
	return pgtype.Text{String: s, Valid: ok}
}

func (s *Store) withRequirements(ctx context.Context, tx pgx.Tx, c modelcard.ModelCard) (modelcard.ModelCard, error) {
	items := []modelcard.ModelCard{c}
	if err := s.fill(ctx, tx, items); err != nil {
		return modelcard.ModelCard{}, err
	}
	return items[0], nil
}

// fill reads the requirements of the cards in one query and sets them in place.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, items []modelcard.ModelCard) error {
	ids := make([]uuid.UUID, len(items))
	at := make(map[entity.ModelCardID]int, len(items))
	for i, c := range items {
		ids[i] = c.ID.UUID()
		at[c.ID] = i
		items[i].Requirements = nil
	}
	rs, err := s.q.ListModelCardRequirements(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, modelcard.Type(), errcode.Read)
	}
	for _, r := range rs {
		i := at[r.ModelCardID]
		items[i].Requirements = append(items[i].Requirements, modelcard.Requirement{SlotName: r.SlotName, MinQuantity: r.MinQuantity})
	}
	return nil
}

// replaceRequirements replaces the requirements of a card with rs.
// requirementWrite is the replacement of the requirements of a card.
type requirementWrite struct {
	id entity.ModelCardID
	op errcode.Operation
	rs []modelcard.Requirement
}

func (s *Store) replaceRequirements(ctx context.Context, tx pgx.Tx, w requirementWrite) error {
	id, op, rs := w.id, w.op, w.rs
	wrap := func(err error) error { return db.TranslateError(err, modelcard.Type(), op) }
	if err := s.q.DeleteModelCardRequirements(ctx, tx, id); err != nil {
		return wrap(err)
	}
	if len(rs) == 0 {
		return nil
	}
	names := make([]string, len(rs))
	for i, r := range rs {
		names[i] = r.SlotName
	}
	types, err := s.q.ListResourceSlotTypes(ctx, tx, names)
	if err != nil {
		return wrap(err)
	}
	byName := make(map[string]uuid.UUID, len(types))
	for _, t := range types {
		byName[t.SlotName] = t.ID.UUID()
	}
	typeIDs := make([]uuid.UUID, len(rs))
	quantities := make([]pgtype.Numeric, len(rs))
	for i, r := range rs {
		tid, ok := byName[r.SlotName]
		if !ok {
			return errcode.NewEntity(modelcard.Type(), op, errcode.InvalidInput).WithMsg(fmt.Sprintf("%q is not a resource slot", r.SlotName))
		}
		typeIDs[i] = tid
		if err := quantities[i].Scan(r.MinQuantity); err != nil {
			return errcode.NewEntity(modelcard.Type(), op, errcode.InvalidInput).WithMsg("the least quantity of " + r.SlotName + " is not a decimal")
		}
	}
	if err := s.q.CreateModelCardRequirements(ctx, tx, sqlgen.CreateModelCardRequirementsParams{ModelCardID: id, SlotTypeIds: typeIDs, Quantities: quantities}); err != nil {
		return wrap(err)
	}
	return nil
}

// createSpec is the row.EntityCreator of a model card: the row, its requirements, and the node
// owned and governed by the project and the acting user.
type createSpec struct {
	s     *Store
	in    modelcard.CreateInput
	actor *entity.UserID
}

func newCreateSpec(ctx context.Context, s *Store, in modelcard.CreateInput) createSpec {
	c := createSpec{s: s, in: in}
	if u, ok := requestctx.ActingUser(ctx); ok {
		id := u.ID
		c.actor = &id
	}
	return c
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (modelcard.ModelCard, error) {
	in := c.in
	p := sqlgen.CreateModelCardParams{
		Name: in.Name, ProjectID: in.ProjectID, VfolderID: in.VFolderID, CreatorID: c.actor,
		Author: text(in.Author), Title: text(in.Title), ModelVersion: text(in.ModelVersion), Description: text(in.Description),
		Task: text(in.Task), Category: text(in.Category), Architecture: text(in.Architecture), License: text(in.License),
		Readme: text(in.Readme), Framework: in.Framework, Label: in.Label,
	}
	if in.AccessLevel != nil {
		p.AccessLevel = pgtype.Text{String: string(*in.AccessLevel), Valid: true}
	}
	created, err := c.s.q.CreateModelCard(ctx, tx, p)
	if err != nil {
		return modelcard.ModelCard{}, db.TranslateError(err, modelcard.Type(), errcode.Create)
	}
	out := toCard(sqlgen.GetModelCardRow(created))
	if err := c.s.replaceRequirements(ctx, tx, requirementWrite{id: out.ID, op: errcode.Create, rs: in.Requirements}); err != nil {
		return modelcard.ModelCard{}, err
	}
	return c.s.withRequirements(ctx, tx, out)
}

func (createSpec) Target(v modelcard.ModelCard) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(modelcard.ModelCard) []entity.RuntimeID {
	scopes := []entity.RuntimeID{c.in.ProjectID.Runtime()}
	if c.actor != nil {
		scopes = append(scopes, c.actor.Runtime())
	}
	return scopes
}

func (c createSpec) Preconditions() []row.Precondition {
	return []row.Precondition{
		modelStoreProject{q: c.s.q, project: c.in.ProjectID},
		modelFolder{q: c.s.q, project: c.in.ProjectID, folder: c.in.VFolderID, op: errcode.Create},
	}
}

// modelStoreProject refuses a create in a project that is not a model-store project.
type modelStoreProject struct {
	q       *sqlgen.Queries
	project entity.ProjectID
}

func (p modelStoreProject) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	ok, err := p.q.ProjectIsModelStore(ctx, tx, p.project)
	if err != nil {
		return false, db.TranslateError(err, modelcard.Type(), errcode.Create)
	}
	return !ok, nil
}

func (modelStoreProject) Err() error { return modelcard.NotAModelStore() }

// modelFolder refuses a virtual folder that is not a ready model folder of the project.
type modelFolder struct {
	q       *sqlgen.Queries
	project entity.ProjectID
	folder  entity.VFolderID
	op      errcode.Operation
}

func (f modelFolder) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	ok, err := f.q.VFolderIsModelFolderOfProject(ctx, tx, sqlgen.VFolderIsModelFolderOfProjectParams{ID: f.folder, ProjectID: f.project})
	if err != nil {
		return false, db.TranslateError(err, modelcard.Type(), f.op)
	}
	return !ok, nil
}

func (f modelFolder) Err() error { return modelcard.NotAModelFolder(f.op) }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	s  *Store
	id entity.ModelCardID
	in modelcard.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[modelcard.ModelCard], error) {
	op := errcode.Update
	var none row.Updated[modelcard.ModelCard]
	cur, found, err := db.Optional(u.s.q.LockModelCard(ctx, tx, u.id))
	if err != nil {
		return none, db.TranslateError(err, modelcard.Type(), op)
	}
	if !found {
		return none, nil
	}
	if u.in.VFolderID != nil {
		folder := modelFolder{q: u.s.q, project: cur.ProjectID, folder: *u.in.VFolderID, op: op}
		if bad, err := folder.Violated(ctx, tx); err != nil {
			return none, err
		} else if bad {
			return none, folder.Err()
		}
	}
	r, found, err := db.Optional(u.s.q.UpdateModelCard(ctx, tx, u.params()))
	if err != nil {
		return none, db.TranslateError(err, modelcard.Type(), op)
	}
	if !found {
		return none, nil
	}
	if u.in.Requirements != nil {
		if err := u.s.replaceRequirements(ctx, tx, requirementWrite{id: u.id, op: op, rs: u.in.Requirements}); err != nil {
			return none, err
		}
	}
	out, err := u.s.withRequirements(ctx, tx, toCard(sqlgen.GetModelCardRow(r)))
	if err != nil {
		return none, err
	}
	return row.Updated[modelcard.ModelCard]{Value: out, Change: row.Changed}, nil
}

func (u updateSpec) params() sqlgen.UpdateModelCardParams {
	in := u.in
	p := sqlgen.UpdateModelCardParams{
		ID: u.id, Name: text(in.Name), Framework: in.Framework, Label: in.Label,
		ClearAuthor: in.Author.IsNull(), Author: textSet(in.Author),
		ClearTitle: in.Title.IsNull(), Title: textSet(in.Title),
		ClearModelVersion: in.ModelVersion.IsNull(), ModelVersion: textSet(in.ModelVersion),
		ClearDescription: in.Description.IsNull(), Description: textSet(in.Description),
		ClearTask: in.Task.IsNull(), Task: textSet(in.Task),
		ClearCategory: in.Category.IsNull(), Category: textSet(in.Category),
		ClearArchitecture: in.Architecture.IsNull(), Architecture: textSet(in.Architecture),
		ClearLicense: in.License.IsNull(), License: textSet(in.License),
		ClearReadme: in.Readme.IsNull(), Readme: textSet(in.Readme),
	}
	if in.VFolderID != nil {
		p.VfolderID = uuid.NullUUID{UUID: in.VFolderID.UUID(), Valid: true}
	}
	if in.AccessLevel != nil {
		p.AccessLevel = pgtype.Text{String: string(*in.AccessLevel), Valid: true}
	}
	return p
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a model card. The requirements go with the row.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ModelCardID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteModelCard(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, modelcard.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
