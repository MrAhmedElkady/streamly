package facades

import (
	"github.com/goravel/framework/support"

	"streamly/internal/buildinfo"
)

// Goravel refuses to load configuration without APP_KEY (and exits 0). The
// light commands never use it, so let them start without one. This package is
// initialized before streamly/config, which is where configuration loads.
func init() {
	if buildinfo.LightCommand() {
		support.DontVerifyAppKey = true
	}
}
