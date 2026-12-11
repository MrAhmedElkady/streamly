// Package buildinfo carries the release version, set at build time:
//
//	go build -ldflags "-X streamly/internal/buildinfo.Version=v1.2.3"
package buildinfo

import "os"

// Version is "dev" for local builds.
var Version = "dev"

// LightCommand reports whether the process runs a command that needs no
// configuration: `version`, `healthcheck`, `agent` and `enroll` (the same as
// `agent enroll`). They must work on a
// machine (or in a probe) that has no APP_KEY or DB_KEY.
func LightCommand() bool {
	if len(os.Args) < 2 {
		return false
	}
	switch os.Args[1] {
	case "version", "--version", "healthcheck", "agent", "enroll":
		return true
	}
	return false
}
