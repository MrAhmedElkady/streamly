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

	router := routeFacade()
	router.Get("/api/health", system.Health)

	can := middleware.Can

	router.Prefix("api/v1").
		Middleware(
			middleware.RequestID(),
			middleware.SecurityHeaders(),
			middleware.Deadline(60*time.Second),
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
				r.Middleware(can("servers.view")).Get("system/capabilities", catalog.Capabilities)
				r.Get("encoding-profiles", catalog.EncodingProfiles)

				r.Middleware(can("sources.view")).Get("sources", sources.Index)
				r.Middleware(can("sources.view")).Get("sources/{id}", sources.Show)
				r.Middleware(can("sources.manage")).Post("sources", sources.Store)
				r.Middleware(can("sources.manage")).Put("sources/{id}", sources.Update)
				r.Middleware(can("sources.manage")).Delete("sources/{id}", sources.Destroy)
				r.Middleware(can("sources.view")).Post("sources/{id}/probe", sources.Probe)

				r.Middleware(can("destinations.view")).Get("destination-platforms", destinations.Platforms)
				r.Middleware(can("destinations.view")).Get("destinations", destinations.Index)
				r.Middleware(can("destinations.view")).Get("destinations/{id}", destinations.Show)
				r.Middleware(can("destinations.manage")).Post("destinations", destinations.Store)
				r.Middleware(can("destinations.manage")).Put("destinations/{id}", destinations.Update)
				r.Middleware(can("destinations.manage")).Delete("destinations/{id}", destinations.Destroy)
				r.Middleware(can("destinations.manage")).Post("destinations/{id}/test", destinations.Test)
				r.Middleware(can("destinations.view")).Get("destinations/{id}/history", destinations.History)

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
			})
		})
}

// Realtime is the WebSocket endpoint: session-authenticated, no deadline.
func Realtime() {
	ws := v1.NewRealtimeController()
	routeFacade().
		Middleware(middleware.RequestID(), sessionmiddleware.StartSession(), middleware.Authenticate()).
		Get("/ws", ws.Connect)
}
