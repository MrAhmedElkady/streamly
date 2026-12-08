package config

import (
	"streamly/app/facades"
)

func init() {
	config := facades.Config()
	// Streamly runs its background work in its own goroutines; nothing is
	// queued. "sync" keeps the queue facade usable without a broker.
	config.Add("queue", map[string]any{
		"default": "sync",
		"connections": map[string]any{
			"sync": map[string]any{
				"driver": "sync",
			},
		},
		"failed": map[string]any{
			"database": "sqlite",
			"table":    "failed_jobs",
		},
	})
}
