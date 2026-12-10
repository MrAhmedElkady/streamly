package v1

import (
	"context"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/http/middleware"
	"streamly/app/services"
)

// ServerController: the owner's server settings — address (domain, HTTPS,
// port) applied by root like updates, and email (SMTP).
type ServerController struct{ audit *services.AuditService }

func NewServerController() *ServerController {
	return &ServerController{audit: services.NewAuditService()}
}

func (c *ServerController) Show(ctx http.Context) http.Response {
	return api.Data(ctx, http.StatusOK, http.Json{"address": services.CurrentAddress(), "mail": services.MailInfo()})
}

func (c *ServerController) SetAddress(ctx http.Context) http.Response {
	var in services.AddressInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	check, err := services.RequestAddress(cctx, in)
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "server.address_requested", SubjectType: "server",
		Changes: map[string]any{"domain": in.Domain, "port": in.Port}})
	return api.Data(ctx, http.StatusAccepted, check)
}

func (c *ServerController) SetMail(ctx http.Context) http.Response {
	var in services.MailSettings
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if err := services.SaveMailSettings(in, userID(ctx)); err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "server.mail_saved", SubjectType: "server",
		Changes: map[string]any{"host": in.Host, "port": in.Port, "from": in.FromAddress, "password_changed": in.Password != ""}})
	return api.Data(ctx, http.StatusOK, services.MailInfo())
}

func (c *ServerController) TestMail(ctx http.Context) http.Response {
	u := middleware.CurrentUser(ctx)
	if err := services.SendTestMail(u.Email); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"sent_to": u.Email})
}
