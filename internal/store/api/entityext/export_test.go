package entityextstore

import "github.com/lablup/backend.ai/internal/domain/entityext"

// AuditDetail is the audit detail of a request for the tests.
func AuditDetail(kind entityext.Kind, name entityext.Name) string {
	return switchWrite{kind: kind, name: name}.AuditDetail()
}
