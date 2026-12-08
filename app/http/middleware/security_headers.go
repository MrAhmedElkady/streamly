package middleware

import "github.com/goravel/framework/contracts/http"

// ContentSecurityPolicy for the SPA: everything same-origin, WebSockets to
// the same host, inline styles allowed for Radix positioning, no inline script.
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; media-src 'self' blob:; " +
	"object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'"

func SetSecurityHeaders(ctx http.Context) {
	ctx.Response().Header("X-Content-Type-Options", "nosniff")
	ctx.Response().Header("X-Frame-Options", "DENY")
	ctx.Response().Header("Referrer-Policy", "strict-origin-when-cross-origin")
	ctx.Response().Header("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
}

// SecurityHeaders applies baseline headers to API responses.
func SecurityHeaders() http.Middleware {
	return newMiddleware("streamly:security_headers", func(ctx http.Context) {
		SetSecurityHeaders(ctx)
		ctx.Request().Next()
	})
}
