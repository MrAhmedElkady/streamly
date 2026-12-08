package main

import (
	"os"

	"streamly/bootstrap"
	"streamly/internal/agent"
)

func main() {
	// `streamly agent …` runs a remote broadcast node. It needs no database
	// or Redis, so it starts before (and instead of) the Goravel application.
	if len(os.Args) > 1 && os.Args[1] == "agent" {
		os.Exit(agent.Main(os.Args[2:]))
	}

	app := bootstrap.Boot()

	app.Start()
}
