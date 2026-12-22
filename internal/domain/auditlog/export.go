package auditlog

import (
	"fmt"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ExportOperation is the CSV export of the records of a search. The gate is that of the search the
// export reads: the audit entry of a successful export names this operation.
func ExportOperation() rbac.Operation {
	return rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "export_audit_logs", CodeOperation: errcode.Search,
	}
}

// ExportField is a column of the audit log export. The value is the name of the column in the
// header. The client address and the scopes of a record are not exported.
type ExportField string

// The export fields.
const (
	ExportID            ExportField = "id"
	ExportActionID      ExportField = "action_id"
	ExportActionKind    ExportField = "action_kind"
	ExportActionName    ExportField = "action_name"
	ExportOperationType ExportField = "operation"
	ExportEntityType    ExportField = "entity_type"
	ExportEntityID      ExportField = "entity_id"
	ExportStatus        ExportField = "status"
	ExportDescription   ExportField = "description"
	ExportTriggeredBy   ExportField = "triggered_by"
	ExportActedAs       ExportField = "acted_as"
	ExportRequestID     ExportField = "request_id"
	ExportDurationMs    ExportField = "duration_ms"
	ExportCreatedAt     ExportField = "created_at"
)

// durationDigits is the number of decimals of the duration in milliseconds.
const durationDigits = 3

// ParseExportField returns the export field of a request value.
func ParseExportField(s string) (ExportField, error) {
	f := ExportField(s)
	switch f {
	case ExportID, ExportActionID, ExportActionKind, ExportActionName, ExportOperationType, ExportEntityType,
		ExportEntityID, ExportStatus, ExportDescription, ExportTriggeredBy, ExportActedAs, ExportRequestID,
		ExportDurationMs, ExportCreatedAt:
		return f, nil
	}
	return "", fmt.Errorf("unknown export field %q", s)
}

// Cell is the cell of a record in the column of f.
func (f ExportField) Cell(r Record) string {
	switch f {
	case ExportID:
		return export.UUID(r.ID.UUID())
	case ExportActionID:
		return export.UUID(r.ActionID)
	case ExportActionKind:
		if r.ActionKind == nil {
			return ""
		}
		return export.Text(string(*r.ActionKind))
	case ExportActionName:
		return export.Text(r.ActionName)
	case ExportOperationType:
		return export.Text(string(r.Operation))
	case ExportEntityType:
		return export.OptText(r.EntityType)
	case ExportEntityID:
		return export.OptUUID(r.EntityID)
	case ExportStatus:
		return export.Text(string(r.Status))
	case ExportDescription:
		return export.Text(r.Description)
	case ExportTriggeredBy:
		return export.OptUUID(r.TriggeredBy)
	case ExportActedAs:
		return export.OptUUID(r.ActedAs)
	case ExportRequestID:
		return export.OptText(r.RequestID)
	case ExportDurationMs:
		if r.Duration == nil {
			return ""
		}
		return strconv.FormatFloat(r.Duration.Seconds()*1000, 'f', durationDigits, 64)
	case ExportCreatedAt:
		return export.Time(r.CreatedAt)
	}
	return ""
}

// ExportFields are the columns of an export in the order of the header.
type ExportFields = export.Fields[Record, ExportField]

// ExportInput is the input of an export: the filter of the search it reads, the columns and the
// limit. The order is that of the search: created_at descending, then id descending.
type ExportInput struct {
	Filter Filter
	// Fields are the columns in the order of the header. At least one, none twice.
	Fields ExportFields
	// Limit cuts the output to that many rows; zero means no limit.
	Limit int
}

// Search is the search the export reads.
func (in ExportInput) Search() SearchInput { return SearchInput{Filter: in.Filter} }

// Request is what the audit entry of the export names.
func (in ExportInput) Request() export.Request {
	return export.Request{Fields: in.Fields.Header(), Limit: in.Limit, Filter: export.Conditions(in.Filter)}
}

// Validate checks the columns and the limit.
func (in ExportInput) Validate() error {
	if err := in.Fields.Check(); err != nil {
		return invalidExport(err.Error())
	}
	if in.Limit < 0 {
		return invalidExport("the export limit must not be negative")
	}
	return nil
}

func invalidExport(msg string) error {
	return errcode.NewEntity(Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
