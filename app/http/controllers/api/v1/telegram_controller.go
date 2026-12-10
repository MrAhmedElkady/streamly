package v1

import (
	"context"
	"net/url"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/authz"
	"streamly/app/http/api"
	"streamly/app/services"
)

// TelegramController: the Streamly bot's token (staff with settings.manage)
// and each user's linked chats.
type TelegramController struct{ audit *services.AuditService }

func NewTelegramController() *TelegramController {
	return &TelegramController{audit: services.NewAuditService()}
}

func (c *TelegramController) Show(ctx http.Context) http.Response {
	granted, _ := ctx.Value(api.PermissionsKey).([]string)
	return api.Data(ctx, http.StatusOK, http.Json{
		"configured": services.SystemBotConfigured(),
		"username":   services.BotUsername(),
		"can_manage": authz.Allows(granted, "settings.manage"),
		"links":      services.TelegramLinks(userID(ctx)),
	})
}

type botTokenRequest struct {
	Token string `json:"token"`
}

// SetBot sets (or, with an empty token, removes) the Streamly bot.
func (c *TelegramController) SetBot(ctx http.Context) http.Response {
	var in botTokenRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	username, err := services.SetBotToken(cctx, in.Token, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	action := "telegram.bot_set"
	if in.Token == "" {
		action = "telegram.bot_removed"
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: action, SubjectType: "telegram_bot", Changes: map[string]any{"username": username}})
	return api.Data(ctx, http.StatusOK, http.Json{"configured": in.Token != "", "username": username})
}

// Link returns a one-time code and the t.me link that uses it.
func (c *TelegramController) Link(ctx http.Context) http.Response {
	if !services.SystemBotConfigured() {
		return api.Fail(ctx, http.StatusConflict, api.CodeConflict, "The Streamly Telegram bot isn't set up yet. Ask the account owner to add its token.")
	}
	code, exp := services.CreateLinkCode(userID(ctx))
	link := ""
	if name := services.BotUsername(); name != "" {
		link = "https://t.me/" + url.PathEscape(name) + "?start=" + code
	}
	return api.Data(ctx, http.StatusCreated, http.Json{"code": code, "url": link, "expires_at": exp.UTC()})
}

func (c *TelegramController) Unlink(ctx http.Context) http.Response {
	if err := services.Unlink(userID(ctx), ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"unlinked": true})
}
