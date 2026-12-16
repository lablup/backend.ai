package artifactstorage_test

import "github.com/google/uuid"

func mustUUID(n byte) uuid.UUID {
	var id uuid.UUID
	id[15] = n
	return id
}
