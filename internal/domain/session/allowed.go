package session

import (
	"slices"
	"strings"
)

// AllowsKind reports whether a resource group of the allowed session types takes a session of
// the kind. An empty list allows every kind.
func AllowsKind(allowed []string, kind Kind) bool {
	return len(allowed) == 0 || slices.ContainsFunc(allowed, func(t string) bool { return strings.EqualFold(t, string(kind)) })
}

// KindRefusal tells that a resource group does not take a session of the kind.
func KindRefusal(kind Kind) string {
	return "the resource group does not allow " + string(kind) + " sessions"
}
