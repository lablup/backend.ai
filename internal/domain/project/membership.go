package project

import "github.com/lablup/backend.ai/internal/domain/entity"

// MembershipInput is the input of a join or a leave. RoleID is the role a join grants beside
// the auto_assign roles; a leave names none.
type MembershipInput struct {
	ProjectID entity.ProjectID
	UserIDs   []entity.UserID
	RoleID    *entity.RoleID
}
