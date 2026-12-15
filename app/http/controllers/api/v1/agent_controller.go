package v1

import (
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/services"
)

// AgentController serves remote nodes. These routes have their own
// authentication (enrollment token, then a signed challenge per connection,
// then signed file links) and never use browser sessions.
type AgentController struct{}

func NewAgentController() *AgentController { return &AgentController{} }

func (c *AgentController) Enroll(ctx http.Context) http.Response {
	var in services.EnrollRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	ip := api.ClientIP(ctx)
	id, err := services.Nodes().Enroll(in, ip)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, http.Json{"server_id": id})
}

func (c *AgentController) Connect(ctx http.Context) http.Response {
	services.Nodes().Serve(ctx.Response().Writer(), ctx.Request().Origin())
	return nil
}

func (c *AgentController) File(ctx http.Context) http.Response {
	q := ctx.Request()
	path := q.Query("path")
	if err := services.Nodes().VerifyFile(q.Query("server"), path, q.Query("exp"), q.Query("sig")); err != nil {
		return api.Fail(ctx, http.StatusForbidden, api.CodeForbidden, "This file link isn't valid.")
	}
	return ctx.Response().File(path)
}

// ---- management (browser, servers.manage)

func (c *AgentController) CreateToken(ctx http.Context) http.Response {
	token, exp, err := services.Nodes().CreateEnrollmentToken(userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, http.Json{"token": token, "expires_at": exp.Format(time.RFC3339),
		"install_script_url": services.AgentInstallScriptURL(), "version": services.PanelRelease()})
}

// UpdateServer installs this panel's release on a remote server's agent.
func (c *AgentController) UpdateServer(ctx http.Context) http.Response {
	v, err := services.Nodes().UpdateAgent(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusAccepted, http.Json{"version": v})
}

func (c *AgentController) RemoveServer(ctx http.Context) http.Response {
	if err := services.Nodes().Remove(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

// EditServer renames a server and sets its description.
func (c *AgentController) EditServer(ctx http.Context) http.Response {
	var in services.ServerEdit
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if err := services.Nodes().Edit(ctx.Request().Route("id"), in); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"saved": true})
}
