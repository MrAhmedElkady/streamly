package feature

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/tests"
)

// NotificationChannelsSuite: channels are personal; customers can't
// subscribe to server events; staff can.
type NotificationChannelsSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestNotificationChannelsSuite(t *testing.T) { suite.Run(t, new(NotificationChannelsSuite)) }

func (s *NotificationChannelsSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *NotificationChannelsSuite) TearDownTest() {
	for _, id := range s.acc.users {
		_, _ = facades.Orm().Query().Exec(`DELETE FROM notification_channels WHERE owner_id = ?`, id)
	}
	s.acc.TearDownTest()
}

func (s *NotificationChannelsSuite) TearDownSuite() { _ = facades.Cache().Flush() }

const tgConfig = `"config":{"bot_token":"123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ","chat_id":"12345"}`

func (s *NotificationChannelsSuite) TestChannelsArePersonal() {
	_, a := s.acc.account(authz.RoleCustomer, nil)
	_, b := s.acc.account(authz.RoleCustomer, nil)
	_, owner := s.acc.account(authz.RoleOwner, nil)

	code, body := s.acc.do(a, "POST", "/api/v1/notification-channels", `{"type":"telegram","name":"A tg",`+tgConfig+`,"events":["broadcast.failed","account.expiring"]}`)
	s.Require().Equal(200, code, body)
	id := body[strings.Index(body, `"id":"`)+6:]
	id = id[:strings.Index(id, `"`)]

	code, body = s.acc.do(a, "POST", "/api/v1/notification-channels", `{"type":"telegram","name":"A srv",`+tgConfig+`,"events":["server.offline"]}`)
	s.Equal(422, code, "customers can't subscribe to server events: %s", body)

	code, body = s.acc.do(b, "GET", "/api/v1/notification-channels", "")
	s.Equal(200, code)
	s.NotContains(body, id, "B doesn't see A's channel")
	s.NotContains(body, "server.offline", "customers aren't offered server events")
	for _, m := range []string{"PUT", "DELETE"} {
		code, _ = s.acc.do(b, m, "/api/v1/notification-channels/"+id, `{"name":"x","events":[]}`)
		s.Equal(404, code, m)
	}
	code, _ = s.acc.do(owner, "DELETE", "/api/v1/notification-channels/"+id, "")
	s.Equal(404, code, "channels are personal, even for the owner")

	code, body = s.acc.do(owner, "POST", "/api/v1/notification-channels", `{"type":"telegram","name":"Ops",`+tgConfig+`,"events":["server.offline"],"all_accounts":true}`)
	s.Equal(200, code, body)
	s.Contains(body, `"all_accounts":true`)
}
