package middleware

import (
	"context"
	"time"

	"github.com/goravel/framework/contracts/http"
)

// Deadline bounds a request's context without wrapping the response writer
// (unlike the framework timeout middleware, which breaks WebSocket hijacking).
// Handlers and the ORM see ctx.Done() after d.
func Deadline(d time.Duration) http.Middleware {
	return newMiddleware("streamly:deadline", func(ctx http.Context) {
		c, cancel := context.WithTimeout(ctx.Context(), d)
		defer cancel()
		ctx.WithContext(c)
		ctx.Request().Next()
	})
}
