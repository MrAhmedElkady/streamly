package v1

import (
	"net"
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
	ip, _, _ := net.SplitHostPort(ctx.Request().Origin().RemoteAddr)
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
	return api.Data(ctx, http.StatusCreated, http.Json{"token": token, "expires_at": exp.Format(time.RFC3339)})
}

func (c *AgentController) RemoveServer(ctx http.Context) http.Response {
	if err := services.Nodes().Remove(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}
