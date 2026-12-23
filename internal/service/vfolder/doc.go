// Package vfolderservice signs the file tokens of the server and uses them.
//
//   - Service issues the file token of a vfolder to a client: after the store decides the
//     permission, it signs the token with the key of the Storage Proxy that serves the volume of
//     the vfolder.
//   - Reader reads one file of a vfolder for the server itself from the client api of that proxy,
//     with a short-lived token that downloads that path only. The token goes in the
//     Authorization header and in no result, error or log, and a redirect is not followed. The
//     caller decides the permission before it reads.
//
// It imports internal/domain.
package vfolderservice
