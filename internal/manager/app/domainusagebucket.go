package app

// domainUsageBucketSlot is the slot of the DomainUsageBucket (REST tag domainusagebuckets). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type domainUsageBucketSlot struct{ emptySlot }
