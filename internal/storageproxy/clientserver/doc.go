// Package clientserver is the client listener of the Storage Proxy api (BEP-1100): the strict
// server of the generated internal/api/storageproxy/clientfiles, which lists, makes, renames and
// deletes the files of one vfolder for the holder of a file token. It serves no path of the
// Manager worker.
//
// A request carries `Authorization: Bearer <file token>`. The token is verified with the keys of
// the Storage Proxy (domain/vfolder.FileTokenKeys: HS256 only, the key by kid, aud, expiry), and
// the request is served only for the volume, quota scope and vfolder the token names, for an
// operation it allows and a path inside its path prefix. A Storage Proxy with no key answers 401
// to every request. The server keeps no state of a token.
//
// The files are reached through volume.Tree, which follows no link. A request the permission of
// the files refuses is 403 with a message that starts with `permission_denied`, and no permission
// is changed.
//
// A request has a deadline for reading its body and one for writing its response, and none for
// the operation or the server, since a route that transfers a file takes as long as the file and lifts the two deadlines.
//
// Every response has `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox` and
// `Referrer-Policy: no-referrer`. A request from an allowed origin gets the CORS headers, and a
// preflight is answered without a token.
package clientserver
