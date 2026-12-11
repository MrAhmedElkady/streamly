package feature

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/services"
	"streamly/internal/backup"
	"streamly/tests"
)

// MigrationSuite: only a signed request with a live migration key gets an
// answer, each request once, and a playlist goes out as encrypted M3U that
// reads back into the same channels.
type MigrationSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestMigrationSuite(t *testing.T) { suite.Run(t, new(MigrationSuite)) }

func (s *MigrationSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *MigrationSuite) TearDownSuite() { _ = facades.Cache().Flush() }

func nonce(c byte) string { return strings.Repeat(string(c), 48) }

func (s *MigrationSuite) TestSignedRequests() {
	ownerID, _ := s.acc.account(authz.RoleOwner, nil)
	k, err := services.CreateMigrationKey(ownerID)
	s.Require().NoError(err)
	s.True(strings.HasPrefix(k.Key, services.MigrationKeyPrefix))
	s.WithinDuration(time.Now().Add(24*time.Hour), k.ExpiresAt, time.Minute)

	uri := services.MigrationPath + "/hello"
	h, pass, err := services.SignMigrationRequest(k.Key, "GET", uri, time.Now(), nonce('a'))
	s.Require().NoError(err)
	got, err := services.VerifyMigrationRequest(h, "GET", uri)
	s.Require().NoError(err)
	s.Equal(pass, got)

	// The same request again, another path, an old time, a changed key.
	_, err = services.VerifyMigrationRequest(h, "GET", uri)
	s.Error(err, "replayed nonce")
	h2, _, _ := services.SignMigrationRequest(k.Key, "GET", uri, time.Now(), nonce('b'))
	_, err = services.VerifyMigrationRequest(h2, "GET", services.MigrationPath+"/backup?media=1")
	s.Error(err, "signature covers the path")
	h3, _, _ := services.SignMigrationRequest(k.Key, "GET", uri, time.Now().Add(-10*time.Minute), nonce('c'))
	_, err = services.VerifyMigrationRequest(h3, "GET", uri)
	s.ErrorContains(err, "clocks")
	h4, _, _ := services.SignMigrationRequest(k.Key[:len(k.Key)-1]+"Z", "GET", uri, time.Now(), nonce('d'))
	_, err = services.VerifyMigrationRequest(h4, "GET", uri)
	s.Error(err, "wrong secret")

	// It is not an API token, and a normal token is not a migration key.
	_, _, _, err = services.VerifyToken(k.Key)
	s.Error(err)
	_, raw, err := services.CreateToken(ownerID, services.TokenInput{Name: "full", Scope: "full"})
	s.Require().NoError(err)
	_, _, err = services.SignMigrationRequest(raw, "GET", uri, time.Now(), nonce('e'))
	s.Error(err)

	// Only an owner's key works: a customer's is refused.
	custID, _ := s.acc.account(authz.RoleCustomer, nil)
	ck, err := services.CreateMigrationKey(custID)
	s.Require().NoError(err)
	h5, _, _ := services.SignMigrationRequest(ck.Key, "GET", uri, time.Now(), nonce('f'))
	_, err = services.VerifyMigrationRequest(h5, "GET", uri)
	s.Error(err)

	// Revoked: refused.
	var id string
	s.Require().NoError(facades.Orm().Query().Raw(`SELECT id FROM api_tokens WHERE user_id = ? AND abilities = '["migration"]'`, ownerID).Scan(&id))
	s.Require().NoError(services.RevokeToken(ownerID, id))
	h6, _, _ := services.SignMigrationRequest(k.Key, "GET", uri, time.Now(), nonce('g'))
	_, err = services.VerifyMigrationRequest(h6, "GET", uri)
	s.Error(err)

	// Over HTTP: no signature, no answer.
	res, err := s.Http(s.T()).Get(uri)
	s.Require().NoError(err)
	res.AssertStatus(401)
}

func (s *MigrationSuite) TestPlaylistGoesOutEncrypted() {
	ownerID, _ := s.acc.account(authz.RoleOwner, nil)
	text := "#EXTM3U\n#EXTINF:-1 tvg-id=\"a.1\" tvg-logo=\"http://l/a.png\" group-title=\"News\",Alpha \"HD\"\n#EXTVLCOPT:http-user-agent=UA/1\n#EXTVLCOPT:http-referrer=http://ref/\nhttp://p.test/live/u/secretpw/1.ts\n" +
		"#EXTINF:-1 group-title=\"Films\",Beta\nhttp://p.test/movie/u/secretpw/2.mp4\n"
	pl, err := services.Playlists().Create(context.Background(), services.PlaylistInput{Name: "Mig", Content: text}, ownerID)
	s.Require().NoError(err)
	for i := 0; i < 100; i++ {
		if p, _ := services.Playlists().Find(pl.ID); p != nil && p.Status == "ready" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer func() { _ = services.Playlists().Delete(pl.ID) }()

	var buf bytes.Buffer
	pass := strings.Repeat("k", 64)
	s.Require().NoError(services.MigrationPlaylistM3U(context.Background(), pl.ID, pass, &buf))
	s.NotContains(buf.String(), "secretpw", "the wire carries no plain text")

	_, err = backup.NewReader(bytes.NewReader(buf.Bytes()), strings.Repeat("x", 64))
	s.Error(err, "another key can't read it")
	dec, err := backup.NewReader(bytes.NewReader(buf.Bytes()), pass)
	s.Require().NoError(err)
	gz, err := gzip.NewReader(dec)
	s.Require().NoError(err)
	out, err := io.ReadAll(gz)
	s.Require().NoError(err)
	m3u := string(out)
	for _, want := range []string{`tvg-id="a.1"`, `tvg-logo="http://l/a.png"`, `group-title="News"`, `,Alpha "HD"`, "http-user-agent=UA/1",
		"http-referrer=http://ref/", "http://p.test/live/u/secretpw/1.ts", `group-title="Films",Beta`, "http://p.test/movie/u/secretpw/2.mp4"} {
		s.Contains(m3u, want)
	}

	// The same text reads back into a playlist on the new server.
	pl2, err := services.Playlists().Create(context.Background(), services.PlaylistInput{Name: "Copy", Content: m3u}, ownerID)
	s.Require().NoError(err)
	defer func() { _ = services.Playlists().Delete(pl2.ID) }()
	for i := 0; i < 100; i++ {
		if p, _ := services.Playlists().Find(pl2.ID); p != nil && p.Status == "ready" {
			s.EqualValues(2, p.ChannelCount)
			kinds, err := services.Playlists().Kinds(context.Background(), pl2.ID)
			s.Require().NoError(err)
			s.EqualValues(1, kinds["movie"])
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.Fail("copy never became ready")
}
