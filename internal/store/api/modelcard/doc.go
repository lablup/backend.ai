// Package modelcardstore is the store of the model card entity that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline. There is
// no service layer.
//
//   - Create is a row.Create spec: the row, its resource requirements, and the permission
//     graph node owned and governed by the project and the acting user. The gate is the CREATE
//     of model cards in the scope of the project and the READ of the virtual folder. The
//     project is a model-store project and the folder is a ready model folder of it.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with cardRows. Reading fills the requirements.
//   - ScopedSearch reads the cards of domains, projects and users after the READ decision in
//     each scope. A domain stands for its projects.
//   - ListUnder reads the cards of one parent, the list field under a parent, with pipeline.ReadUnder.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//   - Purge and PartialBulkPurge delete the row in the request; the requirements go with it.
package modelcardstore
