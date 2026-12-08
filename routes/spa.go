package routes

import (
	"github.com/goravel/framework/contracts/route"

	"streamly/app/facades"
	"streamly/app/http/controllers"
	"streamly/resources/frontend"
)

func routeFacade() route.Route {
	return facades.Route()
}

// Spa serves the embedded frontend for every path no other route matched.
func Spa() {
	routeFacade().Fallback(controllers.NewSpaController(frontend.Dist()).Serve)
}
