package tests

import (
	"github.com/goravel/framework/testing"

	"streamly/bootstrap"
)

func init() {
	bootstrap.Boot()
}

type TestCase struct {
	testing.TestCase
}
