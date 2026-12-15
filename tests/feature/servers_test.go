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

// TestDescribeServer: a server gets a name and a description, and the list
// shows the broadcasts each server carries, so it is clear what runs where.
func (s *ServersSuite) TestDescribeServer() {
	_, owner := s.acc.account(authz.RoleOwner, nil)
	_, viewer := s.acc.account(authz.RoleViewer, nil)

	id := models.NewID()
	name := "edge-" + id[len(id)-6:]
	_, err := facades.Orm().Query().Exec(`INSERT INTO streaming_servers (id, name, kind, status) VALUES (?, ?, 'remote', 'online')`, id, name)
	s.Require().NoError(err)
	var profileID string
	s.Require().NoError(facades.Orm().Query().Raw(`SELECT id FROM encoding_profiles LIMIT 1`).Scan(&profileID))
	bid := models.NewID()
	_, err = facades.Orm().Query().Exec(`INSERT INTO broadcasts (id, name, description, encoding_profile_id, server_id) VALUES (?, 'beIN 3 for Kora Live', 'main feed', ?, ?)`,
		bid, profileID, id)
	s.Require().NoError(err)
	defer func() {
		_, _ = facades.Orm().Query().Exec(`DELETE FROM broadcasts WHERE id = ?`, bid)
		_, _ = facades.Orm().Query().Exec(`DELETE FROM streaming_servers WHERE id = ?`, id)
	}()

	code, _ := s.acc.do(viewer, "PATCH", "/api/v1/servers/"+id, `{"name":"x"}`)
	s.Equal(403, code)
	code, body := s.acc.do(owner, "PATCH", "/api/v1/servers/"+id, `{"name":"  ","description":""}`)
	s.Equal(422, code, body)
	code, body = s.acc.do(owner, "PATCH", "/api/v1/servers/"+id, `{"name":"`+name+`-nbg","description":"Kora Live: beIN 1-3"}`)
	s.Equal(200, code, body)
	code, _ = s.acc.do(owner, "PATCH", "/api/v1/servers/"+models.NewID(), `{"name":"ghost"}`)
	s.Equal(404, code)

	code, body = s.acc.do(owner, "GET", "/api/v1/servers", ``)
	s.Equal(200, code)
	var list struct {
		Data []struct {
			ID, Name, Description string
			Broadcasts            []struct{ ID, Name, Description string }
		}
	}
	s.Require().NoError(json.Unmarshal([]byte(body), &list))
	found := false
	for _, srv := range list.Data {
		if srv.ID != id {
			continue
		}
		found = true
		s.Equal(name+"-nbg", srv.Name)
		s.Equal("Kora Live: beIN 1-3", srv.Description)
		s.Require().Len(srv.Broadcasts, 1)
		s.Equal("beIN 3 for Kora Live", srv.Broadcasts[0].Name)
		s.Equal("main feed", srv.Broadcasts[0].Description)
	}
	s.True(found)
}
