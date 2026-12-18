// Package authproviderstore is the store of the login method instance (BEP-1101) that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/authprovider and writes, and the audit record of a write commits with it.
// The instance is a global entity: every operation needs the global bit. What the store cannot
// do with the database alone is in internal/service/authprovider: the connection test (Tester,
// which takes TestTarget) and the form of a kind (Addresser, which the store takes as the domain
// interface authprovider.Addresser).
//
//   - Create is a row.Create spec: the row, its group projects, the permission graph node and
//     the global scope that owns and governs the instance. The settings and the secret are
//     checked against the entity extension of the kind, and the secret is encrypted with
//     internal/store/common/secretcol.
//   - Get, BulkGet, Update, PartialBulkUpdate, Purge, PartialBulkPurge and GlobalSearch are one
//     line each that calls internal/store/api/standard with instanceRows. A purge of the
//     built-in password instance, or of an instance that external accounts are linked to, is a
//     conflict.
//   - An Update that sends group_projects replaces the whole list in the same transaction.
//   - A read gives the names of the secret fields that have a value and never the secret, and
//     the addresses the instance registers at the IdP.
//   - TestTarget decides the connection test and returns the configuration with the secret
//     decrypted; the caller connects after the transaction commits.
//   - Types, EnableType and DisableType list and switch the entity extensions.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package authproviderstore
