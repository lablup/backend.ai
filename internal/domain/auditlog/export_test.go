package auditlog_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
)

// Every string column passes through Text, so a value a user can influence cannot start a formula.
func TestExportCellsQuoteFormulas(t *testing.T) {
	r := auditlog.Record{ActionName: "=cmd()", Description: "+1", Operation: "-1"}
	for _, c := range []struct {
		field auditlog.ExportField
		want  string
	}{
		{auditlog.ExportActionName, "'=cmd()"},
		{auditlog.ExportDescription, "'+1"},
		{auditlog.ExportOperationType, "'-1"},
		{auditlog.ExportEntityType, ""},
	} {
		if got := c.field.Cell(r); got != c.want {
			t.Errorf("%s = %q, want %q", c.field, got, c.want)
		}
	}
}
