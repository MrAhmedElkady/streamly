package middleware

import (
	"strings"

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
		if raw, ok := BearerToken(ctx); ok {
			authenticateToken(ctx, raw)
			return
		}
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
		if msg := services.AccountClosed(user.ID); msg != "" {
			_ = facades.Auth(ctx).Logout()
			api.Abort(ctx, http.StatusUnauthorized, api.CodeUnauthorized, msg)
			return
		}
		perms, err := services.NewAuthzService().Permissions(user.ID)
		if err != nil {
			api.Abort(ctx, http.StatusInternalServerError, api.CodeInternal, "Could not load permissions.")
			return
		}
		ctx.WithValue(api.UserKey, &user)
		ctx.WithValue(api.PermissionsKey, perms)
		ctx.WithValue(api.AccountKey, services.AccountFor(user.ID, perms))
		ctx.Request().Next()
	})
}

// BearerToken returns the token of an "Authorization: Bearer …" header.
func BearerToken(ctx http.Context) (string, bool) {
	h := ctx.Request().Header("Authorization")
	scheme, raw, ok := strings.Cut(strings.TrimSpace(h), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return strings.TrimSpace(raw), true
}

// authenticateToken signs in an API token client. A bad token is a 401,
// never a fallback to the session cookie.
func authenticateToken(ctx http.Context, raw string) {
	token, user, perms, err := services.VerifyToken(raw)
	if err != nil {
		api.Abort(ctx, http.StatusUnauthorized, api.CodeUnauthorized, "This API token is invalid, expired or revoked.")
		return
	}
	// Which rows it sees comes from the user (staff see every account);
	// what it may do is narrowed by the token.
	acc, err := services.AccountOf(user.ID)
	if err != nil {
		api.Abort(ctx, http.StatusInternalServerError, api.CodeInternal, "Could not load permissions.")
		return
	}
	ctx.WithValue(api.UserKey, user)
	ctx.WithValue(api.PermissionsKey, perms)
	ctx.WithValue(api.AccountKey, acc)
	ctx.WithValue(api.TokenKey, token.ID)
	ctx.Request().Next()
}

// SkipForTokens runs m only for requests without a bearer token: API token
// clients need no session cookie and no CSRF token (browsers never send a
// bearer header on their own, so CSRF can't reach a token).
func SkipForTokens(m http.Middleware) http.Middleware {
	return newMiddleware("streamly:skip-for-tokens:"+m.Signature(), func(ctx http.Context) {
		if _, ok := BearerToken(ctx); ok {
			ctx.Request().Next()
			return
		}
		m.Handle(ctx)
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

// CurrentAccount returns the account the request acts for.
func CurrentAccount(ctx http.Context) services.Account {
	if a, ok := ctx.Value(api.AccountKey).(services.Account); ok {
		return a
	}
	return services.Account{UserID: "-"} // sees nothing
}

// Owns answers 404 unless the current account owns the row named by the
// route parameter (default "id") in table. Must run after Authenticate.
func Owns(table string, param ...string) http.Middleware {
	name := "id"
	if len(param) > 0 {
		name = param[0]
	}
	return newMiddleware("streamly:owns:"+table+":"+name, func(ctx http.Context) {
		if !CurrentAccount(ctx).Owns(table, ctx.Request().Route(name)) {
			api.Abort(ctx, http.StatusNotFound, api.CodeNotFound, "Not found.")
			return
		}
		ctx.Request().Next()
	})
}
