package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"

	"streamly/app/facades"
	"streamly/internal/buildinfo"
)

// Updates from the panel.
//
// Checking compares this build with the latest GitHub release. Installing is
// done by root, never by the Streamly process (it runs unprivileged and
// cannot replace its own binary): install.sh adds a systemd path unit that
// watches <update_dir>/request; the panel writes the wanted version there,
// and streamly-update.service runs `install.sh --upgrade` (database backup,
// health check, automatic rollback), writing its progress to status.json.

// Install modes.
const (
	UpdateManaged = "managed" // install.sh with the updater units
	UpdateDocker  = "docker"
	UpdateManual  = "manual"
)

var versionRe = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// updaterUnit marks an install.sh install that can update itself.
var updaterUnit = "/etc/systemd/system/streamly-update.path"

// GitHubAPI is the API base URL (tests point it at a local server).
var GitHubAPI = "https://api.github.com"

type ReleaseInfo struct {
	Version     string    `json:"version"`
	Name        string    `json:"name"`
	Notes       string    `json:"notes"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"published_at"`
}

type UpdateStatus struct {
	State     string `json:"state"` // requested, running, succeeded, failed
	Version   string `json:"version"`
	Message   string `json:"message"`
	UpdatedAt string `json:"updated_at"`
}

type UpdateInfo struct {
	Current    string        `json:"current"`
	Latest     *ReleaseInfo  `json:"latest"`
	Available  bool          `json:"available"`
	Mode       string        `json:"mode"`
	Status     *UpdateStatus `json:"status"`
	CheckError string        `json:"check_error,omitempty"`
	CheckedAt  time.Time     `json:"checked_at"`
}

type UpdateService struct {
	mu        sync.Mutex
	latest    *ReleaseInfo
	checkErr  string
	checkedAt time.Time
}

var (
	updateOnce sync.Once
	updateSvc  *UpdateService
)

func Updates() *UpdateService {
	updateOnce.Do(func() { updateSvc = &UpdateService{} })
	return updateSvc
}

func (s *UpdateService) dir() string {
	return facades.Config().GetString("streamly.update_dir", "/var/lib/streamly/update")
}

// Mode says how this installation can be updated.
func (s *UpdateService) Mode() string {
	if facades.Config().GetString("streamly.runtime") == "docker" {
		return UpdateDocker
	}
	if _, err := os.Stat(updaterUnit); err == nil {
		if st, err := os.Stat(s.dir()); err == nil && st.IsDir() {
			return UpdateManaged
		}
	}
	return UpdateManual
}

// Info returns the current state. A release check is cached for 10 minutes
// unless refresh is set.
func (s *UpdateService) Info(ctx context.Context, refresh bool) UpdateInfo {
	s.mu.Lock()
	stale := refresh || time.Since(s.checkedAt) > 10*time.Minute
	s.mu.Unlock()
	if stale {
		rel, err := fetchLatestRelease(ctx)
		s.mu.Lock()
		if err != nil {
			s.checkErr = err.Error()
		} else {
			s.latest, s.checkErr = rel, ""
		}
		s.checkedAt = time.Now()
		s.mu.Unlock()
	}
	s.mu.Lock()
	info := UpdateInfo{Current: buildinfo.Version, Latest: s.latest, Mode: s.Mode(), CheckError: s.checkErr, CheckedAt: s.checkedAt}
	s.mu.Unlock()
	if info.Latest != nil {
		info.Available = Newer(info.Latest.Version, info.Current)
	}
	info.Status = s.status()
	return info
}

// Newer reports whether release is newer than current. A development build
// ("dev") is never offered an update: it is managed with git.
func Newer(release, current string) bool {
	if !semver.IsValid(release) || !semver.IsValid(current) {
		return false
	}
	return semver.Compare(release, current) > 0
}

// Request asks the root-run updater to install version.
func (s *UpdateService) Request(version string) (*UpdateStatus, error) {
	if !versionRe.MatchString(version) {
		return nil, fieldError("version", "Choose a released version such as v1.2.0.")
	}
	switch s.Mode() {
	case UpdateDocker:
		return nil, &ConflictError{Message: "This installation runs in Docker: pull the new image and recreate the container."}
	case UpdateManual:
		return nil, &ConflictError{Message: "This installation was not set up with install.sh, so it cannot update itself. Run install.sh --upgrade on the server."}
	}
	if st := s.status(); st != nil && (st.State == "requested" || st.State == "running") {
		return nil, &ConflictError{Message: "An update is already in progress."}
	}
	dir := s.dir()
	tmp, err := os.CreateTemp(dir, ".request-*")
	if err != nil {
		return nil, fmt.Errorf("write update request: %w", err)
	}
	_, werr := tmp.WriteString(version + "\n")
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, err
	}
	// The path unit fires on the rename, when the request is complete.
	if err := os.Rename(tmp.Name(), filepath.Join(dir, "request")); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, err
	}
	st := &UpdateStatus{State: "requested", Version: version, Message: "Waiting for the updater to start", UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	return st, nil
}

func (s *UpdateService) status() *UpdateStatus {
	dir := s.dir()
	if _, err := os.Stat(filepath.Join(dir, "request")); err == nil {
		return &UpdateStatus{State: "requested", Message: "Waiting for the updater to start"}
	}
	b, err := os.ReadFile(filepath.Join(dir, "status.json"))
	if err != nil {
		return nil
	}
	var st UpdateStatus
	if json.Unmarshal(b, &st) != nil {
		return nil
	}
	return &st
}

func fetchLatestRelease(ctx context.Context) (*ReleaseInfo, error) {
	repo := facades.Config().GetString("streamly.update_repo", "MrAhmedElkady/streamly")
	if !regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(repo) {
		return nil, errors.New("STREAMLY_REPO must look like owner/name")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, GitHubAPI+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Streamly/"+buildinfo.Version)
	if token := facades.Config().GetString("streamly.github_token"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, errors.New("could not reach GitHub to check for updates")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, errors.New("no release found. If the repository is private, set STREAMLY_GITHUB_TOKEN in the server settings")
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("GitHub refused the update check (%d): check STREAMLY_GITHUB_TOKEN", res.StatusCode)
	case res.StatusCode/100 != 2:
		return nil, fmt.Errorf("GitHub answered %d", res.StatusCode)
	}
	var body struct {
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		Body        string    `json:"body"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&body); err != nil {
		return nil, errors.New("GitHub sent an unreadable answer")
	}
	if !versionRe.MatchString(body.TagName) {
		return nil, fmt.Errorf("the latest release %q is not a version tag", body.TagName)
	}
	notes := strings.TrimSpace(body.Body)
	if len(notes) > 20000 {
		notes = notes[:20000]
	}
	return &ReleaseInfo{Version: body.TagName, Name: body.Name, Notes: notes, URL: body.HTMLURL, PublishedAt: body.PublishedAt}, nil
}

// SetUpdaterUnitForTest points the managed-install check at another file and
// returns the previous path. Tests only.
func SetUpdaterUnitForTest(path string) string {
	prev := updaterUnit
	updaterUnit = path
	return prev
}
