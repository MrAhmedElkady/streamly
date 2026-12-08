package config

import (
	"streamly/app/facades"
)

func init() {
	config := facades.Config()
	// In-process cache: Streamly is a single process, so nothing is shared.
	config.Add("cache", map[string]any{
		"default": "memory",
		"stores": map[string]any{
			"memory": map[string]any{
				"driver": "memory",
			},
		},
		"prefix": config.GetString("APP_NAME", "goravel") + "_cache",
	})
}
