package middleware

import (
	"github.com/goravel/framework/contracts/http"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/models"
	"streamly/app/services"
)

// Authenticate requires a logged-in, enabled user (session guard). It stores
// the user and their permissions on the request context.
func Authenticate() http.Middleware {
	return newMiddleware("streamly:authenticate", func(ctx http.Context) {
		var user models.User
		if err := facades.Auth(ctx).User(&user); err != nil || user.ID == "" {
			api.Abort(ctx, http.StatusUnauthorized, api.CodeUnauthorized, "Authentication required.")
			return
		}
		if user.IsDisabled() {
			_ = facades.Auth(ctx).Logout()
			api.Abort(ctx, http.StatusUnauthorized, api.CodeUnauthorized, "This account is disabled.")
			return
		}
		perms, err := services.NewAuthzService().Permissions(user.ID)
		if err != nil {
			api.Abort(ctx, http.StatusInternalServerError, api.CodeInternal, "Could not load permissions.")
			return
		}
		ctx.WithValue(api.UserKey, &user)
		ctx.WithValue(api.PermissionsKey, perms)
		ctx.Request().Next()
	})
}

// Can requires the authenticated user to hold every listed permission.
// Must run after Authenticate.
func Can(abilities ...string) http.Middleware {
	return newMiddleware("streamly:can", func(ctx http.Context) {
		granted, _ := ctx.Value(api.PermissionsKey).([]string)
		for _, ability := range abilities {
			if !authz.Allows(granted, ability) {
				api.Abort(ctx, http.StatusForbidden, api.CodeForbidden, "You do not have permission to perform this action.")
				return
			}
		}
		ctx.Request().Next()
	})
}

// CurrentUser returns the user stored by Authenticate.
func CurrentUser(ctx http.Context) *models.User {
	user, _ := ctx.Value(api.UserKey).(*models.User)
	return user
}
