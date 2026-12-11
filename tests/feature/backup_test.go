package feature

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/services"
	"streamly/tests"
)

// BackupSuite: a full backup restores everything it holds — accounts that
// can sign in, secrets usable again, media files — and nothing it doesn't.
type BackupSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestBackupSuite(t *testing.T) { suite.Run(t, new(BackupSuite)) }

func (s *BackupSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *BackupSuite) TearDownSuite() {
	_, _ = facades.Orm().Query().Exec(`DELETE FROM system_settings WHERE key = 'mail'`)
	facades.Config().Add("mail.host", "")
	facades.Config().Add("mail.password", "")
	_ = facades.Cache().Flush()
}

func (s *BackupSuite) TestRoundTrip() {
	q := facades.Orm().Query()
	ownerID, _ := s.acc.account(authz.RoleOwner, nil)
	var ownerEmail string
	s.Require().NoError(q.Raw(`SELECT email FROM users WHERE id = ?`, ownerID).Scan(&ownerEmail))

	// A source and a destination with secrets, a broadcast, a media file.
	srcURL, srcVer, err := services.Seal("https://iptv.example.com/live/user/secretpass/123.ts")
	s.Require().NoError(err)
	src := &models.Source{Model: models.Model{ID: models.NewID()}}
	_, err = q.Exec(`INSERT INTO sources (id, name, type, url, secret_ciphertext, secret_key_version, owner_id) VALUES (?, 'Backup source', 'hls', 'https://iptv.example.com/live/…', ?, ?, ?)`,
		src.ID, srcURL, srcVer, ownerID)
	s.Require().NoError(err)
	keyCT, keyVer, err := services.Seal("stream-key-123")
	s.Require().NoError(err)
	dest := &models.Destination{Model: models.Model{ID: models.NewID()}}
	_, err = q.Exec(`INSERT INTO destinations (id, name, platform, rtmp_url, stream_key_ciphertext, stream_key_key_version, owner_id) VALUES (?, 'Backup dest', 'custom_rtmp', 'rtmp://rtmp.example.com/live', ?, ?, ?)`,
		dest.ID, keyCT, keyVer, ownerID)
	s.Require().NoError(err)
	rel := fmt.Sprintf("backup-test/%d.png", time.Now().UnixNano())
	s.Require().NoError(os.MkdirAll(filepath.Dir(services.Media().Abs(rel)), 0o750))
	s.Require().NoError(os.WriteFile(services.Media().Abs(rel), []byte("\x89PNG fake"), 0o640))
	assetID := models.NewID()
	_, err = q.Exec(`INSERT INTO media_assets (id, kind, name, original_filename, mime_type, size_bytes, sha256, storage_path, status, owner_id)
		VALUES (?, 'image', 'Logo', 'logo.png', 'image/png', 9, 'x', ?, 'ready', ?)`, assetID, rel, ownerID)
	s.Require().NoError(err)
	s.Require().NoError(services.SaveMailSettings(services.MailSettings{Host: "smtp.example.com", Port: 587, Password: "mail-secret",
		FromAddress: "a@example.com"}, ownerID))

	var buf bytes.Buffer
	m, err := services.ExportBackup(&buf, "a long passphrase", services.BackupOptions{Media: true})
	s.Require().NoError(err)
	s.Positive(m.Counts["users"])
	s.NotContains(buf.String(), "secretpass", "secrets are encrypted in the file")

	// Change things after the backup.
	_, _ = q.Exec(`DELETE FROM sources WHERE id = ?`, src.ID)
	_, _ = q.Exec(`UPDATE destinations SET name = 'Renamed' WHERE id = ?`, dest.ID)
	lateID, _ := s.acc.account(authz.RoleCustomer, nil)
	s.Require().NoError(os.Remove(services.Media().Abs(rel)))

	file := filepath.Join(s.T().TempDir(), "b.stbk")
	s.Require().NoError(os.WriteFile(file, buf.Bytes(), 0o600))
	_, err = services.CheckBackup(file, "wrong passphrase!")
	s.Require().Error(err)

	st, err := services.RestoreBackup(file, "a long passphrase")
	s.Require().NoError(err)
	defer os.Remove(st.SafetyDB)
	s.FileExists(st.SafetyDB, "the previous database is kept")

	restored, err := services.Sources().Find(src.ID)
	s.Require().NoError(err)
	full, err := services.Sources().FullURL(restored)
	s.Require().NoError(err)
	s.Equal("https://iptv.example.com/live/user/secretpass/123.ts", full, "the secret works with this server's key")
	d, err := services.Destinations().Find(dest.ID)
	s.Require().NoError(err)
	s.Equal("Backup dest", d.Name)
	_, key, err := services.Destinations().OutputURL(d)
	s.Require().NoError(err)
	s.Equal("stream-key-123", key)
	var n int64
	_ = q.Raw(`SELECT count(*) FROM users WHERE id = ?`, lateID).Scan(&n)
	s.Zero(n, "accounts made after the backup are gone")
	s.FileExists(services.Media().Abs(rel), "media files come back")
	s.Equal("mail-secret", facades.Config().GetString("mail.password"))

	// The owner signs in with the password from the backup.
	t := &TeamSuite{TestCase: s.TestCase, acc: s.acc}
	t.SetT(s.T())
	_, status := t.login(ownerEmail, "account-password-123")
	s.Equal(200, status)

	_, _ = q.Exec(`DELETE FROM users WHERE id = ?`, ownerID)
	_ = os.Remove(services.Media().Abs(rel))
}
