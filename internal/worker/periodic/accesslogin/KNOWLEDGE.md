---
name: v2-access-login-job-decisions
type: decision-table
description: "Periodic job of the worker that deletes expired access login codes and the logins of ended login sessions, with its limit"
scope: internal/worker/periodic/accesslogin
keywords: [ingress_access_login, access login, login session, idle limit, periodic job]
sources:
  - internal/worker/periodic/accesslogin
  - internal/store/worker/accesslogin
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Ended access login job

The worker job deletes the access logins that can no longer be used.

## A periodic job of the worker deletes the ended access logins

| Decision | Where it is fixed |
|---|---|
| Every minute the job of the lease `ingress_access_login` deletes the access logins whose code expired without becoming an app cookie and those of ended login sessions. It runs with or without execution environments. One statement takes at most 1000 rows, and it goes on until none is left | `internal/worker/periodic/accesslogin/job.go` |
| A login session has ended when it was revoked or invalidated, when it expired, or when it went unused for the idle limit (7 days). Deactivating the user and revoking UPDATE can be undone, so they delete nothing | `internal/store/worker/accesslogin/queries.sql` |
| A row another transaction holds is skipped and read by a later pass. The job does not wait for a code exchange, and an exchanged row has no code expiry, so it is not deleted | `internal/store/worker/accesslogin/queries.sql` |
| The clock of the manager sets the times of codes and sessions, and the job compares them with the clock of the worker. It deletes a row 1 minute of grace after its expiry or idle limit. A revoked or invalidated session gets no grace | `internal/worker/periodic/accesslogin/job.go` |
| Limit: the number of login checks has no cap. The row of an unused code stays for the minute of the code, the minute of grace and until the next pass, and a row that became an app cookie stays until the login session ends | `internal/api/middleware/applogin.go` |
