package feature

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/services"
	"streamly/tests"
)

// APITokensSuite checks bearer-token access: no cookie or CSRF needed, the
// token's scope narrows what it can do, and revoked tokens stop at once.
type APITokensSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestAPITokensSuite(t *testing.T) { suite.Run(t, new(APITokensSuite)) }

func (s *APITokensSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *APITokensSuite) TearDownTest() {
	for _, id := range s.acc.users {
		_, _ = facades.Orm().Query().Exec(`DELETE FROM api_tokens WHERE user_id = ?`, id)
	}
	s.acc.TearDownTest()
}

func (s *APITokensSuite) TearDownSuite() { _ = facades.Cache().Flush() }

// bearer calls the API with only a token: no cookies, no CSRF header.
func (s *APITokensSuite) bearer(token, method, path, body string) int {
	rec := &statusRecorder{}
	req := s.Http(rec).WithHeader("Content-Type", "application/json").WithHeader("Authorization", "Bearer "+token)
	var code int
	switch method {
	case "GET":
		res, err := req.Get(path)
		s.Require().NoError(err)
		code = statusCode(res, rec)
	case "POST":
		res, err := req.Post(path, strings.NewReader(body))
		s.Require().NoError(err)
		code = statusCode(res, rec)
	case "DELETE":
		res, err := req.Delete(path, strings.NewReader(body))
		s.Require().NoError(err)
		code = statusCode(res, rec)
	}
	return code
}

func (s *APITokensSuite) token(sess session, scope string) (string, string) {
	code, body := s.acc.do(sess, "POST", "/api/v1/api-tokens", fmt.Sprintf(`{"name":"test %d","scope":%q}`, time.Now().UnixNano(), scope))
	s.Require().Equal(201, code, body)
	var out struct {
		Data struct {
			Secret string `json:"secret"`
			Token  struct {
				ID     string `json:"id"`
				Prefix string `json:"prefix"`
			} `json:"token"`
		}
	}
	s.Require().NoError(json.Unmarshal([]byte(body), &out))
	s.True(strings.HasPrefix(out.Data.Secret, services.TokenPrefix))
	s.True(strings.HasPrefix(out.Data.Secret, out.Data.Token.Prefix))
	return out.Data.Secret, out.Data.Token.ID
}

func (s *APITokensSuite) TestBearerTokens() {
	_, owner := s.acc.account(authz.RoleOwner, nil)
	missing := "/api/v1/broadcasts/01a20000-0000-7000-8000-000000000000"

	read, _ := s.token(owner, "read")
	s.Equal(200, s.bearer(read, "GET", "/api/v1/broadcasts", ""))
	s.Equal(200, s.bearer(read, "GET", "/api/v1/auth/me", ""))
	s.Equal(403, s.bearer(read, "POST", missing+"/start", "{}"), "a read token can't start broadcasts")

	control, controlID := s.token(owner, "control")
	// No CSRF header, no cookie: the request reaches the handler (404, not 419).
	s.Equal(404, s.bearer(control, "POST", missing+"/stop", "{}"))
	s.Equal(403, s.bearer(control, "DELETE", missing, "{}"), "control can't delete")

	full, _ := s.token(owner, "full")
	s.Equal(200, s.bearer(full, "GET", "/api/v1/sources", ""))
	s.Equal(403, s.bearer(full, "GET", "/api/v1/api-tokens", ""), "tokens never manage tokens")
	s.Equal(403, s.bearer(full, "GET", "/api/v1/accounts", ""), "tokens never manage accounts")
	s.Equal(400, s.bearer(full, "POST", "/api/v1/auth/logout", "{}"))

	// Revoked and made-up tokens are refused at once.
	code, _ := s.acc.do(owner, "DELETE", "/api/v1/api-tokens/"+controlID, "")
	s.Equal(200, code)
	s.Equal(401, s.bearer(control, "GET", "/api/v1/broadcasts", ""))
	s.Equal(401, s.bearer(services.TokenPrefix+strings.Repeat("x", 40), "GET", "/api/v1/broadcasts", ""))
	s.Equal(401, s.bearer("garbage", "GET", "/api/v1/broadcasts", ""))

	// The list never contains secrets.
	code, body := s.acc.do(owner, "GET", "/api/v1/api-tokens", "")
	s.Equal(200, code)
	s.NotContains(body, read)
	s.NotContains(body, "token_hash")
}

func (s *APITokensSuite) TestCustomerTokenSeesOnlyOwnData() {
	aID, a := s.acc.account(authz.RoleCustomer, nil)
	_, b := s.acc.account(authz.RoleCustomer, nil)
	_ = a
	srcID := "01a20000-0000-7000-8000-0000000000aa"
	_, err := facades.Orm().Query().Exec(`INSERT INTO sources (id, name, type, url, owner_id) VALUES (?, 'A source', 'hls', 'https://a.example/x.m3u8', ?)`, srcID, aID)
	s.Require().NoError(err)
	defer facades.Orm().Query().Exec(`DELETE FROM sources WHERE id = ?`, srcID)

	tb, _ := s.token(b, "full")
	s.Equal(404, s.bearer(tb, "GET", "/api/v1/sources/"+srcID, ""))
	ta, _ := s.token(a, "full")
	s.Equal(200, s.bearer(ta, "GET", "/api/v1/sources/"+srcID, ""))
}
