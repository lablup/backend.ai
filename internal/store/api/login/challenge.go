package loginstore

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
)

func challengeOf(provider entity.AuthProviderID, user *entity.UserID, status string) login.Challenge {
	return login.Challenge{Status: login.Status(status), ProviderID: provider, UserID: user}
}
