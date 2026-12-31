// Package deploymentrevisionpresetstore is the store of the deployment revision preset entity
// that the API server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row, its slots, values and ingress frontends, and the
//     permission graph node created in the public scope. The gate is the global CREATE. The rank is the
//     largest rank of the runtime variant plus 100.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with presetRows. Reading fills the slots, the values and the ingress frontends.
//   - PublicSearch reads the whole table after the READ decision on the public scope.
//   - AvailableSearch reads the presets whose slots meet the requirements of a model card, after
//     the READ decision on the public scope and on the model card.
//   - A group of an ingress frontend exists when it is written and has no foreign key, so that
//     a purge of the group is not refused; a create of a deployment refuses it. A frontend is a
//     target port and a group, no name and no port of the address.
//   - Purge and PartialBulkPurge delete the row in the request; the slots, the values and the
//     ingress frontends go with it.
package deploymentrevisionpresetstore
