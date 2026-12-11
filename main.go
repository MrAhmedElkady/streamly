package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"streamly/bootstrap"
	"streamly/internal/agent"
	"streamly/internal/buildinfo"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		fmt.Println("streamly", buildinfo.Version)
		return
	}

	// `streamly agent …` runs a remote broadcast node. It needs no database
	// or APP_KEY, so it starts before (and instead of) the Goravel
	// application. `streamly enroll …` is the same as `streamly agent enroll`.
	if len(os.Args) > 1 && os.Args[1] == "agent" {
		os.Exit(agent.Main(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "enroll" {
		os.Exit(agent.Main(os.Args[1:]))
	}

	// `streamly healthcheck [URL]` exits 0 when the URL answers 2xx. It lets
	// container HEALTHCHECKs probe readiness without curl in the image.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(os.Args[2:]))
	}

	app := bootstrap.Boot()

	app.Start()
}

func healthcheck(args []string) int {
	url := "http://127.0.0.1:3000/api/health/ready"
	if len(args) > 0 {
		url = args[0]
	}
	res, err := (&http.Client{Timeout: 4 * time.Second}).Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = res.Body.Close()
	if res.StatusCode/100 != 2 {
		fmt.Fprintln(os.Stderr, "status", res.StatusCode)
		return 1
	}
	return 0
}
