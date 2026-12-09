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
	Spa()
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

	router := routeFacade()
	metrics := v1.NewMetricsController()
	router.Get("/api/health", system.Health) // kept for existing monitors; same as ready
	router.Get("/api/health/live", metrics.Live)
	router.Get("/api/health/ready", metrics.Ready)
	router.Get("/metrics", metrics.Metrics)

	can := middleware.Can

	router.Prefix("api/v1").
		Middleware(
			middleware.RequestID(),
			middleware.SecurityHeaders(),
			middleware.Deadline(60*time.Second),
			middleware.RequireDependencies(),
			frameworkmiddleware.Throttle("api"),
			sessionmiddleware.StartSession(),
			frameworkmiddleware.VerifyCsrfToken(),
		).
		Group(func(r route.Router) {
			r.Get("auth/csrf", auth.Csrf)
			r.Middleware(frameworkmiddleware.Throttle("login")).Post("auth/login", auth.Login)

			r.Middleware(middleware.Authenticate()).Group(func(r route.Router) {
				r.Get("auth/me", auth.Me)
				r.Post("auth/logout", auth.Logout)
				r.Get("system/info", system.Info)
				r.Middleware(can("system.update")).Get("system/update", system.Update)
				r.Middleware(can("system.update")).Post("system/update", system.RequestUpdate)
				r.Middleware(can("servers.view")).Get("system/capabilities", catalog.Capabilities)
				r.Get("encoding-profiles", catalog.EncodingProfiles)

				r.Middleware(can("sources.view")).Get("sources", sources.Index)
				r.Middleware(can("sources.view")).Get("sources/{id}", sources.Show)
				r.Middleware(can("sources.manage")).Post("sources", sources.Store)
				r.Middleware(can("sources.manage")).Post("sources/m3u", sources.ReadM3U)
				r.Middleware(can("sources.manage")).Post("sources/import", sources.ImportChannels)
				r.Middleware(can("sources.view")).Get("iptv-playlists", playlists.Index)
				r.Middleware(can("sources.manage")).Post("iptv-playlists", playlists.Store)
				r.Middleware(can("sources.view")).Get("iptv-playlists/{id}", playlists.Show)
				r.Middleware(can("sources.view")).Get("iptv-playlists/{id}/channels", playlists.Channels)
				r.Middleware(can("sources.manage")).Get("iptv-playlists/{id}/channels/{index}/url", playlists.ChannelURL)
				r.Middleware(can("sources.view")).Get("iptv-playlists/{id}/channels/{index}/preview/{file}", playlists.ChannelPreview)
				r.Middleware(can("sources.view")).Delete("iptv-playlists/{id}/channels/{index}/preview", playlists.StopChannelPreview)
				r.Middleware(can("sources.manage")).Post("iptv-playlists/{id}/refresh", playlists.Refresh)
				r.Middleware(can("sources.manage")).Post("iptv-playlists/{id}/import", playlists.Import)
				r.Middleware(can("sources.manage")).Delete("iptv-playlists/{id}", playlists.Destroy)
				r.Middleware(can("sources.manage")).Put("sources/{id}", sources.Update)
				r.Middleware(can("sources.manage")).Delete("sources/{id}", sources.Destroy)
				r.Middleware(can("sources.view")).Post("sources/{id}/probe", sources.Probe)
				r.Middleware(can("sources.view")).Get("sources/{id}/preview/{file}", sources.Preview)
				r.Middleware(can("sources.view")).Delete("sources/{id}/preview", sources.StopPreview)
				r.Middleware(can("sources.view")).Get("sources/{id}/frame", sources.Frame)

				r.Middleware(can("destinations.view")).Get("destination-platforms", destinations.Platforms)
				r.Middleware(can("destinations.view")).Get("destinations", destinations.Index)
				r.Middleware(can("destinations.view")).Get("destinations/{id}", destinations.Show)
				r.Middleware(can("destinations.manage")).Post("destinations", destinations.Store)
				r.Middleware(can("destinations.manage")).Put("destinations/{id}", destinations.Update)
				r.Middleware(can("destinations.manage")).Delete("destinations/{id}", destinations.Destroy)
				r.Middleware(can("destinations.manage")).Post("destinations/{id}/test", destinations.Test)
				r.Middleware(can("destinations.view")).Get("destinations/{id}/history", destinations.History)

				r.Middleware(can("media.view")).Get("media", mediaCtl.Index)
				r.Middleware(can("media.view")).Get("media/{id}", mediaCtl.Show)
				r.Middleware(can("media.view")).Get("media/{id}/file", mediaCtl.File)
				r.Middleware(can("media.view")).Get("media/{id}/thumbnail", mediaCtl.Thumbnail)
				r.Middleware(can("media.manage")).Put("media/{id}", mediaCtl.Update)
				r.Middleware(can("media.manage")).Delete("media/{id}", mediaCtl.Destroy)
				r.Middleware(can("media.manage")).Post("media-uploads", mediaCtl.BeginUpload)
				r.Middleware(can("media.manage")).Get("media-uploads/{upload}", mediaCtl.UploadStatus)
				r.Middleware(can("media.manage")).Put("media-uploads/{upload}", mediaCtl.Chunk)
				r.Middleware(can("media.manage")).Post("media-uploads/{upload}/complete", mediaCtl.CompleteUpload)
				r.Middleware(can("media.view")).Get("media-folders", mediaCtl.Folders)
				r.Middleware(can("media.manage")).Post("media-folders", mediaCtl.CreateFolder)
				r.Middleware(can("media.manage")).Put("media-folders/{id}", mediaCtl.RenameFolder)
				r.Middleware(can("media.manage")).Delete("media-folders/{id}", mediaCtl.DeleteFolder)
				r.Get("fonts", mediaCtl.Fonts)
				r.Get("fonts/{id}/file", mediaCtl.FontFile)

				r.Middleware(can("overlays.view")).Get("overlay-templates", overlays.Index)
				r.Middleware(can("overlays.view")).Get("overlay-templates/{id}", overlays.Show)
				r.Middleware(can("overlays.manage")).Post("overlay-templates", overlays.Store)
				r.Middleware(can("overlays.manage")).Put("overlay-templates/{id}", overlays.Update)
				r.Middleware(can("overlays.manage")).Delete("overlay-templates/{id}", overlays.Destroy)
				r.Middleware(can("overlays.manage")).Post("overlay-templates/{id}/duplicate", overlays.Duplicate)
				r.Middleware(can("overlays.view")).Post("overlay-preview", overlays.Preview)
				r.Middleware(can("sources.view")).Get("sources/{id}/snapshot", overlays.SourceSnapshot)

				r.Middleware(can("servers.view")).Get("servers", ops.Servers)
				r.Middleware(can("servers.view")).Get("servers/{id}/metrics", ops.ServerMetrics)
				r.Middleware(can("servers.manage")).Post("servers/enrollment-tokens", agents.CreateToken)
				r.Middleware(can("servers.manage")).Delete("servers/{id}", agents.RemoveServer)
				r.Middleware(can("broadcasts.view")).Get("events/recent", ops.RecentEvents)
				r.Middleware(can("broadcasts.view")).Get("schedules", ops.Schedules)
				r.Middleware(can("broadcasts.view")).Get("schedules/calendar", ops.Calendar)
				r.Middleware(can("schedules.manage")).Post("schedules", ops.SaveSchedule)
				r.Middleware(can("schedules.manage")).Put("schedules/{id}", ops.SaveSchedule)
				r.Middleware(can("schedules.manage")).Delete("schedules/{id}", ops.DeleteSchedule)
				r.Get("notifications", ops.Notifications)
				r.Post("notifications/{id}/read", ops.MarkRead)
				r.Middleware(can("settings.manage")).Get("notification-channels", ops.Channels)
				r.Middleware(can("settings.manage")).Post("notification-channels", ops.SaveChannel)
				r.Middleware(can("settings.manage")).Put("notification-channels/{id}", ops.SaveChannel)
				r.Middleware(can("settings.manage")).Delete("notification-channels/{id}", ops.DeleteChannel)
				r.Middleware(can("settings.manage")).Post("notification-channels/{id}/test", ops.TestChannel)

				r.Middleware(can("analytics.view")).Get("analytics", analytics.Summary)
				r.Middleware(can("analytics.view")).Get("analytics/runs.csv", analytics.ExportRuns)
				r.Get("settings", settings.Index)
				r.Middleware(can("settings.manage")).Put("settings/{key}", settings.Update)
				r.Middleware(can("broadcasts.view")).Get("broadcasts-export", settings.Export)
				r.Middleware(can("broadcasts.manage")).Post("broadcasts-import", settings.Import)

				r.Middleware(can("broadcasts.view")).Get("broadcasts", broadcasts.Index)
				r.Middleware(can("broadcasts.view")).Get("broadcasts/{id}", broadcasts.Show)
				r.Middleware(can("broadcasts.view")).Get("broadcasts/{id}/runs", broadcasts.Runs)
				r.Middleware(can("broadcasts.view")).Get("broadcasts/{id}/events", broadcasts.Events)
				r.Middleware(can("broadcasts.view")).Get("broadcasts/{id}/logs", broadcasts.Logs)
				r.Middleware(can("broadcasts.view")).Get("broadcasts/{id}/logs/download", broadcasts.DownloadLog)
				r.Middleware(can("broadcasts.view")).Get("broadcasts/{id}/statistics", broadcasts.Statistics)
				r.Middleware(can("broadcasts.manage")).Post("broadcasts", broadcasts.Store)
				r.Middleware(can("broadcasts.manage")).Put("broadcasts/{id}", broadcasts.Update)
				r.Middleware(can("broadcasts.manage")).Delete("broadcasts/{id}", broadcasts.Destroy)
				r.Middleware(can("broadcasts.manage")).Post("broadcasts/{id}/duplicate", broadcasts.Duplicate)
				r.Middleware(can("broadcasts.control")).Post("broadcasts/{id}/start", broadcasts.Start)
				r.Middleware(can("broadcasts.control")).Post("broadcasts/{id}/stop", broadcasts.Stop)
				r.Middleware(can("broadcasts.control")).Post("broadcasts/{id}/restart", broadcasts.Restart)
				r.Middleware(can("broadcasts.control")).Post("broadcasts/{id}/adjust", broadcasts.Adjust)
				r.Middleware(can("broadcasts.view")).Get("broadcasts/{id}/overlay-text", broadcasts.LiveTexts)
				r.Middleware(can("broadcasts.control")).Put("broadcasts/{id}/overlay-text", broadcasts.SetLiveText)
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
		Middleware(middleware.RequestID(), middleware.RequireDependencies(), sessionmiddleware.StartSession(), middleware.Authenticate()).
		Get("/ws", ws.Connect)
}
