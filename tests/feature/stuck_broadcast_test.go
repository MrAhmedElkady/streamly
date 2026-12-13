package feature

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
	"streamly/tests"
)

// StuckBroadcastSuite covers a broadcast that shows as running with nothing
// running it, as happens when its server drops while it reconnects.
type StuckBroadcastSuite struct {
	suite.Suite
	tests.TestCase
	tok *APITokensSuite
}

func TestStuckBroadcastSuite(t *testing.T) { suite.Run(t, new(StuckBroadcastSuite)) }

func (s *StuckBroadcastSuite) SetupTest() {
	s.tok = &APITokensSuite{TestCase: s.TestCase}
	s.tok.SetT(s.T())
	s.tok.SetupTest()
}

func (s *StuckBroadcastSuite) TearDownTest()  { s.tok.TearDownTest() }
func (s *StuckBroadcastSuite) TearDownSuite() { _ = facades.Cache().Flush() }

func (s *StuckBroadcastSuite) broadcast(owner, status string) string {
	var profileID string
	s.Require().NoError(facades.Orm().Query().Raw(`SELECT id FROM encoding_profiles LIMIT 1`).Scan(&profileID))
	id := models.NewID()
	_, err := facades.Orm().Query().Exec(`INSERT INTO broadcasts (id, name, encoding_profile_id, owner_id, status) VALUES (?, 'Stuck', ?, ?, ?)`,
		id, profileID, owner, status)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _, _ = facades.Orm().Query().Exec(`DELETE FROM broadcasts WHERE id = ?`, id) })
	return id
}

func (s *StuckBroadcastSuite) status(id string) string {
	var status string
	_ = facades.Orm().Query().Raw(`SELECT status FROM broadcasts WHERE id = ?`, id).Scan(&status)
	return status
}

func (s *StuckBroadcastSuite) TestStopSettlesABroadcastWithNoRun() {
	ownerID, owner := s.tok.acc.account(authz.RoleOwner, nil)
	token, _ := s.tok.token(owner, "full")

	for _, status := range []string{"reconnecting", "live", "starting"} {
		id := s.broadcast(ownerID, status)
		s.Equal(202, s.tok.bearer(token, "POST", "/api/v1/broadcasts/"+id+"/stop", "{}"), status)
		s.Equal("stopped", s.status(id), status)
	}

	// A broadcast that really is stopped still says so.
	id := s.broadcast(ownerID, "stopped")
	s.Equal(409, s.tok.bearer(token, "POST", "/api/v1/broadcasts/"+id+"/stop", "{}"))
}

func (s *StuckBroadcastSuite) TestDeleteABroadcastWithNoRun() {
	ownerID, owner := s.tok.acc.account(authz.RoleOwner, nil)
	token, _ := s.tok.token(owner, "full")

	stuck := s.broadcast(ownerID, "reconnecting")
	s.Equal(200, s.tok.bearer(token, "DELETE", "/api/v1/broadcasts/"+stuck, ""))
	var left int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcasts WHERE id = ? AND deleted_at IS NULL`, stuck).Scan(&left)
	s.Zero(left)

	// One with a run still going must be stopped first.
	running := s.broadcast(ownerID, "live")
	_, err := facades.Orm().Query().Exec(`INSERT INTO broadcast_runs (id, broadcast_id, status, trigger, started_at) VALUES (?, ?, 'live', 'manual', now())`,
		models.NewID(), running)
	s.Require().NoError(err)
	s.T().Cleanup(func() {
		_, _ = facades.Orm().Query().Exec(`DELETE FROM broadcast_runs WHERE broadcast_id = ?`, running)
	})
	s.Equal(409, s.tok.bearer(token, "DELETE", "/api/v1/broadcasts/"+running, ""))
}
