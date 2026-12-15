package entity

// NotificationChannelKind is the entity kind of a notification channel.
type NotificationChannelKind struct{}

// Type returns "notification_channel".
func (NotificationChannelKind) Type() Type { return "notification_channel" }

// NotificationChannelID identifies a notification channel.
type NotificationChannelID = ID[NotificationChannelKind]
