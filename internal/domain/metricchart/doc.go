// Package metricchart holds the types and the pure rules of the metric chart (BEP-1097): the row
// of metric_charts as the layers see it, the checks of its inputs and the operations the gate
// decides.
//
// A metric chart is a field of the user who made it, not an entity: whoever may read the user
// may read its charts, and whoever may update the user may create, change and delete them. The
// target of a chart is a kind and an optional id that nothing refers to: the chart stays when the
// target goes, and the READ of the target is checked by the query of the metrics, not here. The
// query is checked for its syntax only, through the QueryChecker the caller passes
// (service/metricchart). It does not open a transaction or run SQL. It imports
// internal/domain/{entity,query,patch,errcode,rbac} only.
package metricchart
