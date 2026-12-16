// Package geodata embeds the boundary data geo.Locator reads: Natural Earth's 1:10m countries,
// states and provinces, and US counties, built by cmd/geodata (`make geodata`). It is its own
// package so that only the binaries that geocode carry the file.
package geodata

import _ "embed"

// Boundaries is the boundary file, for geo.NewLocator.
//
//go:embed boundaries.gob.gz
var Boundaries []byte
