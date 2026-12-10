package v1

import (
	"errors"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/http/middleware"
	"streamly/app/services"
)

// fail maps service errors to the API envelope.
func fail(ctx http.Context, err error) http.Response {
	var ve *services.ValidationError
	var ce *services.ConflictError
	switch {
	case errors.As(err, &ve):
		return api.FailFields(ctx, http.StatusUnprocessableEntity, api.CodeValidation, "Please correct the highlighted fields.", ve.Fields)
	case errors.Is(err, services.ErrNotFound):
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Not found.")
	case errors.As(err, &ce):
		return api.Fail(ctx, http.StatusConflict, api.CodeConflict, ce.Message)
	default:
		return api.Fail(ctx, http.StatusInternalServerError, api.CodeInternal, "Something went wrong. Check the server log for details.")
	}
}

func bind(ctx http.Context, dst any) (http.Response, bool) {
	if err := ctx.Request().Bind(dst); err != nil {
		return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "The request body isn't valid JSON."), false
	}
	return nil, true
}

func userID(ctx http.Context) string {
	if u := middleware.CurrentUser(ctx); u != nil {
		return u.ID
	}
	return ""
}

// account is the account the request acts for.
func account(ctx http.Context) services.Account {
	return middleware.CurrentAccount(ctx)
}
