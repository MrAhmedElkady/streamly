package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	contractsmail "github.com/goravel/framework/contracts/mail"

	"streamly/app/facades"
)

// Server settings the owner changes from the panel.
//
// The address (domain with automatic HTTPS, or a bare port) needs root: it
// rewrites the service environment and Caddy. Like updates, the panel only
// writes a request file (<update dir>/reconfigure); install.sh's
// streamly-reconfigure path unit validates it and runs
// `install.sh --reconfigure`, which restarts Streamly and rolls back if it
// doesn't come back healthy.
//
// Email (SMTP) needs no root: it's stored in the database (password
// encrypted) and applied to the running process at once.

var reconfigureUnit = "/etc/systemd/system/streamly-reconfigure.path"

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

type ReconfigureStatus struct {
	State     string `json:"state"` // requested, running, succeeded, failed
	Domain    string `json:"domain"`
	Port      string `json:"port"`
	Message   string `json:"message"`
	UpdatedAt string `json:"updated_at"`
}

type ServerAddress struct {
	// Managed: installed with install.sh, so the panel can change the address.
	Managed bool               `json:"managed"`
	URL     string             `json:"url"`
	Domain  string             `json:"domain"` // "" = no domain (http://IP:PORT)
	Port    int                `json:"port"`
	HTTPS   bool               `json:"https"`
	Status  *ReconfigureStatus `json:"status"`
}

func CurrentAddress() ServerAddress {
	raw := facades.Config().GetString("http.url")
	port, _ := strconv.Atoi(fmt.Sprint(facades.Config().Env("APP_PORT", "3000")))
	a := ServerAddress{URL: raw, Port: port, Status: reconfigureStatus()}
	if u, err := url.Parse(raw); err == nil && u.Scheme == "https" {
		a.HTTPS, a.Domain = true, u.Hostname()
	}
	if Updates().Mode() == UpdateManaged {
		if _, err := os.Stat(reconfigureUnit); err == nil {
			a.Managed = true
		}
	}
	return a
}

func reconfigureStatus() *ReconfigureStatus {
	dir := Updates().dir()
	if _, err := os.Stat(filepath.Join(dir, "reconfigure")); err == nil {
		return &ReconfigureStatus{State: "requested", Message: "Waiting for the server to apply it"}
	}
	b, err := os.ReadFile(filepath.Join(dir, "reconfigure-status.json"))
	if err != nil {
		return nil
	}
	var st ReconfigureStatus
	if json.Unmarshal(b, &st) != nil {
		return nil
	}
	return &st
}

type AddressInput struct {
	Domain string `json:"domain"` // "" = no domain
	Port   int    `json:"port"`
}

type AddressCheck struct {
	NewURL  string   `json:"new_url"`
	IPs     []string `json:"ips,omitempty"` // what the domain resolves to now
	Warning string   `json:"warning,omitempty"`
}

// RequestAddress asks root to switch to a new domain and/or port.
func RequestAddress(ctx context.Context, in AddressInput) (*AddressCheck, error) {
	cur := CurrentAddress()
	if !cur.Managed {
		if Updates().Mode() == UpdateDocker {
			return nil, &ConflictError{Message: "This installation runs in Docker: change the domain and ports in docker-compose.yml."}
		}
		return nil, &ConflictError{Message: "This server wasn't set up with install.sh (or needs an update to it first). Run: sudo bash install.sh --reconfigure --domain NAME --port N"}
	}
	in.Domain = strings.ToLower(strings.TrimSpace(in.Domain))
	in.Domain = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(in.Domain, "https://"), "http://"), "/")
	if in.Domain != "" && (!domainRe.MatchString(in.Domain) || len(in.Domain) > 253) {
		return nil, fieldError("domain", "Enter a domain such as live.example.com, without http:// or a path.")
	}
	if in.Port == 0 {
		in.Port = cur.Port
	}
	if in.Port < 1024 || in.Port > 65535 {
		return nil, fieldError("port", "Use a port between 1024 and 65535.")
	}
	if in.Domain == cur.Domain && in.Port == cur.Port {
		return nil, fieldError("domain", "That's the current address.")
	}
	if st := reconfigureStatus(); st != nil && (st.State == "requested" || st.State == "running") {
		return nil, &ConflictError{Message: "A change is already being applied."}
	}
	if st := Updates().status(); st != nil && (st.State == "requested" || st.State == "running") {
		return nil, &ConflictError{Message: "An update is running. Try again when it's done."}
	}

	check := &AddressCheck{}
	if in.Domain != "" {
		check.NewURL = "https://" + in.Domain
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ips, err := net.DefaultResolver.LookupHost(lctx, in.Domain)
		cancel()
		if err != nil || len(ips) == 0 {
			return nil, fieldError("domain", "This domain doesn't resolve yet. Point its DNS A record at this server's IP, wait a few minutes, then try again.")
		}
		check.IPs = ips
		check.Warning = "The certificate is issued on the first visit; it can take a minute. Ports 80 and 443 must be open."
	} else {
		host := "SERVER-IP"
		if u, err := url.Parse(cur.URL); err == nil && !cur.HTTPS {
			host = u.Hostname()
		}
		check.NewURL = fmt.Sprintf("http://%s:%d", host, in.Port)
	}

	dir := Updates().dir()
	tmp, err := os.CreateTemp(dir, ".reconfigure-*")
	if err != nil {
		return nil, fmt.Errorf("write request: %w", err)
	}
	_, werr := fmt.Fprintf(tmp, "DOMAIN=%s\nPORT=%d\n", in.Domain, in.Port)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, err
	}
	// The path unit fires on the rename, when the request is complete.
	if err := os.Rename(tmp.Name(), filepath.Join(dir, "reconfigure")); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, err
	}
	return check, nil
}

