package v1

import (
	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/services"
)

// AccountsController manages user accounts and plans (owner only), and
// tells every user about their own plan.
type AccountsController struct{ audit *services.AuditService }

func NewAccountsController() *AccountsController {
	return &AccountsController{audit: services.NewAuditService()}
}

// Mine is the signed-in user's plan, expiry and usage.
func (c *AccountsController) Mine(ctx http.Context) http.Response {
	return api.Data(ctx, http.StatusOK, services.MyAccount(userID(ctx)))
}

func (c *AccountsController) Index(ctx http.Context) http.Response {
	list, err := services.ListAccounts()
	if err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, list, nil)
}

func (c *AccountsController) Show(ctx http.Context) http.Response {
	row, err := services.FindAccount(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, row)
}

func (c *AccountsController) Store(ctx http.Context) http.Response {
	var in services.AccountInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	user, err := services.CreateAccount(in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "account.created", SubjectType: "user", SubjectID: user.ID,
		Changes: map[string]any{"email": in.Email, "role": in.Role, "plan_id": in.PlanID}})
	row, err := services.FindAccount(user.ID)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, row)
}

func (c *AccountsController) Update(ctx http.Context) http.Response {
	var in services.AccountInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	id := ctx.Request().Route("id")
	if err := services.UpdateAccount(id, in, userID(ctx)); err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "account.updated", SubjectType: "user", SubjectID: id,
		Changes: map[string]any{"email": in.Email, "role": in.Role, "plan_id": in.PlanID, "expires_at": in.ExpiresAt,
			"disabled": in.Disabled, "password_changed": in.Password != ""}})
	row, err := services.FindAccount(id)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, row)
}

type renewRequest struct {
	Days int `json:"days"`
}

func (c *AccountsController) Renew(ctx http.Context) http.Response {
	var in renewRequest
	_ = ctx.Request().Bind(&in)
	id := ctx.Request().Route("id")
	exp, err := services.RenewAccount(id, in.Days)
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "account.renewed", SubjectType: "user", SubjectID: id,
		Changes: map[string]any{"expires_at": exp}})
	return api.Data(ctx, http.StatusOK, http.Json{"expires_at": exp})
}

func (c *AccountsController) Destroy(ctx http.Context) http.Response {
	id := ctx.Request().Route("id")
	if err := services.DeleteAccount(id, userID(ctx)); err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "account.deleted", SubjectType: "user", SubjectID: id})
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

// ---- plans

func (c *AccountsController) Plans(ctx http.Context) http.Response {
	list, err := services.ListPlans()
	if err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, list, nil)
}

func (c *AccountsController) SavePlan(ctx http.Context) http.Response {
	var in services.PlanInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	p, err := services.SavePlan(ctx.Request().Route("id"), in)
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "plan.saved", SubjectType: "plan", SubjectID: p.ID,
		Changes: map[string]any{"plan": in}})
	return api.Data(ctx, http.StatusOK, p)
}

func (c *AccountsController) DeletePlan(ctx http.Context) http.Response {
	if err := services.DeletePlan(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}
