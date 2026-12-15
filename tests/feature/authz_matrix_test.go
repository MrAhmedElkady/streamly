package feature

import (
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	contractstesting "github.com/goravel/framework/contracts/testing/http"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/services"
	"streamly/tests"
)

// AuthzMatrixSuite walks every registered route and checks the access rules:
// nothing under /api/v1 works without a session (except the CSRF and login
// endpoints), and a viewer can change nothing.
type AuthzMatrixSuite struct {
	suite.Suite
	tests.TestCase
	viewerEmail string
}

func TestAuthzMatrixSuite(t *testing.T) { suite.Run(t, new(AuthzMatrixSuite)) }

const placeholderID = "01a20000-0000-7000-8000-000000000000"

func concrete(path string) string {
	p := path
	for _, seg := range []string{"{id}", "{upload}", "{key}"} {
		p = strings.ReplaceAll(p, seg, placeholderID)
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

type route struct{ method, path string }

func (s *AuthzMatrixSuite) apiRoutes() []route {
	var out []route
	for _, r := range facades.Route().GetRoutes() {
		p := "/" + strings.TrimPrefix(r.Path, "/")
		if !strings.HasPrefix(p, "/api/v1/") {
			continue
		}
		for _, m := range strings.Split(r.Method, "|") {
			if m == "HEAD" || m == "OPTIONS" {
				continue
			}
			out = append(out, route{m, p})
		}
	}
	return out
}

func (s *AuthzMatrixSuite) call(method, path string, cookies []*nethttp.Cookie, csrf string) int {
	rec := &statusRecorder{}
	req := s.Http(rec).WithHeader("Content-Type", "application/json")
	if cookies != nil {
		req = req.WithCookies(cookies)
	}
	if csrf != "" {
		req = req.WithHeader("X-CSRF-TOKEN", csrf)
	}
	var res contractstesting.Response
	var err error
	body := strings.NewReader("{}")
	switch method {
	case "GET":
		res, err = req.Get(path)
	case "POST":
		res, err = req.Post(path, body)
	case "PUT":
		res, err = req.Put(path, body)
	case "PATCH":
		res, err = req.Patch(path, body)
	case "DELETE":
		res, err = req.Delete(path, body)
	default:
		s.FailNow("unexpected method " + method)
	}
	s.Require().NoError(err)
	return statusCode(res, rec)
}

func (s *AuthzMatrixSuite) TestUnauthenticatedIsBlocked() {
	open := map[string]bool{"GET /api/v1/auth/csrf": true, "POST /api/v1/auth/login": true}
	routes := s.apiRoutes()
	s.Require().Greater(len(routes), 60, "expected the full API to be registered")
	for _, r := range routes {
		key := r.method + " " + r.path
		if open[key] {
			continue
		}
		code := s.call(r.method, concrete(r.path), nil, "")
		// 419: CSRF blocks mutations before authentication even runs.
		s.Contains([]int{401, 419}, code, key)
	}
}

func (s *AuthzMatrixSuite) TestViewerCannotChangeAnything() {
	s.viewerEmail = fmt.Sprintf("viewer-%d@streamly.test", time.Now().UnixNano())
	_, err := services.NewUserService().Create(services.CreateUserInput{Name: "Matrix viewer", Email: s.viewerEmail, Password: "viewer-password-123", Roles: []string{authz.RoleViewer}})
	s.Require().NoError(err)
	defer facades.Orm().Query().Exec(`DELETE FROM users WHERE email = ?`, s.viewerEmail)

	// Log in through the API like the browser does.
	csrfRes, err := s.Http(s.T()).Get("/api/v1/auth/csrf")
	s.Require().NoError(err)
	cookies := csrfRes.Cookies()
	var csrfBody struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		}
	}
	content, _ := csrfRes.Content()
	_ = json.Unmarshal([]byte(content), &csrfBody)
	login, err := s.Http(s.T()).WithCookies(cookies).WithHeader("X-CSRF-TOKEN", csrfBody.Data.CSRFToken).WithHeader("Content-Type", "application/json").
		Post("/api/v1/auth/login", strings.NewReader(`{"email":"`+s.viewerEmail+`","password":"viewer-password-123"}`))
	s.Require().NoError(err)
	login.AssertOk()
	var session struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		}
	}
	content, _ = login.Content()
	_ = json.Unmarshal([]byte(content), &session)
	cookies = login.Cookies()

	allowedForViewer := map[string]bool{
		"POST /api/v1/auth/logout":                                    true,
		"POST /api/v1/auth/login":                                     true, // the test itself just used it
		"POST /api/v1/notifications/{id}/read":                        true,
		"POST /api/v1/sources/{id}/probe":                             true, // re-checking a source is a read
		"POST /api/v1/overlay-preview":                                true, // renders, changes nothing
		"DELETE /api/v1/sources/{id}/preview":                         true, // closes the viewer's own player
		"DELETE /api/v1/iptv-playlists/{id}/channels/{index}/preview": true,
		// The viewer's own alert channels (personal; they change nothing shared).
		"POST /api/v1/notification-channels":           true,
		"PUT /api/v1/notification-channels/{id}":       true,
		"DELETE /api/v1/notification-channels/{id}":    true,
		"POST /api/v1/notification-channels/{id}/test": true,
		"POST /api/v1/telegram/link":                   true, // links the viewer's own chat
		"DELETE /api/v1/telegram/links/{id}":           true,
	}
	adminOnlyReads := map[string]bool{
		"GET /api/v1/accounts": true,
	}
	for _, r := range s.apiRoutes() {
		key := r.method + " " + r.path
		if r.method == "GET" && !adminOnlyReads[key] || allowedForViewer[key] {
			continue
		}
		code := s.call(r.method, concrete(r.path), cookies, session.Data.CSRFToken)
		s.Equal(403, code, key)
	}
}

// statusRecorder is a TestingT that keeps the failure message, so the status
// code can be read: the test response exposes it only through assertions.
type statusRecorder struct{ msg string }

func (r *statusRecorder) Errorf(format string, args ...any) { r.msg += fmt.Sprintf(format, args...) }
func (r *statusRecorder) FailNow()                          {}
func (r *statusRecorder) Helper()                           {}

var receivedRe = regexp.MustCompile(`received (\d+)`)

func statusCode(res contractstesting.Response, rec *statusRecorder) int {
	rec.msg = ""
	res.AssertStatus(-1)
	m := receivedRe.FindStringSubmatch(rec.msg)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}
