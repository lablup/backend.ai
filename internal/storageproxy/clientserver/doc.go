// Package clientserver is the client listener of the Storage Proxy api (BEP-1100): the strict
// server of the generated internal/api/storageproxy/clientfiles, which lists, uploads, makes, renames
// and deletes the files of one vfolder, and downloads one file or a zip of files and directories, for
// the holder of a file token. It serves no path of the Manager worker.
//
// A request carries `Authorization: Bearer <file token>`. The download of a file and of an archive also
// takes it in the query `token`, for a link that sends no header; a request with both is 400. The query token is removed
// from the request before it is processed, so no log or response holds it. The token is verified with the keys of
// the Storage Proxy (domain/vfolder.FileTokenKeys: HS256 only, the key by kid, aud, expiry), and
// the request is served only for the volume, quota scope and vfolder the token names, in the folder
// of the claim relative_path (without it `<kind>/<scope id>/<vfolder id>`), for an
// operation it allows and a path inside its path prefix. A Storage Proxy with no key answers 401
// to every request. The server keeps no state of a token.
//
// The files are reached through volume.Tree, which follows no link. A listing and a deletion stop
// when the request ends or the server stops. A request the permission of
// the files refuses is 403 with a message that starts with `permission_denied`, and no permission
// is changed.
//
// A request has a deadline for reading its body and one for writing its response, and none for
// the operation or the server, since a route that transfers a file takes as long as the file. The
// deadline of the download is an idle one: it starts again at every write, so a client that keeps
// reading is not cut and one that stops is. It also ends with the context of the request, so a
// client that does not read does not delay the shutdown.
//
// The download serves a regular file only, with http.ServeContent: one Range (several are ignored),
// If-Range with the ETag or the Last-Modified, and 416 as text for a range outside the file.
//
// The archive (GET /v1/archives) takes one or more paths, at most Options.MaxArchivePaths, and
// writes a zip of stored entries while volume.Tree.Walk reads them; no whole zip is made in memory
// or on disk, and the header Range is ignored. The entry names start with the name of their path,
// and those of the root at the top; a `\` in a name is stored as `%5C`. Every path is in the path
// prefix, has a name of its own and is not inside another, and is opened before the response starts.
// A failure after that (a file that cannot be read, a directory that was replaced, more entries than
// Options.MaxArchiveEntries, a central directory over Options.MaxArchiveIndexBytes, a name of more
// than 4096 bytes, the end of the request) aborts the connection, so the response has no end and no
// central directory, and logs the path. An entry that is gone is left out, and a file is stored as
// it was read up to its size at the open. The memory holds the names read and not yet written, at
// most MaxArchiveEntries, and the header of every written entry for the central directory, counted
// against MaxArchiveIndexBytes. The deadline of the archive is the idle one of the download, and
// also starts again at every step of the walk.
//
// Uploads are tus 1.0.0 with `creation` and `termination`, on `/v1/uploads`. The server implements
// it itself: tusd always takes `creation-with-upload` and its locker waits for the holder of an
// upload to release it. An upload needs the operation `upload`, is bound to the vfolder and the
// user of the token that created it (another is 404) and its target stays inside the path prefix.
// The target is checked at the creation and again when the file is complete. A second request on an
// upload is 423 with a message that starts with `upload_locked`. The body of an append has an idle
// read deadline (TransferIdleTimeout) in place of BodyReadTimeout, and the end of the context of
// the request ends the read; what arrived is synced and kept. The worker deletes an upload that got
// no bytes for its retention period and every upload of a purged vfolder, and a request with such an
// id is 404. 412, 413, 415 and 423, which no errcode
// kind has, are written by writeStatus. The discovery OPTIONS takes no token. volume.Uploads holds
// the files.
//
// Every response has `Content-Disposition: attachment` (the download adds the file name, RFC 6266), `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox` and
// `Referrer-Policy: no-referrer`. A request from an allowed origin gets the CORS headers, and a
// preflight is answered without a token.
package clientserver
