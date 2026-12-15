package routes

import (
	"time"

	"github.com/goravel/framework/contracts/route"
	frameworkmiddleware "github.com/goravel/framework/http/middleware"
	sessionmiddleware "github.com/goravel/framework/session/middleware"

	v1 "streamly/app/http/controllers/api/v1"
	"streamly/app/http/middleware"
)

func Web() {
	Api()
	Agents()
	Realtime()
	Mcp()
	Migration()
	Spa()
}

// Mcp is the Model Context Protocol endpoint for AI agents, and the public
// OpenAPI document. MCP authenticates with an API token itself.
func Mcp() {
	mcp := v1.NewMcpController()
	r := routeFacade()
	r.Middleware(middleware.RequestID(), middleware.RequireDependencies(), frameworkmiddleware.Throttle("api")).Post("/mcp", mcp.Post)
	r.Middleware(middleware.RequestID()).Get("/mcp", mcp.Get)
	r.Middleware(middleware.RequestID()).Get("/api/openapi.json", v1.OpenAPI)
}

// Migration answers another Streamly server copying this one. Requests are
// signed with a migration key and answers encrypted (no session).
func Migration() {
	mig := v1.NewMigrationController()
	r := routeFacade().Middleware(middleware.RequestID(), middleware.RequireDependencies(), frameworkmiddleware.Throttle("api"))
	r.Get("/api/migration/v1/hello", mig.Hello)
	r.Get("/api/migration/v1/backup", mig.Backup)
	r.Get("/api/migration/v1/playlists/{id}", mig.Playlist)
}

