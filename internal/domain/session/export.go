package session

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ExportOperation is the CSV export of the rows of a session search. The gate is that of the
// search the export reads: the audit entry of a successful export names this operation.
func ExportOperation() rbac.Operation {
	return operation(rbac.PermissionRead, "export_sessions", errcode.Search)
}

// ExportField is a column of the session export. The value is the name of the column in the header.
type ExportField string

// The export fields.
const (
	ExportID              ExportField = "id"
	ExportName            ExportField = "name"
	ExportSessionType     ExportField = "session_type"
	ExportState           ExportField = "state"
	ExportDesiredState    ExportField = "desired_state"
	ExportResult          ExportField = "result"
	ExportTier            ExportField = "tier"
	ExportPriority        ExportField = "priority"
	ExportIsPreemptible   ExportField = "is_preemptible"
	ExportClusterMode     ExportField = "cluster_mode"
	ExportClusterSize     ExportField = "cluster_size"
	ExportTag             ExportField = "tag"
	ExportProjectID       ExportField = "project_id"
	ExportUserID          ExportField = "user_id"
	ExportResourceGroupID ExportField = "resource_group_id"
	ExportSessionGroupID  ExportField = "session_group_id"
	ExportCreatedAt       ExportField = "created_at"
	ExportStartedAt       ExportField = "started_at"
	ExportTerminatedAt    ExportField = "terminated_at"
	ExportUpdatedAt       ExportField = "updated_at"
)

// ParseExportField returns the export field of a request value.
func ParseExportField(s string) (ExportField, error) {
	f := ExportField(s)
	switch f {
	case ExportID, ExportName, ExportSessionType, ExportState, ExportDesiredState, ExportResult, ExportTier,
		ExportPriority, ExportIsPreemptible, ExportClusterMode, ExportClusterSize, ExportTag, ExportProjectID,
		ExportUserID, ExportResourceGroupID, ExportSessionGroupID, ExportCreatedAt, ExportStartedAt,
		ExportTerminatedAt, ExportUpdatedAt:
		return f, nil
	}
	return "", fmt.Errorf("unknown export field %q", s)
}

// Cell is the cell of a session in the column of f.
func (f ExportField) Cell(s Session) string {
	switch f {
	case ExportID:
		return export.UUID(s.ID.UUID())
	case ExportName:
		return export.Text(s.Name)
	case ExportSessionType:
		return export.Text(string(s.Kind))
	case ExportState:
		return export.Text(string(s.State))
	case ExportDesiredState:
		return export.Text(string(s.DesiredState))
	case ExportResult:
		return export.Text(string(s.Result))
	case ExportTier:
		return export.Int(s.Tier)
	case ExportPriority:
		return export.Int(s.Priority)
	case ExportIsPreemptible:
		return export.Bool(s.IsPreemptible)
	case ExportClusterMode:
		return export.Text(string(s.ClusterMode))
	case ExportClusterSize:
		return export.Int(s.ClusterSize)
	case ExportTag:
		return export.OptText(s.Tag)
	case ExportProjectID:
		return export.UUID(s.ProjectID.UUID())
	case ExportUserID:
		if s.UserID == nil {
			return ""
		}
		return export.UUID(s.UserID.UUID())
	case ExportResourceGroupID:
		return export.UUID(s.ResourceGroupID.UUID())
	case ExportSessionGroupID:
		if s.SessionGroupID == nil {
			return ""
		}
		return export.UUID(s.SessionGroupID.UUID())
	case ExportCreatedAt:
		return export.Time(s.CreatedAt)
	case ExportStartedAt:
		return export.OptTime(s.StartedAt)
	case ExportTerminatedAt:
		return export.OptTime(s.TerminatedAt)
	case ExportUpdatedAt:
		return export.Time(s.UpdatedAt)
	}
	return ""
}

// ExportFields are the columns of an export in the order of the header.
type ExportFields = export.Fields[Session, ExportField]

// ExportInput is the input of an export: the filter and the order of the search it reads, the
// columns and the limit.
type ExportInput struct {
	Filter Filter
	// Order is the order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	// Fields are the columns in the order of the header. At least one, none twice.
	Fields ExportFields
	// Limit cuts the output to that many rows; zero means no limit.
	Limit int
}

// Search is the search the export reads.
func (in ExportInput) Search() SearchInput { return SearchInput{Filter: in.Filter, Order: in.Order} }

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
