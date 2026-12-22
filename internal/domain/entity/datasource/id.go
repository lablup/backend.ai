// Package datasource holds the kind and the ID type of a data source.
package datasource

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the kind of a data source. It names the ID type and the errors only: a data source is
// neither an entity nor a field of the permission model and has no permission type (BEP-1102).
type Kind struct{}

// Type returns "data_source".
func (Kind) Type() entity.Type { return "data_source" }

// DataSourceID identifies a data source.
type DataSourceID = entity.ID[Kind]
