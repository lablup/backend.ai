// Package entitylabel holds the types and the pure rules of the labels of every entity: the
// row of entity_labels as the layers see it, the input of the list of the labels under
// several owners and the operation the gate decides.
//
// A label is a field of the entity it is attached to, not an entity: whoever may read the
// owner may read its label. The search of any entity filters by its labels with
// query.EntityLabelRelationFilter. It does not open a transaction or run SQL. It imports
// internal/domain/{entity,query,errcode,rbac} only.
package entitylabel
