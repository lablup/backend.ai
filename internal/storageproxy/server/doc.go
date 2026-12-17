// Package server is the Storage Proxy api (BEP-1100): the strict server of the generated
// internal/api/storageproxy, which takes the operation requests of the Manager worker, leaves each
// as a request file and answers with the state files and the heartbeat. It has no worker key, so it
// checks the form of a body (storageproxy.Parser) and not its HMAC, and it passes a state file
// through as the worker wrote it.
//
// A request is written to `<volume root>/.bai/requests/<operation id>.<attempt>` in one step: the
// file is complete when its name exists, and a name that exists is never replaced. The same bytes
// under that name are accepted again (202) and the operation is not run again; other bytes are a
// conflict (409, storageproxy.NewRequestConflict); a request for another Storage Proxy is a
// conflict with its own code (storageproxy.NewTargetMismatch); a volume the Storage Proxy does not
// serve is 404. The api never reads a state file to decide a request: a request whose state file
// exists is not run by the worker (internal/storageproxy/executor).
//
// A component token authenticates every request: `Authorization: Bearer <token>`, compared in
// constant time. BEP-1089 defines no verification of a component token in Go yet, so the token is
// one value of the Storage Proxy config.
//
// The heartbeat of a response is the file `.bai/heartbeat` of the volume the response is about; a
// response about no volume (the state of an operation, the heartbeat query) holds the oldest of
// the volumes, so a stopped worker of any volume shows. A volume with no readable heartbeat file
// has the Unix epoch.
package server
