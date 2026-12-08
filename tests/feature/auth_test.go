package feature

import (
	"strings"
	"testing"

	contractstesting "github.com/goravel/framework/contracts/testing/http"

	"github.com/stretchr/testify/suite"

	"streamly/tests"
)

// AuthTestSuite exercises the auth boundary against the dev Postgres/Redis
// (docker compose up -d). It does not write data except failed-login audit rows.
type AuthTestSuite struct {
	suite.Suite
	tests.TestCase
}

func TestAuthTestSuite(t *testing.T) {
	suite.Run(t, new(AuthTestSuite))
}

func (s *AuthTestSuite) TestHealth() {
	res, err := s.Http(s.T()).Get("/api/health")
	s.Require().NoError(err)
	res.AssertOk()
	body, err := res.Json()
	s.Require().NoError(err)
	s.Equal("ok", body["data"].(map[string]any)["status"])
}

func (s *AuthTestSuite) TestMeRequiresAuthentication() {
	res, err := s.Http(s.T()).Get("/api/v1/auth/me")
	s.Require().NoError(err)
	res.AssertUnauthorized()
	s.Equal("unauthenticated", errorCode(s, res))
}

func (s *AuthTestSuite) TestMutationWithoutCsrfIsRejected() {
	res, err := s.Http(s.T()).
		WithHeader("Content-Type", "application/json").
		Post("/api/v1/auth/login", strings.NewReader(`{"email":"a@b.test","password":"x"}`))
	s.Require().NoError(err)
	res.AssertStatus(419)
}

func (s *AuthTestSuite) TestCsrfEndpointReturnsToken() {
	res, err := s.Http(s.T()).Get("/api/v1/auth/csrf")
	s.Require().NoError(err)
	res.AssertOk().AssertHeader("X-Request-Id", res.Headers().Get("X-Request-Id"))
	body, err := res.Json()
	s.Require().NoError(err)
	token, _ := body["data"].(map[string]any)["csrf_token"].(string)
	s.Len(token, 40)
}

func (s *AuthTestSuite) TestUnknownApiRouteIsJson404() {
	res, err := s.Http(s.T()).Get("/api/v1/does-not-exist")
	s.Require().NoError(err)
	res.AssertNotFound()
	s.Equal("not_found", errorCode(s, res))
}

func errorCode(s *AuthTestSuite, res contractstesting.Response) string {
	body, err := res.Json()
	s.Require().NoError(err)
	envelope, _ := body["error"].(map[string]any)
	code, _ := envelope["code"].(string)
	return code
}
