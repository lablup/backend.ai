// Package globalsettingsstore is the store of the global values (BEP-1108) that the API server
// uses. Read is a pipeline.ReadSignedIn: every signed-in user reads them, no permission is
// decided and no audit entry is recorded. It reads the primary, so a read after the commit of
// a change sees it. The statement is that of internal/store/common/globalsettings, which an
// operation that uses a value calls in its own transaction.
package globalsettingsstore
