package middleware

import (
	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/internal/obs"
)

// RequireDependencies answers 503 at once while Redis is known to be down.
// Sessions, CSRF and rate limiting all live in Redis; without this guard
// every request would wait for the store until the deadline cut it off.
// It must run before Throttle and StartSession.
func RequireDependencies() http.Middleware {
	return newMiddleware("streamly:dependencies", func(ctx http.Context) {
		if !obs.DependencyUp("redis") {
			ctx.Response().Header("Retry-After", "5")
			api.Abort(ctx, http.StatusServiceUnavailable, api.CodeUnavailable, "Streamly cannot reach Redis, where sessions are kept. Try again in a moment.")
			return
		}
		ctx.Request().Next()
	})
}
