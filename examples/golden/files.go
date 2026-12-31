// Package golden provides the teaching contracts and their ledger measurements.
package golden

import "embed"

// Files contains the original sources and measured profile used in the documentation.
//
//go:embed testdata/*/*.go profile.tsv
var Files embed.FS
