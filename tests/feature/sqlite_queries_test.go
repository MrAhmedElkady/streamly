package feature

import (
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/services"
	"streamly/internal/sqlitedb"
	"streamly/tests"
)

// SQLiteQueriesSuite runs every hand-written query against the real
// (encrypted) SQLite database: each GET endpoint as an owner, with data in
// the tables, must answer without a server error.
type SQLiteQueriesSuite struct {
	suite.Suite
	tests.TestCase
	email string
}

func TestSQLiteQueriesSuite(t *testing.T) { suite.Run(t, new(SQLiteQueriesSuite)) }

func (s *SQLiteQueriesSuite) login() ([]*nethttp.Cookie, string) {
	s.email = fmt.Sprintf("owner-%d@streamly.test", time.Now().UnixNano())
	_, err := services.NewUserService().Create(services.CreateUserInput{Name: "Query owner", Email: s.email, Password: "owner-password-123", Roles: []string{authz.RoleOwner}})
	s.Require().NoError(err)

	csrfRes, err := s.Http(s.T()).Get("/api/v1/auth/csrf")
	s.Require().NoError(err)
	var csrf struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		}
	}
	content, _ := csrfRes.Content()
	_ = json.Unmarshal([]byte(content), &csrf)
	login, err := s.Http(s.T()).WithCookies(csrfRes.Cookies()).WithHeader("X-CSRF-TOKEN", csrf.Data.CSRFToken).WithHeader("Content-Type", "application/json").
		Post("/api/v1/auth/login", strings.NewReader(`{"email":"`+strings.ToUpper(s.email)+`","password":"owner-password-123"}`))
	s.Require().NoError(err)
	login.AssertOk() // the email matched case-insensitively (COLLATE NOCASE)
	content, _ = login.Content()
	_ = json.Unmarshal([]byte(content), &csrf)
	return login.Cookies(), csrf.Data.CSRFToken
}

