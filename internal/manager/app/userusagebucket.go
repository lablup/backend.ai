package app

// userUsageBucketSlot is the slot of the UserUsageBucket (REST tag userusagebuckets). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type userUsageBucketSlot struct{ emptySlot }
