package v1

import (
	"strings"

	"github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/support/carbon"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/http/middleware"
	"streamly/app/models"
	"streamly/app/services"
)

type AuthController struct {
	authz *services.AuthzService
	audit *services.AuditService
	// dummyHash keeps login timing similar whether or not the email exists.
	dummyHash string
}

func NewAuthController() *AuthController {
	dummy, _ := facades.Hash().Make("streamly-timing-equalizer")
	return &AuthController{
		authz:     services.NewAuthzService(),
		audit:     services.NewAuditService(),
		dummyHash: dummy,
	}
}

// Csrf returns the session's CSRF token. GET requests also carry it in the
// X-CSRF-TOKEN response header.
func (c *AuthController) Csrf(ctx http.Context) http.Response {
	if _, ok := middleware.BearerToken(ctx); ok {
		return noSessionForTokens(ctx)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"csrf_token": ctx.Request().Session().Token()})
}

type loginRequest struct {
	Email    string `form:"email" json:"email"`
	Password string `form:"password" json:"password"`
}

// noSessionForTokens answers session endpoints called with an API token:
// tokens need no login, logout or CSRF token.
func noSessionForTokens(ctx http.Context) http.Response {
	return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "API tokens don't use sessions: send the token on every request instead.")
}

func (c *AuthController) Login(ctx http.Context) http.Response {
	if _, ok := middleware.BearerToken(ctx); ok {
		return noSessionForTokens(ctx)
	}
	validator, err := ctx.Request().Validate(map[string]any{
		"email":    "required|email|max_len:254",
		"password": "required|string|max_len:1024",
	})
	if err != nil {
		return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "Invalid request body.")
	}
	if validator.Fails() {
		return api.FailFields(ctx, http.StatusUnprocessableEntity, api.CodeValidation,
			"Please correct the highlighted fields.", api.ValidationFields(validator.Errors().All()))
	}
	var in loginRequest
	if err := validator.Bind(&in); err != nil {
		return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "Invalid request body.")
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))

	var user models.User
	_ = facades.Orm().Query().Where("email", email).First(&user)

	hash := c.dummyHash
	if user.ID != "" {
		hash = user.Password
	}
	passwordOK := facades.Hash().Check(in.Password, hash)

	if user.ID == "" || !passwordOK || user.IsDisabled() {
		c.audit.Record(ctx, services.AuditEntry{
			ActorType: "system", Action: "auth.login_failed",
			Changes: map[string]any{"email": email},
		})
		return api.Fail(ctx, http.StatusUnauthorized, api.CodeUnauthorized, "These credentials do not match our records.")
	}
	if msg := services.AccountClosed(user.ID); msg != "" {
		return api.Fail(ctx, http.StatusUnauthorized, api.CodeUnauthorized, msg)
	}

	if _, err := facades.Auth(ctx).Login(&user); err != nil {
		return api.Fail(ctx, http.StatusInternalServerError, api.CodeInternal, "Could not start a session.")
	}
	if facades.Hash().NeedsRehash(user.Password) {
		if rehashed, err := facades.Hash().Make(in.Password); err == nil {
			_, _ = facades.Orm().Query().Model(&user).Update("password", rehashed)
		}
	}
	now := carbon.NewDateTime(carbon.Now())
	_, _ = facades.Orm().Query().Model(&user).Update("last_login_at", now)
	user.LastLoginAt = now

	c.audit.Record(ctx, services.AuditEntry{Action: "auth.login", ActorID: user.ID, SubjectType: "user", SubjectID: user.ID})
	return c.session(ctx, &user)
}

func (c *AuthController) Logout(ctx http.Context) http.Response {
	if _, ok := middleware.BearerToken(ctx); ok {
		return noSessionForTokens(ctx)
	}
	user := middleware.CurrentUser(ctx)
	if err := facades.Auth(ctx).Logout(); err != nil {
		return api.Fail(ctx, http.StatusInternalServerError, api.CodeInternal, "Could not end the session.")
	}
	if user != nil {
		c.audit.Record(ctx, services.AuditEntry{Action: "auth.logout", ActorID: user.ID, SubjectType: "user", SubjectID: user.ID})
	}
	return api.Data(ctx, http.StatusOK, http.Json{"csrf_token": ctx.Request().Session().Token()})
}

func (c *AuthController) Me(ctx http.Context) http.Response {
	return c.session(ctx, middleware.CurrentUser(ctx))
}

// session is the payload the SPA bootstraps from: user, roles, permissions,
// and the (possibly rotated) CSRF token.
func (c *AuthController) session(ctx http.Context, user *models.User) http.Response {
	perms, err := c.authz.Permissions(user.ID)
	if err != nil {
		return api.Fail(ctx, http.StatusInternalServerError, api.CodeInternal, "Could not load permissions.")
	}
	csrf := ""
	if _, isToken := ctx.Value(api.TokenKey).(string); isToken {
		perms, _ = ctx.Value(api.PermissionsKey).([]string) // what this token may do
	} else {
		csrf = ctx.Request().Session().Token()
	}
	roles, err := c.authz.Roles(user.ID)
	if err != nil {
		return api.Fail(ctx, http.StatusInternalServerError, api.CodeInternal, "Could not load roles.")
	}
	return api.Data(ctx, http.StatusOK, http.Json{
		"user": http.Json{
			"id":            user.ID,
			"name":          user.Name,
			"email":         user.Email,
			"timezone":      user.Timezone,
			"preferences":   user.Preferences,
			"last_login_at": user.LastLoginAt,
		},
		"roles":       roles,
		"permissions": perms,
		"account":     services.MyAccount(user.ID),
		"csrf_token":  csrf,
	})
}
