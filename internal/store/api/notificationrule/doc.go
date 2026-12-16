// Package notificationrulestore is the store of the notification rule that the API server uses.
// A method runs one operation as one transaction through internal/store/api/pipeline: the gate
// decides, the body reads, calls the rule functions of internal/domain/notificationrule and
// writes, and the audit record of a write commits with it. There is no service layer. The
// rule is a global entity: every operation needs the global bit.
//
//   - Create is a row.Create spec: the row, the permission graph node and the global scope that
//     owns and governs the rule. It needs the READ of the channel besides the global CREATE,
//     and the template is checked against the rule type. The sender of the worker reads the
//     rows from `delivered_until`, which a new rule sets to now.
//   - Get, BulkGet, Update, PartialBulkUpdate, Purge, PartialBulkPurge and GlobalSearch are one
//     line each that calls internal/store/api/standard with ruleRows. A rule that is turned on
//     again moves `delivered_until` to now and, in the same transaction, gives up its pending
//     deliveries (failed, "rule was turned off"), so it sends the changes after that time only. A
//     purge deletes the deliveries of the rule with the row.
//   - SearchInChannel reads one page of the rules of a channel, and Deliveries one page of the
//     deliveries of a rule, the newest first.
//   - Types lists the rule types.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package notificationrulestore