// ---- email

const mailSettingKey = "mail"

type MailSettings struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"password,omitempty"` // write-only
	FromAddress string `json:"from_address"`
	FromName    string `json:"from_name"`
}

type storedMail struct {
	MailSettings
	PasswordCiphertext string `json:"password_ciphertext,omitempty"`
	PasswordVersion    int16  `json:"password_version,omitempty"`
}

func loadMail() (*storedMail, bool) {
	var raw string
	_ = facades.Orm().Query().Raw(`SELECT value FROM system_settings WHERE key = ?`, mailSettingKey).Scan(&raw)
	if raw == "" {
		return nil, false
	}
	var m storedMail
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil, false
	}
	return &m, true
}

// MailInfo is the current SMTP setup for the panel (never the password).
func MailInfo() map[string]any {
	cfg := facades.Config()
	m, fromPanel := loadMail()
	out := map[string]any{"host": cfg.GetString("mail.host"), "port": cfg.GetInt("mail.port"), "username": cfg.GetString("mail.username"),
		"from_address": cfg.GetString("mail.from.address"), "from_name": cfg.GetString("mail.from.name"),
		"has_password": cfg.GetString("mail.password") != "", "configured": cfg.GetString("mail.host") != "", "source": "environment"}
	if fromPanel && m != nil {
		out["source"] = "panel"
	}
	return out
}

// ApplyMailSettings puts the panel's SMTP settings (if any) into the running
// configuration. Called at start and after saving.
func ApplyMailSettings() {
	m, ok := loadMail()
	if !ok {
		return
	}
	cfg := facades.Config()
	cfg.Add("mail.host", m.Host)
	cfg.Add("mail.port", m.Port)
	cfg.Add("mail.username", m.Username)
	cfg.Add("mail.from.address", m.FromAddress)
	cfg.Add("mail.from.name", m.FromName)
	pw := ""
	if m.PasswordCiphertext != "" {
		pw, _ = Open(m.PasswordCiphertext, m.PasswordVersion)
	}
	cfg.Add("mail.password", pw)
}

// SaveMailSettings stores SMTP settings; an empty password keeps the
// current one; an empty host turns email off.
func SaveMailSettings(in MailSettings, userID string) error {
	in.Host = strings.TrimSpace(in.Host)
	in.FromAddress = strings.TrimSpace(in.FromAddress)
	in.FromName = strings.TrimSpace(in.FromName)
	in.Username = strings.TrimSpace(in.Username)
	if in.Host != "" {
		if strings.ContainsAny(in.Host, " /:") || len(in.Host) > 253 {
			return fieldError("host", "Enter the SMTP server name, such as smtp.gmail.com.")
		}
		if in.Port <= 0 || in.Port > 65535 {
			return fieldError("port", "Usually 587 (STARTTLS) or 465 (TLS).")
		}
		if _, err := mail.ParseAddress(in.FromAddress); err != nil {
			return fieldError("from_address", "Enter the address emails are sent from.")
		}
	}
	if in.FromName == "" {
		in.FromName = "Streamly"
	}
	st := storedMail{MailSettings: in}
	st.Password = ""
	if old, ok := loadMail(); ok && in.Password == "" {
		st.PasswordCiphertext, st.PasswordVersion = old.PasswordCiphertext, old.PasswordVersion
	} else if in.Password == "" && facades.Config().GetString("mail.password") != "" {
		// Moving from the environment to the panel: keep the env password.
		ct, v, err := Seal(facades.Config().GetString("mail.password"))
		if err != nil {
			return err
		}
		st.PasswordCiphertext, st.PasswordVersion = ct, v
	}
	if in.Password != "" {
		ct, v, err := Seal(in.Password)
		if err != nil {
			return err
		}
		st.PasswordCiphertext, st.PasswordVersion = ct, v
	}
	b, _ := json.Marshal(st)
	if _, err := facades.Orm().Query().Exec(`INSERT INTO system_settings (key, value, updated_by, updated_at) VALUES (?, ?, ?, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		mailSettingKey, string(b), optional(userID)); err != nil {
		return err
	}
	ApplyMailSettings()
	return nil
}

// SendTestMail sends a test message to the address.
func SendTestMail(to string) error {
	if facades.Config().GetString("mail.host") == "" {
		return &ConflictError{Message: "Set up the email server first."}
	}
	err := facades.Mail().To([]string{to}).Subject("[Streamly] Test email").
		Content(contractsmail.Content{Html: "<p>If you can read this, Streamly can send email.</p>", Text: "If you can read this, Streamly can send email."}).Send()
	if err != nil {
		return &ConflictError{Message: "The email server refused: " + truncate(err.Error(), 300)}
	}
	return nil
}

// SetUnitPathsForTest points the install.sh unit checks at test files.
func SetUnitPathsForTest(update, reconfigure string) func() {
	oldU, oldR := updaterUnit, reconfigureUnit
	updaterUnit, reconfigureUnit = update, reconfigure
	return func() { updaterUnit, reconfigureUnit = oldU, oldR }
}
