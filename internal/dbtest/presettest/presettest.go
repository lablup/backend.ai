// Package presettest reads the role preset seed files for the tests of a shared store. It is apart
// from dbtest/ruletest because it reads files, and a test of a package that does registers the
// whole schema (`tools/dbuses`).
package presettest

import (
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/manager/roleseed"
)

// RolePresets reads the role preset seed files of dir.
func RolePresets(dir string) ([]rolepreset.CreateInput, error) {
	return roleseed.Read(dir)
}
