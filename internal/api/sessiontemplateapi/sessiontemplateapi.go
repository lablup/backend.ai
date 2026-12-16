package sessiontemplateapi

import (
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// Ops are the operations of the session template the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[sessiontemplate.CreateInput, sessiontemplate.SessionTemplate]
	capability.Getter[entity.SessionTemplateID, sessiontemplate.SessionTemplate]
	capability.Updater[entity.SessionTemplateID, sessiontemplate.UpdateInput, sessiontemplate.UpdateItem, sessiontemplate.SessionTemplate]
	capability.SoftDeleter[entity.SessionTemplateID, sessiontemplate.SessionTemplate]
	capability.Purger[entity.SessionTemplateID, sessiontemplate.SessionTemplate]
	capability.GlobalOffsetSearcher[sessiontemplate.SearchInput, sessiontemplate.SessionTemplate]
}

// Stores are the stores the API of the session template calls.
type Stores struct {
	SessionTemplates Ops
}