// Api registers /api/v1. Every route runs with a session and CSRF protection
// (safe methods pass through and receive the token in X-CSRF-TOKEN).
func Api() {
	auth := v1.NewAuthController()
	system := v1.NewSystemController()
	catalog := v1.NewCatalogController()
	sources := v1.NewSourceController()
	destinations := v1.NewDestinationController()
	broadcasts := v1.NewBroadcastController()
	mediaCtl := v1.NewMediaController()
	overlays := v1.NewOverlayController()
	playlists := v1.NewPlaylistController()
	ops := v1.NewOperationsController()
	analytics := v1.NewAnalyticsController()
	settings := v1.NewSettingsController()
	agents := v1.NewAgentController()
	accounts := v1.NewAccountsController()
	tokens := v1.NewTokenController()
	tg := v1.NewTelegramController()
	team := v1.NewTeamController()
	server := v1.NewServerController()
	backups := v1.NewBackupController()
	migration := v1.NewMigrationController()

	router := routeFacade()
	metrics := v1.NewMetricsController()
	router.Get("/api/health", system.Health) // kept for existing monitors; same as ready
	router.Get("/api/health/live", metrics.Live)
	router.Get("/api/health/ready", metrics.Ready)
	router.Get("/metrics", metrics.Metrics)

	can := middleware.Can
	owns := middleware.Owns

	router.Prefix("api/v1").
		Middleware(
			middleware.RequestID(),
			middleware.SecurityHeaders(),
			middleware.Deadline(60*time.Second),
			middleware.RequireDependencies(),
			frameworkmiddleware.Throttle("api"),
			middleware.SkipForTokens(sessionmiddleware.StartSession()),
			middleware.SkipForTokens(frameworkmiddleware.VerifyCsrfToken()),
		).
		Group(func(r route.Router) {
			r.Get("auth/csrf", auth.Csrf)
			r.Middleware(frameworkmiddleware.Throttle("login")).Post("auth/login", auth.Login)

			r.Middleware(middleware.Authenticate()).Group(func(r route.Router) {
				r.Get("auth/me", auth.Me)
				r.Post("auth/logout", auth.Logout)
				r.Get("system/info", system.Info)
				r.Get("account", accounts.Mine)
				r.Middleware(can("team.manage")).Get("team", team.Index)
				r.Middleware(can("team.manage")).Post("team", team.Store)
				r.Middleware(can("team.manage")).Put("team/{id}", team.Update)
				r.Middleware(can("team.manage")).Delete("team/{id}", team.Destroy)
				r.Middleware(can("notifications.manage")).Get("telegram", tg.Show)
				r.Middleware(can("settings.manage")).Put("telegram/bot", tg.SetBot)
				r.Middleware(can("notifications.manage")).Post("telegram/link", tg.Link)
				r.Middleware(can("notifications.manage")).Delete("telegram/links/{id}", tg.Unlink)
				r.Middleware(can("api_tokens.manage")).Get("api-tokens", tokens.Index)
				r.Middleware(can("api_tokens.manage")).Post("api-tokens", tokens.Store)
				r.Middleware(can("api_tokens.manage")).Delete("api-tokens/{id}", tokens.Destroy)
				r.Middleware(can("users.manage")).Get("accounts", accounts.Index)
				r.Middleware(can("users.manage")).Post("accounts", accounts.Store)
				r.Middleware(can("users.manage")).Get("accounts/{id}", accounts.Show)
				r.Middleware(can("users.manage")).Put("accounts/{id}", accounts.Update)
				r.Middleware(can("users.manage")).Post("accounts/{id}/renew", accounts.Renew)
				r.Middleware(can("users.manage")).Delete("accounts/{id}", accounts.Destroy)
				r.Middleware(can("users.manage")).Get("plans", accounts.Plans)
				r.Middleware(can("users.manage")).Post("plans", accounts.SavePlan)
				r.Middleware(can("users.manage")).Put("plans/{id}", accounts.SavePlan)
				r.Middleware(can("users.manage")).Delete("plans/{id}", accounts.DeletePlan)
				r.Middleware(can("system.update")).Get("system/update", system.Update)
				r.Middleware(can("system.update")).Post("system/update", system.RequestUpdate)
				r.Middleware(can("system.update")).Get("system/server", server.Show)
				r.Middleware(can("system.update")).Post("system/backup/export", backups.Export)
				r.Middleware(can("system.update")).Post("system/backup/check", backups.Check)
				r.Middleware(can("system.update")).Post("system/backup/restore", backups.Restore)
				r.Middleware(can("system.update")).Get("system/backup/restore", backups.Status)
				r.Middleware(can("system.update")).Post("system/migration/key", migration.CreateKey)
				r.Middleware(can("system.update")).Post("system/migration/connect", migration.Connect)
				r.Middleware(can("system.update")).Post("system/migration", migration.Start)
				r.Middleware(can("system.update")).Get("system/migration", migration.Status)
				r.Middleware(can("system.update")).Put("system/server/address", server.SetAddress)
				r.Middleware(can("system.update")).Put("system/server/mail", server.SetMail)
				r.Middleware(can("system.update")).Post("system/server/mail/test", server.TestMail)
				r.Middleware(can("servers.view")).Get("system/capabilities", catalog.Capabilities)
				r.Get("encoding-profiles", catalog.EncodingProfiles)

				r.Middleware(can("sources.view")).Get("sources", sources.Index)
				r.Middleware(can("sources.view"), owns("sources")).Get("sources/{id}", sources.Show)
				r.Middleware(can("sources.manage")).Post("sources", sources.Store)
				r.Middleware(can("sources.manage")).Post("sources/m3u", sources.ReadM3U)
				r.Middleware(can("sources.manage")).Post("sources/import", sources.ImportChannels)
				r.Middleware(can("sources.view")).Get("iptv-playlists", playlists.Index)
				r.Middleware(can("sources.manage")).Post("iptv-playlists", playlists.Store)
				r.Middleware(can("sources.view"), owns("iptv_playlists")).Get("iptv-playlists/{id}", playlists.Show)
				r.Middleware(can("sources.view"), owns("iptv_playlists")).Get("iptv-playlists/{id}/channels", playlists.Channels)
				r.Middleware(can("sources.manage"), owns("iptv_playlists")).Get("iptv-playlists/{id}/channels/{index}/url", playlists.ChannelURL)
				r.Middleware(can("sources.view"), owns("iptv_playlists")).Get("iptv-playlists/{id}/channels/{index}/preview/{file}", playlists.ChannelPreview)
				r.Middleware(can("sources.view"), owns("iptv_playlists")).Delete("iptv-playlists/{id}/channels/{index}/preview", playlists.StopChannelPreview)
				r.Middleware(can("sources.manage"), owns("iptv_playlists")).Post("iptv-playlists/{id}/refresh", playlists.Refresh)
				r.Middleware(can("sources.manage"), owns("iptv_playlists")).Post("iptv-playlists/{id}/import", playlists.Import)
				r.Middleware(can("sources.manage"), owns("iptv_playlists")).Delete("iptv-playlists/{id}", playlists.Destroy)
				r.Middleware(can("sources.manage"), owns("sources")).Put("sources/{id}", sources.Update)
				r.Middleware(can("sources.manage"), owns("sources")).Delete("sources/{id}", sources.Destroy)
				r.Middleware(can("sources.view"), owns("sources")).Post("sources/{id}/probe", sources.Probe)
				r.Middleware(can("sources.view"), owns("sources")).Get("sources/{id}/preview/{file}", sources.Preview)
				r.Middleware(can("sources.view"), owns("sources")).Delete("sources/{id}/preview", sources.StopPreview)
				r.Middleware(can("sources.view"), owns("sources")).Get("sources/{id}/frame", sources.Frame)

				r.Middleware(can("destinations.view")).Get("destination-platforms", destinations.Platforms)
				r.Middleware(can("destinations.view")).Get("destinations", destinations.Index)
				r.Middleware(can("destinations.view"), owns("destinations")).Get("destinations/{id}", destinations.Show)
				r.Middleware(can("destinations.manage")).Post("destinations", destinations.Store)
				r.Middleware(can("destinations.manage"), owns("destinations")).Put("destinations/{id}", destinations.Update)
				r.Middleware(can("destinations.manage"), owns("destinations")).Delete("destinations/{id}", destinations.Destroy)
				r.Middleware(can("destinations.manage"), owns("destinations")).Post("destinations/{id}/test", destinations.Test)
				r.Middleware(can("destinations.view"), owns("destinations")).Get("destinations/{id}/history", destinations.History)

				r.Middleware(can("media.view")).Get("media", mediaCtl.Index)
				r.Middleware(can("media.view"), owns("media_assets")).Get("media/{id}", mediaCtl.Show)
				r.Middleware(can("media.view"), owns("media_assets")).Get("media/{id}/file", mediaCtl.File)
				r.Middleware(can("media.view"), owns("media_assets")).Get("media/{id}/thumbnail", mediaCtl.Thumbnail)
				r.Middleware(can("media.manage"), owns("media_assets")).Put("media/{id}", mediaCtl.Update)
				r.Middleware(can("media.manage"), owns("media_assets")).Delete("media/{id}", mediaCtl.Destroy)
				r.Middleware(can("media.manage")).Post("media-uploads", mediaCtl.BeginUpload)
				r.Middleware(can("media.manage")).Get("media-uploads/{upload}", mediaCtl.UploadStatus)
				r.Middleware(can("media.manage")).Put("media-uploads/{upload}", mediaCtl.Chunk)
				r.Middleware(can("media.manage")).Post("media-uploads/{upload}/complete", mediaCtl.CompleteUpload)
				r.Middleware(can("media.view")).Get("media-folders", mediaCtl.Folders)
				r.Middleware(can("media.manage")).Post("media-folders", mediaCtl.CreateFolder)
				r.Middleware(can("media.manage"), owns("media_folders")).Put("media-folders/{id}", mediaCtl.RenameFolder)
				r.Middleware(can("media.manage"), owns("media_folders")).Delete("media-folders/{id}", mediaCtl.DeleteFolder)
				r.Get("fonts", mediaCtl.Fonts)
				r.Get("fonts/{id}/file", mediaCtl.FontFile)

				r.Middleware(can("overlays.view")).Get("overlay-templates", overlays.Index)
				r.Middleware(can("overlays.view"), owns("overlay_templates")).Get("overlay-templates/{id}", overlays.Show)
				r.Middleware(can("overlays.manage")).Post("overlay-templates", overlays.Store)
				r.Middleware(can("overlays.manage"), owns("overlay_templates")).Put("overlay-templates/{id}", overlays.Update)
				r.Middleware(can("overlays.manage"), owns("overlay_templates")).Delete("overlay-templates/{id}", overlays.Destroy)
				r.Middleware(can("overlays.manage"), owns("overlay_templates")).Post("overlay-templates/{id}/duplicate", overlays.Duplicate)
				r.Middleware(can("overlays.view")).Post("overlay-preview", overlays.Preview)
				r.Middleware(can("sources.view"), owns("sources")).Get("sources/{id}/snapshot", overlays.SourceSnapshot)

				r.Middleware(can("servers.view")).Get("servers", ops.Servers)
				r.Middleware(can("servers.view")).Get("servers/{id}/metrics", ops.ServerMetrics)
				r.Middleware(can("servers.manage")).Post("servers/enrollment-tokens", agents.CreateToken)
				r.Middleware(can("servers.manage")).Delete("servers/{id}", agents.RemoveServer)
				r.Middleware(can("servers.manage")).Patch("servers/{id}", agents.EditServer)
				r.Middleware(can("servers.manage")).Post("servers/{id}/update", agents.UpdateServer)
				r.Middleware(can("broadcasts.view")).Get("events/recent", ops.RecentEvents)
				r.Middleware(can("broadcasts.view")).Get("schedules", ops.Schedules)
				r.Middleware(can("broadcasts.view")).Get("schedules/calendar", ops.Calendar)
				r.Middleware(can("schedules.manage")).Post("schedules", ops.SaveSchedule)
				r.Middleware(can("schedules.manage"), owns("broadcast_schedules")).Put("schedules/{id}", ops.SaveSchedule)
				r.Middleware(can("schedules.manage"), owns("broadcast_schedules")).Delete("schedules/{id}", ops.DeleteSchedule)
				r.Get("notifications", ops.Notifications)
				r.Post("notifications/{id}/read", ops.MarkRead)
				r.Middleware(can("notifications.manage")).Get("notification-channels", ops.Channels)
				r.Middleware(can("notifications.manage")).Post("notification-channels", ops.SaveChannel)
				r.Middleware(can("notifications.manage")).Put("notification-channels/{id}", ops.SaveChannel)
				r.Middleware(can("notifications.manage")).Delete("notification-channels/{id}", ops.DeleteChannel)
				r.Middleware(can("notifications.manage")).Post("notification-channels/{id}/test", ops.TestChannel)

				r.Middleware(can("analytics.view")).Get("analytics", analytics.Summary)
				r.Middleware(can("analytics.view")).Get("analytics/runs.csv", analytics.ExportRuns)
				r.Get("settings", settings.Index)
				r.Middleware(can("settings.manage")).Put("settings/{key}", settings.Update)
				r.Middleware(can("broadcasts.view")).Get("broadcasts-export", settings.Export)
				r.Middleware(can("broadcasts.manage")).Post("broadcasts-import", settings.Import)

				r.Middleware(can("broadcasts.view")).Get("broadcasts", broadcasts.Index)
				r.Middleware(can("broadcasts.view"), owns("broadcasts")).Get("broadcasts/{id}", broadcasts.Show)
				r.Middleware(can("broadcasts.view"), owns("broadcasts")).Get("broadcasts/{id}/runs", broadcasts.Runs)
				r.Middleware(can("broadcasts.view"), owns("broadcasts")).Get("broadcasts/{id}/events", broadcasts.Events)
				r.Middleware(can("broadcasts.view"), owns("broadcasts")).Get("broadcasts/{id}/logs", broadcasts.Logs)
				r.Middleware(can("broadcasts.view"), owns("broadcasts")).Get("broadcasts/{id}/logs/download", broadcasts.DownloadLog)
				r.Middleware(can("broadcasts.view"), owns("broadcasts")).Get("broadcasts/{id}/statistics", broadcasts.Statistics)
				r.Middleware(can("broadcasts.manage")).Post("broadcasts", broadcasts.Store)
				r.Middleware(can("broadcasts.manage"), owns("broadcasts")).Put("broadcasts/{id}", broadcasts.Update)
				r.Middleware(can("broadcasts.manage"), owns("broadcasts")).Delete("broadcasts/{id}", broadcasts.Destroy)
				r.Middleware(can("broadcasts.manage"), owns("broadcasts")).Post("broadcasts/{id}/duplicate", broadcasts.Duplicate)
				r.Middleware(can("broadcasts.control"), owns("broadcasts")).Post("broadcasts/{id}/start", broadcasts.Start)
				r.Middleware(can("broadcasts.control"), owns("broadcasts")).Post("broadcasts/{id}/stop", broadcasts.Stop)
				r.Middleware(can("broadcasts.control"), owns("broadcasts")).Post("broadcasts/{id}/restart", broadcasts.Restart)
				r.Middleware(can("broadcasts.control"), owns("broadcasts")).Post("broadcasts/{id}/adjust", broadcasts.Adjust)
				r.Middleware(can("broadcasts.view"), owns("broadcasts")).Get("broadcasts/{id}/overlay-text", broadcasts.LiveTexts)
				r.Middleware(can("broadcasts.control"), owns("broadcasts")).Put("broadcasts/{id}/overlay-text", broadcasts.SetLiveText)
			})
		})
}

// Agents is the remote-node API: no sessions or CSRF; each route has its own
// authentication. Enrollment is rate limited.
func Agents() {
	agents := v1.NewAgentController()
	r := routeFacade()
	r.Middleware(middleware.RequestID(), middleware.RequireDependencies(), frameworkmiddleware.Throttle("login")).Post("/agent/v1/enroll", agents.Enroll)
	r.Middleware(middleware.RequestID()).Get("/agent/v1/connect", agents.Connect)
	r.Middleware(middleware.RequestID(), middleware.RequireDependencies(), frameworkmiddleware.Throttle("api")).Get("/agent/v1/files", agents.File)
}

// Realtime is the WebSocket endpoint: session-authenticated, no deadline.
func Realtime() {
	ws := v1.NewRealtimeController()
	routeFacade().
		Middleware(middleware.RequestID(), middleware.RequireDependencies(), middleware.SkipForTokens(sessionmiddleware.StartSession()), middleware.Authenticate()).
		Get("/ws", ws.Connect)
}
