package feature

import (
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	contractstesting "github.com/goravel/framework/contracts/testing/http"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/services"
	"streamly/tests"
)

// AccountsSuite checks that customer accounts are isolated from each other,
// that plans limit them, and that staff see everything.
type AccountsSuite struct {
	suite.Suite
	tests.TestCase
	users []string
}

func TestAccountsSuite(t *testing.T) { suite.Run(t, new(AccountsSuite)) }

type session struct {
	cookies []*nethttp.Cookie
	csrf    string
}

func (s *AccountsSuite) account(role string, planID *string) (string, session) {
	email := fmt.Sprintf("%s-%d@streamly.test", role, time.Now().UnixNano())
	u, err := services.CreateAccount(services.AccountInput{Email: email, Password: "account-password-123", Role: role, PlanID: planID}, "")
	s.Require().NoError(err)
	s.users = append(s.users, u.ID)

	csrfRes, err := s.Http(s.T()).Get("/api/v1/auth/csrf")
	s.Require().NoError(err)
	var body struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		}
	}
	content, _ := csrfRes.Content()
	_ = json.Unmarshal([]byte(content), &body)
	login, err := s.Http(s.T()).WithCookies(csrfRes.Cookies()).WithHeader("X-CSRF-TOKEN", body.Data.CSRFToken).WithHeader("Content-Type", "application/json").
		Post("/api/v1/auth/login", strings.NewReader(`{"email":"`+email+`","password":"account-password-123"}`))
	s.Require().NoError(err)
	login.AssertOk()
	content, _ = login.Content()
	_ = json.Unmarshal([]byte(content), &body)
	return u.ID, session{login.Cookies(), body.Data.CSRFToken}
}

func (s *AccountsSuite) do(sess session, method, path, body string) (int, string) {
	rec := &statusRecorder{}
	req := s.Http(rec).WithHeader("Content-Type", "application/json").WithCookies(sess.cookies).WithHeader("X-CSRF-TOKEN", sess.csrf)
	var res contractstesting.Response
	var err error
	switch method {
	case "GET":
		res, err = req.Get(path)
	case "POST":
		res, err = req.Post(path, strings.NewReader(body))
	case "PUT":
		res, err = req.Put(path, strings.NewReader(body))
	case "PATCH":
		res, err = req.Patch(path, strings.NewReader(body))
	case "DELETE":
		res, err = req.Delete(path, strings.NewReader(body))
	default:
		s.FailNow("method " + method)
	}
	s.Require().NoError(err)
	content, _ := res.Content()
	return statusCode(res, rec), content
}

// TearDownSuite resets the login rate limit (20 a minute per address) so
// the suites after this one get their usual budget.
func (s *AccountsSuite) TearDownSuite() {
	_ = facades.Cache().Flush()
}

func (s *AccountsSuite) TearDownTest() {
	q := facades.Orm().Query()
	for _, id := range s.users {
		_, _ = q.Exec(`DELETE FROM sources WHERE owner_id = ?`, id)
		_, _ = q.Exec(`DELETE FROM destinations WHERE owner_id = ?`, id)
		_, _ = q.Exec(`DELETE FROM users WHERE id = ?`, id)
	}
	_, _ = q.Exec(`DELETE FROM plans WHERE name LIKE 'Test plan %'`)
	s.users = nil
}

func (s *AccountsSuite) TestCustomersAreIsolatedAndLimited() {
	plan, err := services.SavePlan("", services.PlanInput{Name: fmt.Sprintf("Test plan %d", time.Now().UnixNano()), MaxSources: 1, DurationDays: 30})
	s.Require().NoError(err)

	aID, a := s.account(authz.RoleCustomer, &plan.ID)
	_, b := s.account(authz.RoleCustomer, &plan.ID)
	_, owner := s.account(authz.RoleOwner, nil)

	// A owns a source and a destination.
	srcID, destID := models.NewID(), models.NewID()
	q := facades.Orm().Query()
	_, err = q.Exec(`INSERT INTO sources (id, name, type, url, owner_id) VALUES (?, 'A source', 'hls', 'https://a.example/x.m3u8', ?)`, srcID, aID)
	s.Require().NoError(err)
	_, err = q.Exec(`INSERT INTO destinations (id, name, platform, rtmp_url, owner_id) VALUES (?, 'A dest', 'custom_rtmp', 'rtmp://a.example/live', ?)`, destID, aID)
	s.Require().NoError(err)

	// B can't see, read, change or use it.
	code, body := s.do(b, "GET", "/api/v1/sources", "")
	s.Equal(200, code)
	s.NotContains(body, srcID)
	for _, p := range []string{"/api/v1/sources/" + srcID, "/api/v1/destinations/" + destID} {
		code, _ = s.do(b, "GET", p, "")
		s.Equal(404, code, p)
		code, _ = s.do(b, "DELETE", p, "")
		s.Equal(404, code, p)
	}
	code, _ = s.do(b, "POST", "/api/v1/broadcasts", `{"name":"steal","primary_source_id":"`+srcID+`","destination_ids":["`+destID+`"]}`)
	s.Equal(422, code, "B can't build a broadcast from A's source")

	// A sees its own and is held to its plan.
	code, _ = s.do(a, "GET", "/api/v1/sources/"+srcID, "")
	s.Equal(200, code)
	code, body = s.do(a, "POST", "/api/v1/sources", `{"name":"Second","type":"hls","url":"https://a.example/y.m3u8"}`)
	s.Equal(409, code, body)
	s.Contains(body, "plan allows 1")
	code, body = s.do(a, "GET", "/api/v1/account", "")
	s.Equal(200, code)
	s.Contains(body, `"sources":1`)
	s.Contains(body, `"all_accounts":false`)

	// Customers can't manage accounts; the owner sees everyone's data.
	code, _ = s.do(a, "GET", "/api/v1/accounts", "")
	s.Equal(403, code)
	code, body = s.do(owner, "GET", "/api/v1/sources", "")
	s.Equal(200, code)
	s.Contains(body, srcID)
	code, body = s.do(owner, "GET", "/api/v1/accounts", "")
	s.Equal(200, code)
	s.Contains(body, aID)
}

func (s *AccountsSuite) TestExpiredAccountCantStart() {
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	u, err := services.CreateAccount(services.AccountInput{Email: fmt.Sprintf("exp-%d@streamly.test", time.Now().UnixNano()),
		Password: "account-password-123", Role: authz.RoleCustomer, ExpiresAt: &past}, "")
	s.Require().NoError(err)
	s.users = append(s.users, u.ID)
	owner := u.ID
	err = services.CheckStart(&models.Broadcast{Model: models.Model{ID: models.NewID()}, OwnerID: &owner}, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "expired")
}
