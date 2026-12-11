// Package apidocs embeds the OpenAPI document, served at /api/openapi.json
// and read by the panel's API reference (/api-docs).
package apidocs

import _ "embed"

// Spec is docs/api/openapi.yaml (JSON, which is valid YAML 1.2).
//
//go:embed openapi.yaml
var Spec []byte
