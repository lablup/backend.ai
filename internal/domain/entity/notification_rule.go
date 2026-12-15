package entity

// NotificationRuleKind is the entity kind of a notification rule.
type NotificationRuleKind struct{}

// Type returns "notification_rule".
func (NotificationRuleKind) Type() Type { return "notification_rule" }

// NotificationRuleID identifies a notification rule.
type NotificationRuleID = ID[NotificationRuleKind]
