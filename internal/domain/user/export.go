package user

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ExportOperation is the CSV export of the rows of a user search. The gate is that of the search
// the export reads: the audit entry of a successful export names this operation.
func ExportOperation() rbac.Operation {
	return operation(rbac.PermissionRead, "export_users", errcode.Search)
}

// ExportField is a column of the user export. The value is the name of the column in the header.
// No column holds a secret: the password, the TOTP key and the keypairs are not exported.
type ExportField string

// The export fields.
const (
	ExportID              ExportField = "id"
	ExportUsername        ExportField = "username"
	ExportEmail           ExportField = "email"
	ExportFullName        ExportField = "full_name"
	ExportDescription     ExportField = "description"
	ExportIntegrationName ExportField = "integration_name"
	ExportRole            ExportField = "role"
	ExportDomainID        ExportField = "domain_id"
	ExportIsActive        ExportField = "is_active"
	ExportEmailVerified   ExportField = "email_verified"
	ExportState           ExportField = "state"
	ExportDesiredState    ExportField = "desired_state"
	ExportCreatedAt       ExportField = "created_at"
	ExportUpdatedAt       ExportField = "updated_at"
)

// ParseExportField returns the export field of a request value.
func ParseExportField(s string) (ExportField, error) {
	f := ExportField(s)
	switch f {
	case ExportID, ExportUsername, ExportEmail, ExportFullName, ExportDescription, ExportIntegrationName,
		ExportRole, ExportDomainID, ExportIsActive, ExportEmailVerified, ExportState, ExportDesiredState,
		ExportCreatedAt, ExportUpdatedAt:
		return f, nil
	}
	return "", fmt.Errorf("unknown export field %q", s)
}

// Cell is the cell of a user in the column of f.
func (f ExportField) Cell(u User) string {
	switch f {
	case ExportID:
		return export.UUID(u.ID.UUID())
	case ExportUsername:
		return export.Text(u.Username)
	case ExportEmail:
		return export.Text(u.Email)
	case ExportFullName:
		return export.OptText(u.FullName)
	case ExportDescription:
		return export.OptText(u.Description)
	case ExportIntegrationName:
		return export.OptText(u.IntegrationName)
	case ExportRole:
		return export.Text(string(u.Role))
	case ExportDomainID:
		return export.UUID(u.DomainID.UUID())
	case ExportIsActive:
		return export.Bool(u.IsActive)
	case ExportEmailVerified:
		return export.Bool(u.EmailVerified)
	case ExportState:
		return export.Text(string(u.State))
	case ExportDesiredState:
		return export.Text(string(u.DesiredState))
	case ExportCreatedAt:
		return export.Time(u.CreatedAt)
	case ExportUpdatedAt:
		return export.Time(u.UpdatedAt)
	}
	return ""
}

// ExportFields are the columns of an export in the order of the header.
type ExportFields = export.Fields[User, ExportField]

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
