package main

import (
	"streamly/bootstrap"
)

func main() {
	app := bootstrap.Boot()

	app.Start()
}
