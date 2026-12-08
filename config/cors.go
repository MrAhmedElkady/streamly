package config

import (
	"github.com/spf13/cast"

	"streamly/app/facades"
)

func init() {
	config := facades.Config()

	// The SPA is served from the same origin as the API, so browsers never need
	// CORS. Extra origins are only for API-token clients and never get cookies.
	origins := splitList(cast.ToString(config.Env("CORS_ALLOWED_ORIGINS", "")))

	config.Add("cors", map[string]any{
		"paths":                []string{"api/*"},
		"allowed_methods":      []string{"GET", "POST", "PUT", "PATCH", "DELETE"},
		"allowed_origins":      origins,
		"allowed_headers":      []string{"Authorization", "Content-Type", "Accept", "X-Request-Id"},
		"exposed_headers":      []string{"X-Request-Id"},
		"max_age":              600,
		"supports_credentials": false,
	})
}
