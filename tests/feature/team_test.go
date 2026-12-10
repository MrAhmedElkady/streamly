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

// TeamSuite: a customer's team shares the account's data within each
// member's role, the plan caps the team, and removed members are out.
type TeamSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestTeamSuite(t *testing.T) { suite.Run(t, new(TeamSuite)) }

func (s *TeamSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *TeamSuite) TearDownTest() {
	q := facades.Orm().Query()
	for _, id := range s.acc.users {
		_, _ = q.Exec(`DELETE FROM users WHERE account_id = ? AND id <> ?`, id, id)
	}
	s.acc.TearDownTest()
}

func (s *TeamSuite) TearDownSuite() { _ = facades.Cache().Flush() }

func (s *TeamSuite) login(email, password string) (session, int) {
	csrfRes, err := s.Http(s.T()).Get("/api/v1/auth/csrf")
	s.Require().NoError(err)
	var body struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		}
	}
	content, _ := csrfRes.Content()
	_ = json.Unmarshal([]byte(content), &body)
	rec := &statusRecorder{}
	login, err := s.Http(rec).WithCookies(csrfRes.Cookies()).WithHeader("X-CSRF-TOKEN", body.Data.CSRFToken).WithHeader("Content-Type", "application/json").
		Post("/api/v1/auth/login", strings.NewReader(`{"email":"`+email+`","password":"`+password+`"}`))
	s.Require().NoError(err)
	content, _ = login.Content()
	_ = json.Unmarshal([]byte(content), &body)
	return session{login.Cookies(), body.Data.CSRFToken}, statusCode(login, rec)
}

func (s *TeamSuite) TestTeamSharesTheAccount() {
	plan, err := services.SavePlan("", services.PlanInput{Name: fmt.Sprintf("Test plan %d", time.Now().UnixNano()), MaxMembers: 1})
	s.Require().NoError(err)
	aID, a := s.acc.account(authz.RoleCustomer, &plan.ID)
	_, b := s.acc.account(authz.RoleCustomer, nil)

	srcID := "01a20000-0000-7000-8000-0000000000bb"
	_, err = facades.Orm().Query().Exec(`INSERT INTO sources (id, name, type, url, owner_id) VALUES (?, 'A source', 'hls', 'https://a.example/x.m3u8', ?)`, srcID, aID)
	s.Require().NoError(err)

	// A adds a viewer; the plan allows one member.
	email := fmt.Sprintf("member-%d@streamly.test", time.Now().UnixNano())
	code, body := s.acc.do(a, "POST", "/api/v1/team", `{"name":"Viewer","email":"`+email+`","password":"member-password-123","role":"team_viewer"}`)
	s.Require().Equal(201, code, body)
	code, body = s.acc.do(a, "POST", "/api/v1/team", `{"name":"Two","email":"x`+email+`","password":"member-password-123","role":"team_viewer"}`)
	s.Equal(409, code, "plan allows 1 member: %s", body)
	code, _ = s.acc.do(a, "POST", "/api/v1/team", `{"name":"Boss","email":"y`+email+`","password":"member-password-123","role":"owner"}`)
	s.Equal(422, code, "a customer can't hand out the owner role")

	// The member sees A's data, read only; B's team page doesn't list them.
	m, status := s.login(email, "member-password-123")
	s.Require().Equal(200, status)
	code, body = s.acc.do(m, "GET", "/api/v1/sources", "")
	s.Equal(200, code)
	s.Contains(body, srcID)
	code, _ = s.acc.do(m, "DELETE", "/api/v1/sources/"+srcID, "")
	s.Equal(403, code, "viewers change nothing")
	code, body = s.acc.do(m, "GET", "/api/v1/account", "")
	s.Contains(body, `"tenant_id":"`+aID+`"`)
	s.Contains(body, `"is_holder":false`)
	code, body = s.acc.do(b, "GET", "/api/v1/team", "")
	s.Equal(200, code)
	s.NotContains(body, email)

	// Removed: can't sign in any more.
	var memberID string
	_ = facades.Orm().Query().Raw(`SELECT id FROM users WHERE email = ?`, email).Scan(&memberID)
	code, _ = s.acc.do(b, "DELETE", "/api/v1/team/"+memberID, "")
	s.Equal(404, code, "B can't remove A's member")
	code, _ = s.acc.do(a, "DELETE", "/api/v1/team/"+memberID, "")
	s.Equal(200, code)
	_, status = s.login(email, "member-password-123")
	s.Equal(401, status)
}
