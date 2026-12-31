package sessiontemplateapi

import (
	"encoding/json/v2"

	"github.com/google/uuid"
)

// IngressFrontendInput is an item of ingress_frontends in a REST request of a template. It
// rejects any other member: a template holds no name and no port of the address, and a typed
// body would drop them.
type IngressFrontendInput struct {
	AppName               string    `json:"app_name" validate:"min=1,max=256"`
	IngressGatewayGroupID uuid.UUID `json:"ingress_gateway_group_id" validate:"required"`
}

// UnmarshalJSON reads the item and fails on an unknown member.
func (in *IngressFrontendInput) UnmarshalJSON(raw []byte) error {
	type plain IngressFrontendInput
	return json.Unmarshal(raw, (*plain)(in), json.RejectUnknownMembers(true))
}