// seed puts a finished run with stats, a heartbeat and a notification in the
// tables, so the aggregate queries have rows to work on.
func (s *SQLiteQueriesSuite) seed() (broadcastID string) {
	q := facades.Orm().Query()
	var profileID string
	s.Require().NoError(q.Raw(`SELECT id FROM encoding_profiles LIMIT 1`).Scan(&profileID))
	s.Require().NotEmpty(profileID, "run db:seed first")
	server, err := services.EnsureLocalServer(s.T().Context())
	s.Require().NoError(err)
	serverID := server.ID

	broadcastID, runID := models.NewID(), models.NewID()
	now := time.Now()
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO broadcasts (id, name, encoding_profile_id, server_id) VALUES (?, 'SQLite query test', ?, ?)`, []any{broadcastID, profileID, serverID}},
		{`INSERT INTO broadcast_runs (id, broadcast_id, server_id, status, trigger, started_at, live_at, ended_at, end_reason)
		  VALUES (?, ?, ?, 'stopped', 'manual', ?, ?, ?, 'user_stop')`, []any{runID, broadcastID, serverID, now.Add(-2 * time.Hour), now.Add(-119 * time.Minute), now.Add(-time.Hour)}},
		{`INSERT INTO broadcast_statistics (run_id, bucket, fps, bitrate_kbps, speed) VALUES (?, ?, 30, 4500, 1)`, []any{runID, now.Add(-90 * time.Minute)}},
		{`INSERT INTO server_heartbeats (server_id, recorded_at, cpu_percent, ram_used_bytes, ram_total_bytes) VALUES (?, ?, 12.5, 1, 4)`, []any{serverID, now.Add(-10 * time.Minute)}},
		{`INSERT INTO notifications (id, type, severity, title) VALUES (?, 'test', 'info', 'SQLite query test')`, []any{models.NewID()}},
		{`INSERT INTO broadcast_schedules (id, broadcast_id, kind, starts_at, next_run_at, enabled) VALUES (?, ?, 'once', ?, ?, false)`, []any{models.NewID(), broadcastID, now, now}},
	}
	for _, st := range stmts {
		_, err := q.Exec(st.sql, st.args...)
		s.Require().NoError(err, st.sql)
	}
	return broadcastID
}

func (s *SQLiteQueriesSuite) TestEveryReadEndpointWorks() {
	broadcastID := s.seed()
	defer facades.Orm().Query().Exec(`DELETE FROM broadcasts WHERE id = ?`, broadcastID)
	cookies, _ := s.login()
	defer facades.Orm().Query().Exec(`DELETE FROM users WHERE email = ?`, s.email)

	from := time.Now().Add(-3 * 24 * time.Hour).UTC().Format(time.RFC3339)
	to := time.Now().UTC().Format(time.RFC3339)
	extra := map[string]string{
		"/api/v1/analytics":          "?from=" + from + "&to=" + to,
		"/api/v1/analytics/runs.csv": "?from=" + from + "&to=" + to,
		"/api/v1/broadcasts":         "?search=query",
		"/api/v1/sources":            "?search=x",
		"/api/v1/media":              "?search=x",
	}
	checked := 0
	for _, r := range (&AuthzMatrixSuite{TestCase: s.TestCase}).apiRoutes() {
		if r.method != "GET" {
			continue
		}
		path := strings.ReplaceAll(concrete(r.path), placeholderID, broadcastID) + extra[r.path]
		rec := &statusRecorder{}
		res, err := s.Http(rec).WithCookies(cookies).Get(path)
		s.Require().NoError(err)
		code := statusCode(res, rec)
		s.Less(code, 500, "GET %s answered %d", path, code)
		checked++
	}
	s.Greater(checked, 30)
}

func (s *SQLiteQueriesSuite) TestAnalyticsCountsTheSeededRun() {
	broadcastID := s.seed()
	defer facades.Orm().Query().Exec(`DELETE FROM broadcasts WHERE id = ?`, broadcastID)
	cookies, _ := s.login()
	defer facades.Orm().Query().Exec(`DELETE FROM users WHERE email = ?`, s.email)

	from := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	to := time.Now().UTC().Format(time.RFC3339)
	res, err := s.Http(s.T()).WithCookies(cookies).Get("/api/v1/analytics?from=" + from + "&to=" + to)
	s.Require().NoError(err)
	res.AssertOk()
	var body struct {
		Data struct {
			Totals struct {
				Runs          int64   `json:"Runs"`
				StreamSeconds float64 `json:"StreamSeconds"`
			} `json:"totals"`
			Days []struct {
				Day  string `json:"day"`
				Runs int64  `json:"runs"`
			} `json:"days"`
			Host []struct {
				At string `json:"at"`
			} `json:"host"`
		} `json:"data"`
	}
	content, _ := res.Content()
	s.Require().NoError(json.Unmarshal([]byte(content), &body), content)
	s.GreaterOrEqual(body.Data.Totals.Runs, int64(1))
	// The seeded run was live for 59 minutes.
	s.GreaterOrEqual(body.Data.Totals.StreamSeconds, 59*60.0-1)
	s.NotEmpty(body.Data.Days)
	s.Len(body.Data.Days[0].Day, len("2006-01-02"))
	s.NotEmpty(body.Data.Host)
}

func (s *SQLiteQueriesSuite) TestScheduleTickAndSettings() {
	broadcastID := s.seed()
	defer facades.Orm().Query().Exec(`DELETE FROM broadcasts WHERE id = ?`, broadcastID)
	services.Schedules().Tick() // claims nothing (the seeded schedule is disabled) but runs the queries

	s.login()
	defer facades.Orm().Query().Exec(`DELETE FROM users WHERE email = ?`, s.email)
	var userID string
	s.Require().NoError(facades.Orm().Query().Raw(`SELECT id FROM users WHERE email = ?`, s.email).Scan(&userID))
	_, err := services.SaveSetting("broadcast_defaults", json.RawMessage(`{}`), userID)
	s.Require().NoError(err)
	_, err = services.SaveSetting("broadcast_defaults", json.RawMessage(`{}`), userID) // upsert path
	s.Require().NoError(err)

	var stored string
	s.Require().NoError(facades.Orm().Query().Raw(`SELECT CAST(updated_at AS text) FROM system_settings WHERE key = 'broadcast_defaults'`).Scan(&stored))
	s.Len(stored, len(sqlitedb.TimeLayout), "timestamps use the fixed layout")
}
