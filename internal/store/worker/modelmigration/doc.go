// Package workermodelmigration is the store of the job that migrates the model deployments
// (`worker/modelmigration`, BEP-1104). The migration itself is in `store/common/modelmigration`,
// which the API server runs too.
//
// Unmigrated lists the deployments to migrate in the order of their ids, and Migrate migrates one
// in a transaction of its own. Workers that run at the same time migrate a deployment once: the
// migration locks the deployment. It imports internal/domain and internal/store/common.
package workermodelmigration
