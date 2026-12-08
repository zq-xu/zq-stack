// Package assets embeds the fixed-version helm charts shipped with zqstack.
package assets

import "embed"

// Charts is the assets/charts directory: vendored chart archives
// (e.g. grafana-8.x.y.tgz) loaded by the helm runtime at install time.
//
//go:embed all:charts
var Charts embed.FS

// DefaultManifest is the built-in manifest.yaml used when no manifest file
// is found on disk.
//
//go:embed manifest.yaml
var DefaultManifest []byte
