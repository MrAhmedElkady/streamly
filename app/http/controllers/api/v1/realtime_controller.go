package v1

import (
	"net/url"
	"strings"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/platform"
)

type RealtimeController struct{}

func NewRealtimeController() *RealtimeController { return &RealtimeController{} }

// topicPermission maps a topic prefix to the permission it needs.
var topicPermission = map[string]string{
	"broadcast": "broadcasts.view",
	"sources":   "sources.view",
	"source":    "sources.view",
	"media":     "media.view",
}

// Connect upgrades to a WebSocket. Authentication comes from the session
// cookie (Authenticate middleware); each subscription is authorized here.
func (c *RealtimeController) Connect(ctx http.Context) http.Response {
	granted, _ := ctx.Value(api.PermissionsKey).([]string)
	authorize := func(topic string) bool {
		kind, _, _ := strings.Cut(topic, ":")
		switch kind {
		case "overview", "notifications":
			return true
		}
		perm, ok := topicPermission[kind]
		return ok && authz.Allows(granted, perm)
	}
	var origins []string
	if u, err := url.Parse(facades.Config().GetString("http.url")); err == nil && u.Host != "" {
		origins = append(origins, u.Host)
	}
	_ = platform.Get().Hub.ServeWS(ctx.Response().Writer(), ctx.Request().Origin(), authorize, origins)
	return nil
}
