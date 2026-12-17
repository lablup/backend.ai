// Package buildinfo holds the version and the commit a binary was built with.
//
// A release build (.github/scripts/build-release.sh) replaces release.go with `go build
// -overlay`, so the values are constants and no package variable is set at link time. A binary
// built without the overlay reports the version devel and the commit of the VCS stamp that
// `go build` embeds, or unknown when it has none.
package buildinfo
