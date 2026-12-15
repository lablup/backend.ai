package app

// notificationChannelSlot is the slot of the NotificationChannel (REST tag notificationchannels). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type notificationChannelSlot struct{ emptySlot }
