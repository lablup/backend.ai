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
// readFolderFile and readUsage have no request file. readUsage answers the bytes of the usage file
// of a volume as the worker wrote it, at most storageproxy.MaxUsageSize: a volume with no file is
// 404 and a larger file is 400. readFolderFile: the api opens the vfolder with
// volume.OpenTree and answers the content of a regular file of at most Options.MaxReadFile bytes.
// A larger file is not read (fileSizeDomain), and a folder that cannot be opened has its own domain
// (folderDomain), so it is not taken for a missing file.
//
// A component token authenticates every request: `Authorization: Bearer <token>`, compared in
// constant time. BEP-1089 defines no verification of a component token in Go yet, so the token is
// one value of the Storage Proxy config.
//
// The heartbeat of a response is the file `.bai/heartbeat` of the volume the response is about; the
// state of operations holds the oldest of the volumes the answered states are in, and the heartbeat
// query the oldest of all, so a stopped worker shows. A response never reads the heartbeat file:
// RefreshHeartbeat reads one volume into a value, and the app runs it for each volume on a timer, so a
// volume that hangs does not hold the answers of the others. A volume with no readable heartbeat
// file, or not read yet, has the Unix epoch. The state directory is listed again only when it changed,
// and the states that are not `running` are kept once parsed. A request body over MaxFileSize is refused.
package server
