// Package manifests embeds the example manifest.yaml shipped with zqstack.
package manifests

import _ "embed"

// Default is the example manifest.yaml: the complete configuration
// reference, written to the data root by `zqstack init`.
//
//go:embed manifest.yaml
var Default []byte
