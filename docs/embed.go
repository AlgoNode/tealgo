// Package docs holds the documents that the language server shows.
package docs

import _ "embed"

// Intrinsics lists the built-in operations and the diagnostic registry.
//
//go:embed INTRINSICS.md
var Intrinsics string
