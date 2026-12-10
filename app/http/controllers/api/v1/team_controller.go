package v1

import (
	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/services"
)

// TeamController: the members of the signed-in user's account.
type TeamController struct{ audit *services.AuditService }

func NewTeamController() *TeamController { return &TeamController{audit: services.NewAuditService()} }

func perms(ctx http.Context) []string {
	p, _ := ctx.Value(api.PermissionsKey).([]string)
	return p
}

func (c *TeamController) Index(ctx http.Context) http.Response {
	acc := account(ctx)
	members, err := services.TeamMembers(acc)
	if err != nil {
		return fail(ctx, err)
	}
	my := services.MyAccount(userID(ctx))
	return api.List(ctx, members, map[string]any{"roles": services.TeamRoles(acc, perms(ctx)), "account_name": my["account_name"],
		"usage": my["usage"], "plan": my["plan"]})
}

func (c *TeamController) Store(ctx http.Context) http.Response {
	var in services.AccountInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	u, err := services.AddTeamMember(account(ctx), perms(ctx), in)
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "team.member_added", SubjectType: "user", SubjectID: u.ID,
		Changes: map[string]any{"email": in.Email, "role": in.Role}})
	return api.Data(ctx, http.StatusCreated, u)
}

func (c *TeamController) Update(ctx http.Context) http.Response {
	var in services.AccountInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	id := ctx.Request().Route("id")
	if err := services.UpdateTeamMember(account(ctx), perms(ctx), id, in); err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "team.member_updated", SubjectType: "user", SubjectID: id,
		Changes: map[string]any{"role": in.Role, "disabled": in.Disabled, "password_changed": in.Password != ""}})
	return api.Data(ctx, http.StatusOK, http.Json{"updated": true})
}

func (c *TeamController) Destroy(ctx http.Context) http.Response {
	id := ctx.Request().Route("id")
	if err := services.RemoveTeamMember(account(ctx), id); err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "team.member_removed", SubjectType: "user", SubjectID: id})
	return api.Data(ctx, http.StatusOK, http.Json{"removed": true})
}
