package notificationchannelstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests, without the orders by name and
// by updated_at: no index serves them, and the table holds a few rows. They need the indexes
// (name, id) and (updated_at, id) on the table; a migration adds them when the table grows.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[notificationchannel.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, notificationchannel.OrderName)
	delete(m, notificationchannel.OrderUpdatedAt)
	return s.spec, m
}

// FillerOf exposes the rows as the standard.Filler of the search, so a test asserts it.
func FillerOf(s *Store) standard.Filler[notificationchannel.Channel] { return s.rows }
