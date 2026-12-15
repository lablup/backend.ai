package entitylabel

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Label is a row of entity_labels. The owner is named by its type and id.
type Label struct {
	ID        entity.EntityLabelID
	Owner     entity.RuntimeID
	Key       string
	Value     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Owner is the entity a list of labels is read under.
type Owner struct{ id entity.RuntimeID }

// OwnerOf returns the owner with the entity id id.
func OwnerOf(id entity.RuntimeID) Owner { return Owner{id: id} }

// Runtime returns the owner as an entity id.
func (o Owner) Runtime() entity.RuntimeID { return o.id }

// UUID returns the id of the owner.
func (o Owner) UUID() uuid.UUID { return o.id.UUID }

// OrderField is a field the list of labels sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderKey
	OrderValue
)

// ListInput is the input of the list of the labels under several owners, which are all of one
// entity type (a list that mixes types is invalid input). Each owner has its own page:
// Filter, Order, Page and Skip apply to each of them.
type ListInput struct {
	Owners []entity.RuntimeID
	Filter query.EntityLabelFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// List is the page of the labels under one owner.
type List struct {
	Owner entity.RuntimeID
	Page  query.Result[Label]
}

// ListOperation is the list of the labels under several owners of the entity type typ. The
// permission is the READ of each owner.
func ListOperation(typ entity.Type) rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: typ, Permission: rbac.PermissionRead, ActionName: "list_entity_labels", CodeOperation: errcode.Search,
	}}
}
