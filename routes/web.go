package routes

import (
	"github.com/goravel/framework/contracts/route"
	frameworkmiddleware "github.com/goravel/framework/http/middleware"
	sessionmiddleware "github.com/goravel/framework/session/middleware"

	v1 "streamly/app/http/controllers/api/v1"
	"streamly/app/http/middleware"
)

func Web() {
	Api()
	Spa()
}

// Api registers /api/v1. Every route runs with a session and CSRF protection
// (safe methods pass through and receive the token in X-CSRF-TOKEN).
func Api() {
	auth := v1.NewAuthController()
	system := v1.NewSystemController()

	router := routeFacade()
	router.Get("/api/health", system.Health)

	router.Prefix("api/v1").
		Middleware(
			middleware.RequestID(),
			middleware.SecurityHeaders(),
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
			})
		})
}
