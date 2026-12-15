package app

// notificationRuleSlot is the slot of the NotificationRule (REST tag notificationrules). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type notificationRuleSlot struct{ emptySlot }
