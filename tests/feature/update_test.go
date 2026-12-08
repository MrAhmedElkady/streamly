package feature

import (
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"streamly/app/facades"
	"streamly/app/services"
	"streamly/internal/buildinfo"
	"streamly/tests"
)

// UpdateSuite covers checking for releases and requesting an update, against
// a fake GitHub API and a temporary updater directory.
type UpdateSuite struct {
	suite.Suite
	tests.TestCase
	github      *httptest.Server
	release     string
	dir         string
	restoreAPI  string
	restoreVer  string
	restoreUnit string
}

func TestUpdateSuite(t *testing.T) { suite.Run(t, new(UpdateSuite)) }

func (s *UpdateSuite) SetupTest() {
	s.release = `{"tag_name":"v1.4.0","name":"Streamly v1.4.0","body":"Faster previews","html_url":"https://github.com/x/y/releases/tag/v1.4.0","published_at":"2026-12-01T10:00:00Z"}`
	s.github = httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if !strings.HasSuffix(r.URL.Path, "/releases/latest") {
			nethttp.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(s.release))
	}))
	s.restoreAPI, services.GitHubAPI = services.GitHubAPI, s.github.URL
	s.restoreVer, buildinfo.Version = buildinfo.Version, "v1.3.2"

	s.dir = s.T().TempDir()
	facades.Config().Add("streamly.update_dir", s.dir)
	unit := filepath.Join(s.T().TempDir(), "streamly-update.path")
	s.Require().NoError(os.WriteFile(unit, nil, 0o644))
	s.restoreUnit = services.SetUpdaterUnitForTest(unit)
}

func (s *UpdateSuite) TearDownTest() {
	s.github.Close()
	services.GitHubAPI, buildinfo.Version = s.restoreAPI, s.restoreVer
	services.SetUpdaterUnitForTest(s.restoreUnit)
	facades.Config().Add("streamly.update_dir", "/var/lib/streamly/update")
}

func (s *UpdateSuite) TestNewer() {
	s.True(services.Newer("v1.4.0", "v1.3.2"))
	s.True(services.Newer("v1.10.0", "v1.9.9"), "numeric, not string, comparison")
	s.False(services.Newer("v1.3.2", "v1.3.2"))
	s.False(services.Newer("v1.2.0", "v1.3.2"))
	s.False(services.Newer("v9.0.0", "dev"), "development builds are not offered updates")
}

func (s *UpdateSuite) TestInfoFindsNewerRelease() {
	info := services.Updates().Info(s.T().Context(), true)
	s.Empty(info.CheckError)
	s.Require().NotNil(info.Latest)
	s.Equal("v1.4.0", info.Latest.Version)
	s.Equal("Faster previews", info.Latest.Notes)
	s.True(info.Available)
	s.Equal(services.UpdateManaged, info.Mode)
}

func (s *UpdateSuite) TestInfoRejectsNonVersionTags() {
	s.release = `{"tag_name":"nightly; rm -rf /","name":"x"}`
	info := services.Updates().Info(s.T().Context(), true)
	s.Contains(info.CheckError, "not a version tag")
}

func (s *UpdateSuite) TestRequestWritesTheRequestOnce() {
	st, err := services.Updates().Request("v1.4.0")
	s.Require().NoError(err)
	s.Equal("requested", st.State)
	b, err := os.ReadFile(filepath.Join(s.dir, "request"))
	s.Require().NoError(err)
	s.Equal("v1.4.0\n", string(b))

	_, err = services.Updates().Request("v1.4.0")
	s.ErrorAs(err, new(*services.ConflictError), "one update at a time")
}

func (s *UpdateSuite) TestRequestValidatesVersion() {
	for _, v := range []string{"", "latest", "1.4.0", "v1.4", "v1.4.0\n--purge", "v1.4.0-rc1"} {
		_, err := services.Updates().Request(v)
		s.ErrorAs(err, new(*services.ValidationError), v)
	}
	_, err := os.Stat(filepath.Join(s.dir, "request"))
	s.True(os.IsNotExist(err))
}

func (s *UpdateSuite) TestManualInstallCannotRequest() {
	services.SetUpdaterUnitForTest(filepath.Join(s.T().TempDir(), "missing.path"))
	_, err := services.Updates().Request("v1.4.0")
	s.ErrorAs(err, new(*services.ConflictError))
}
