package feature

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/services"
	"streamly/tests"
)

// ServerSettingsSuite: the owner changes the address through a request file
// for root (like updates), and email settings apply without a restart.
type ServerSettingsSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestServerSettingsSuite(t *testing.T) { suite.Run(t, new(ServerSettingsSuite)) }

func (s *ServerSettingsSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *ServerSettingsSuite) TearDownTest() {
	_, _ = facades.Orm().Query().Exec(`DELETE FROM system_settings WHERE key = 'mail'`)
	for _, k := range []string{"mail.host", "mail.username", "mail.password", "mail.from.address"} {
		facades.Config().Add(k, "")
	}
	s.acc.TearDownTest()
}

func (s *ServerSettingsSuite) TearDownSuite() { _ = facades.Cache().Flush() }

func (s *ServerSettingsSuite) TestAddressAndMail() {
	_, owner := s.acc.account(authz.RoleOwner, nil)
	_, customer := s.acc.account(authz.RoleCustomer, nil)

	code, _ := s.acc.do(customer, "GET", "/api/v1/system/server", "")
	s.Equal(403, code, "only the owner")

	// Not an install.sh install: the panel explains instead of writing.
	code, body := s.acc.do(owner, "PUT", "/api/v1/system/server/address", `{"domain":"","port":3999}`)
	s.Equal(409, code, body)

	// Simulate install.sh: the updater dir and units exist.
	dir := s.T().TempDir()
	units := s.T().TempDir()
	restore := services.SetUnitPathsForTest(filepath.Join(units, "update.path"), filepath.Join(units, "reconfigure.path"))
	defer restore()
	s.Require().NoError(os.WriteFile(filepath.Join(units, "update.path"), nil, 0o644))
	s.Require().NoError(os.WriteFile(filepath.Join(units, "reconfigure.path"), nil, 0o644))
	old := facades.Config().GetString("streamly.update_dir")
	facades.Config().Add("streamly.update_dir", dir)
	defer facades.Config().Add("streamly.update_dir", old)

	code, body = s.acc.do(owner, "PUT", "/api/v1/system/server/address", `{"domain":"bad domain; rm -rf /","port":3999}`)
	s.Equal(422, code, body)
	code, body = s.acc.do(owner, "PUT", "/api/v1/system/server/address", `{"domain":"","port":80}`)
	s.Equal(422, code, "ports under 1024 are refused: %s", body)
	code, body = s.acc.do(owner, "PUT", "/api/v1/system/server/address", `{"domain":"","port":3999}`)
	s.Require().Equal(202, code, body)
	req, err := os.ReadFile(filepath.Join(dir, "reconfigure"))
	s.Require().NoError(err)
	s.Equal("DOMAIN=\nPORT=3999\n", string(req))
	code, body = s.acc.do(owner, "PUT", "/api/v1/system/server/address", `{"domain":"","port":4000}`)
	s.Equal(409, code, "one change at a time: %s", body)
	code, body = s.acc.do(owner, "GET", "/api/v1/system/server", "")
	s.Equal(200, code)
	s.Contains(body, `"state":"requested"`)

	// Email: saved, applied at once, password never returned.
	code, body = s.acc.do(owner, "PUT", "/api/v1/system/server/mail",
		`{"host":"smtp.example.com","port":587,"username":"u","password":"secret-pass","from_address":"alerts@example.com","from_name":"Streamly"}`)
	s.Require().Equal(200, code, body)
	s.Equal("smtp.example.com", facades.Config().GetString("mail.host"))
	s.Equal("secret-pass", facades.Config().GetString("mail.password"))
	s.NotContains(body, "secret-pass")
	s.Contains(body, `"source":"panel"`)
	// An empty password keeps the stored one.
	code, _ = s.acc.do(owner, "PUT", "/api/v1/system/server/mail",
		`{"host":"smtp.example.com","port":465,"username":"u","password":"","from_address":"alerts@example.com","from_name":"Streamly"}`)
	s.Equal(200, code)
	s.Equal("secret-pass", facades.Config().GetString("mail.password"))
	s.Equal(465, facades.Config().GetInt("mail.port"))
}
