// Package notificationchannelstore is the store of the notification channel that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/notificationchannel and writes, and the audit record of a write commits with
// it. There is no service layer. The channel is a global entity: every operation needs the
// global bit.
//
//   - Create is a row.Create spec: the row, the permission graph node and the global scope that
//     owns and governs the channel. The settings and the secret are checked against the entity
//     extension of the type, and the secret is encrypted with internal/store/common/secretcol.
//   - Get, BulkGet, Update, PartialBulkUpdate, Purge, PartialBulkPurge and GlobalSearch are one
//     line each that calls internal/store/api/standard with channelRows. A purge of a channel
//     that a rule uses is a conflict.
//   - An Update that turns a channel on again gives up the pending deliveries of its rules
//     (failed, "channel was turned off") in the same transaction. Turning a channel type off
//     and on (EnableType, DisableType) does not: its pending deliveries wait and are sent when
//     the type is on again. A message being sent while the channel is turned off and on can
//     reach its target and still be recorded as failed.
//   - A read gives the names of the secret fields that have a value and never the secret.
//   - Types, EnableType and DisableType list and switch the entity extensions.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package notificationchannelstore
