package v1

import (
	"net/url"
	"strings"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/http/middleware"
	"streamly/app/platform"
	"streamly/app/services"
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
	acc := middleware.CurrentAccount(ctx)
	authorize := func(topic string) bool {
		kind, rest, _ := strings.Cut(topic, ":")
		if services.ScopedTopics[kind] {
			// Staff get the plain topic; everyone gets their own copy.
			if !(rest == "" && acc.All) && rest != acc.Tenant() {
				return false
			}
			if kind == "overview" || kind == "notifications" {
				return true
			}
		} else if kind == "broadcast" {
			id, _, _ := strings.Cut(rest, ":")
			if !acc.Owns("broadcasts", id) {
				return false
			}
		} else if kind == "source" {
			id, _, _ := strings.Cut(rest, ":")
			if !acc.Owns("sources", id) {
				return false
			}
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
