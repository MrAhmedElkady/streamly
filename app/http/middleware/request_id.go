package middleware

import (
	"regexp"

	"github.com/google/uuid"
	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
)

const HeaderRequestID = "X-Request-Id"

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

// RequestID accepts a well-formed incoming X-Request-Id or generates one, and
// echoes it in the response so logs and error envelopes can be correlated.
func RequestID() http.Middleware {
	return newMiddleware("streamly:request_id", func(ctx http.Context) {
		id := ctx.Request().Header(HeaderRequestID)
		if !validRequestID.MatchString(id) {
			id = uuid.Must(uuid.NewV7()).String()
		}
		ctx.WithValue(api.RequestIDKey, id)
		ctx.Response().Header(HeaderRequestID, id)
		ctx.Request().Next()
	})
}
