// Package namespaceservice runs the quota of a container registry namespace: it asks the store
// for the decision, then calls the registry after the transaction ends. It is the service layer
// of the namespace quota, the one call to a system outside the database. It imports
// internal/domain and reaches the database only through the Store interface it defines.
//
//   - GetQuota decides the read with Store.QuotaTarget (no audit entry) and reads the quota.
//   - SetQuota and DeleteQuota decide the change with Store.ChangeQuota, which records it in
//     the audit log in its own transaction, then call the registry. A registry that fails after
//     the audit entry is QuotaFailed.
//   - The registry is a registryclient.QuotaClient (the client of internal/service/containerregistry
//     in the servers); nil is registryclient.Unconfigured, and registryclient.Fake is the one
//     the tests use. The target carries the login of the namespace, which the store reads.
package namespaceservice
