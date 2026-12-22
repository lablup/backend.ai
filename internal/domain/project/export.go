package project

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ExportOperation is the CSV export of the rows of a project search. The gate is that of the
// search the export reads: the audit entry of a successful export names this operation.
func ExportOperation() rbac.Operation {
	return operation(rbac.PermissionRead, "export_projects", errcode.Search)
}

// ExportField is a column of the project export. The value is the name of the column in the header.
type ExportField string

// The export fields.
const (
	ExportID              ExportField = "id"
	ExportName            ExportField = "name"
	ExportDescription     ExportField = "description"
	ExportIntegrationName ExportField = "integration_name"
	ExportType            ExportField = "type"
	ExportDomainID        ExportField = "domain_id"
	ExportCreatorID       ExportField = "creator_id"
	ExportState           ExportField = "state"
	ExportDesiredState    ExportField = "desired_state"
	ExportCreatedAt       ExportField = "created_at"
	ExportUpdatedAt       ExportField = "updated_at"
)

// ParseExportField returns the export field of a request value.
func ParseExportField(s string) (ExportField, error) {
	f := ExportField(s)
	switch f {
	case ExportID, ExportName, ExportDescription, ExportIntegrationName, ExportType, ExportDomainID,
		ExportCreatorID, ExportState, ExportDesiredState, ExportCreatedAt, ExportUpdatedAt:
		return f, nil
	}
	return "", fmt.Errorf("unknown export field %q", s)
}

// Cell is the cell of a project in the column of f.
func (f ExportField) Cell(p Project) string {
	switch f {
	case ExportID:
		return export.UUID(p.ID.UUID())
	case ExportName:
		return export.Text(p.Name)
	case ExportDescription:
		return export.OptText(p.Description)
	case ExportIntegrationName:
		return export.OptText(p.IntegrationName)
	case ExportType:
		return export.Text(string(p.Type))
	case ExportDomainID:
		return export.UUID(p.DomainID.UUID())
	case ExportCreatorID:
		if p.CreatorID == nil {
			return ""
		}
		return export.UUID(p.CreatorID.UUID())
	case ExportState:
		return export.Text(string(p.State))
	case ExportDesiredState:
		return export.Text(string(p.DesiredState))
	case ExportCreatedAt:
		return export.Time(p.CreatedAt)
	case ExportUpdatedAt:
		return export.Time(p.UpdatedAt)
	}
	return ""
}

// ExportFields are the columns of an export in the order of the header.
type ExportFields = export.Fields[Project, ExportField]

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
