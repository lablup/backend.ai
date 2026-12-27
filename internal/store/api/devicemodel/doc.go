// Package devicemodelstore is the store of the device model entity that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline. The API
// only reads the device models.
//
//   - Get, BulkGet and GlobalSearch are one line each that calls internal/store/api/standard
//     with deviceModelRows.
//   - PublicSearch reads the whole table after the READ decision on the public scope.
//   - The names a driver reports (device_model_names) are not read.
//
// A new row of device_models (the node report of BAI-2820) has the graph node of its id, of the
// type device_model, with its self edges and the own and govern edges of the public scope, as a
// row.EntityCreator whose CreatedIn is the public scope makes them. A row without them is read
// by no one but a superadmin or a monitor.
package devicemodelstore
