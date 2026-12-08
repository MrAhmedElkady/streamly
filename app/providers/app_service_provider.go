package providers

import (
	"context"
	"strings"

	"github.com/goravel/framework/auth/access"
	contractsaccess "github.com/goravel/framework/contracts/auth/access"
	"github.com/goravel/framework/contracts/foundation"
	"github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/http/limit"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/http/api"
)

type AppServiceProvider struct{}

func (p *AppServiceProvider) Register(app foundation.Application) {}

// Runners start with the HTTP server only.
func (p *AppServiceProvider) Runners(app foundation.Application) []foundation.Runner {
	return []foundation.Runner{&EngineRunner{}}
}

func (p *AppServiceProvider) Boot(app foundation.Application) {
	p.rateLimiters()
	p.gate()
}

func (p *AppServiceProvider) rateLimiters() {
	tooMany := func(ctx http.Context) {
		api.Abort(ctx, http.StatusTooManyRequests, api.CodeRateLimited, "Too many attempts. Please wait and try again.")
	}

	// Login: per IP+email and per IP, so one address cannot be brute-forced
	// and one client cannot spray many addresses.
	facades.RateLimiter().ForWithLimits("login", func(ctx http.Context) []http.Limit {
		email := strings.ToLower(strings.TrimSpace(ctx.Request().Input("email")))
		return []http.Limit{
			limit.PerMinute(5).By(api.ClientIP(ctx) + "|" + email).Response(tooMany),
			limit.PerMinute(20).By(api.ClientIP(ctx)).Response(tooMany),
		}
	})

	facades.RateLimiter().For("api", func(ctx http.Context) http.Limit {
		return limit.PerMinute(facades.Config().GetInt("streamly.api_rate_per_minute", 600)).By(api.ClientIP(ctx)).Response(tooMany)
	})
}

// gate resolves every ability from the permission set Authenticate stored on
// the request context, so facades.Gate(ctx).Allows("broadcasts.control", nil)
// works in services and policies. Abilities defined later with Define() can
// still refine decisions for specific resources.
func (p *AppServiceProvider) gate() {
	facades.Gate().Before(func(ctx context.Context, ability string, _ map[string]any) contractsaccess.Response {
		granted, ok := ctx.Value(api.PermissionsKey).([]string)
		if !ok {
			return access.NewDenyResponse("unauthenticated")
		}
		if authz.Allows(granted, ability) {
			return access.NewAllowResponse()
		}
		return access.NewDenyResponse("missing permission: " + ability)
	})
}
