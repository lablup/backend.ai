package notificationchannelstore

import (
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[notificationchannel.OrderField]) {
	return s.spec, s.orders
}

// FillerOf exposes the rows as the standard.Filler of the search, so a test asserts it.
func FillerOf(s *Store) standard.Filler[notificationchannel.Channel] { return s.rows }
