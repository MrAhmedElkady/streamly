package feature

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
	"streamly/tests"
)

// ServersSuite: adding and updating remote servers from the panel.
type ServersSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestServersSuite(t *testing.T) { suite.Run(t, new(ServersSuite)) }

func (s *ServersSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *ServersSuite) TearDownSuite() { _ = facades.Cache().Flush() }

func (s *ServersSuite) TestEnrollmentTokenCarriesTheInstaller() {
	_, owner := s.acc.account(authz.RoleOwner, nil)
	code, body := s.acc.do(owner, "POST", "/api/v1/servers/enrollment-tokens", `{}`)
	s.Equal(201, code, body)
	var raw map[string]map[string]string
	s.Require().NoError(json.Unmarshal([]byte(body), &raw))
	s.Regexp(`^stk_[0-9a-f]{48}$`, raw["data"]["token"])
	// A development build points at the latest release.
	s.Equal("https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh", raw["data"]["install_script_url"])
	s.Equal("", raw["data"]["version"])
}

func (s *ServersSuite) TestUpdateAgent() {
	_, owner := s.acc.account(authz.RoleOwner, nil)
	_, customer := s.acc.account(authz.RoleCustomer, nil)

	id := models.NewID()
	_, err := facades.Orm().Query().Exec(`INSERT INTO streaming_servers (id, name, kind, status, agent_version) VALUES (?, ?, 'remote', 'offline', 'v1.0.0')`, id, "edge-"+id[len(id)-6:])
	s.Require().NoError(err)
	defer func() { _, _ = facades.Orm().Query().Exec(`DELETE FROM streaming_servers WHERE id = ?`, id) }()

	code, _ := s.acc.do(customer, "POST", "/api/v1/servers/"+id+"/update", `{}`)
	s.Equal(403, code)
	code, body := s.acc.do(owner, "POST", "/api/v1/servers/"+id+"/update", `{}`)
	s.Equal(409, code)
	s.Contains(body, "development build", "a dev panel has no release to send")
	code, _ = s.acc.do(owner, "POST", "/api/v1/servers/"+models.NewID()+"/update", `{}`)
	s.Equal(404, code)

	code, body = s.acc.do(owner, "GET", "/api/v1/servers", ``)
	s.Equal(200, code)
	s.Contains(body, `"agent_version":"v1.0.0"`)
}
