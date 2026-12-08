package middleware

import (
	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/internal/obs"
)

// RequireDependencies answers 503 at once while the database is known to be
// unusable. Sessions and CSRF live there; without this guard every request
// would fail deep inside the session middleware with a less useful error.
// It must run before Throttle and StartSession.
func RequireDependencies() http.Middleware {
	return newMiddleware("streamly:dependencies", func(ctx http.Context) {
		if !obs.DependencyUp("database") {
			ctx.Response().Header("Retry-After", "5")
			api.Abort(ctx, http.StatusServiceUnavailable, api.CodeUnavailable, "Streamly cannot use its database right now. Try again in a moment.")
			return
		}
		ctx.Request().Next()
	})
}
