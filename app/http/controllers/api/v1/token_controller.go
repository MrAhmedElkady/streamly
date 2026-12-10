package v1

import (
	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/services"
)

// TokenController manages the signed-in user's API tokens. Tokens themselves
// can never reach it (api_tokens.manage is never granted to a token).
type TokenController struct{ audit *services.AuditService }

func NewTokenController() *TokenController {
	return &TokenController{audit: services.NewAuditService()}
}

func (c *TokenController) Index(ctx http.Context) http.Response {
	list, err := services.ListTokens(userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, list, nil)
}

// Store creates a token. The response is the only time the secret is shown.
func (c *TokenController) Store(ctx http.Context) http.Response {
	var in services.TokenInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	t, secret, err := services.CreateToken(userID(ctx), in)
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "api_token.created", SubjectType: "api_token", SubjectID: t.ID,
		Changes: map[string]any{"name": t.Name, "abilities": t.Abilities, "expires_at": t.ExpiresAt}})
	return api.Data(ctx, http.StatusCreated, http.Json{"token": t, "secret": secret})
}

func (c *TokenController) Destroy(ctx http.Context) http.Response {
	id := ctx.Request().Route("id")
	if err := services.RevokeToken(userID(ctx), id); err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "api_token.revoked", SubjectType: "api_token", SubjectID: id})
	return api.Data(ctx, http.StatusOK, http.Json{"revoked": true})
}
