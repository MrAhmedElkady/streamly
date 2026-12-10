package services

import (
	"strings"

	"streamly/app/facades"
)

// SystemBotToken is the token of the Streamly Telegram bot this server runs
// (STREAMLY_TELEGRAM_BOT_TOKEN), or "" when none is set up. Notification
// channels without a bot token of their own send through it.
func SystemBotToken() string {
	return strings.TrimSpace(facades.Config().Env("STREAMLY_TELEGRAM_BOT_TOKEN", "").(string))
}

func SystemBotConfigured() bool { return SystemBotToken() != "" }
