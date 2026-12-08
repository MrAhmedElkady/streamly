// Command streamly-agent runs a remote Streamly streaming server.
//
// It is the same code as `streamly agent`, built without the Goravel
// application: Goravel checks APP_KEY in a package init (before main), so the
// full binary cannot start on a machine that has no APP_KEY, and an agent
// machine has no reason to hold one.
//
//	streamly-agent enroll --server https://streamly.example.com --token <token>
//	streamly-agent run
package main

import (
	"os"

	"streamly/internal/agent"
)

func main() {
	os.Exit(agent.Main(os.Args[1:]))
}
