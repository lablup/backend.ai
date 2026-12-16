// Package audit defines the Recorder that records an operation, whether it succeeded,
// was refused or failed, in the transaction of the operation, and the Store that writes
// the records. A record stores the client address as the client IP masking policy of the audit
// logs, else the default one, makes of it; the search of internal/store/api/auditlog masks again
// when it reads. It imports internal/store/common/db and internal/domain.
package audit
