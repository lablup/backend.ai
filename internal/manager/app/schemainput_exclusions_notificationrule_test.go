package app

// notificationRuleExclusions lists the fields of the NotificationRule filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the channel condition of a rule filter is not supported: filter on channelId
func notificationRuleExclusions() []string {
	return []string{
		"gql AdminNotificationRuleFilter.channel",
		"rest AdminNotificationRuleFilter.channel",
	}
}
