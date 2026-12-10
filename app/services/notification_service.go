package services

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"

	contractsmail "github.com/goravel/framework/contracts/mail"
	"github.com/goravel/framework/support/carbon"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/monitoring"
)

// Event types that can notify. Rules subscribe channels to these.
// Staff events are about the servers, not an account: only staff channels
// can subscribe to them.
var NotificationEvents = []struct {
	Type, Label, Severity string
	Staff                 bool
}{
	{"broadcast.live", "A broadcast went live", "info", false},
	{"broadcast.stopped", "A broadcast was stopped", "info", false},
	{"broadcast.failed", "A broadcast failed and stopped retrying", "critical", false},
	{"broadcast.reconnecting", "A broadcast lost its stream and is retrying", "warning", false},
	{"broadcast.recovered", "A broadcast recovered after a failure", "info", false},
	{"destination.failed", "A destination keeps failing to connect", "warning", false},
	{"source.unavailable", "A source can't be reached", "warning", false},
	{"schedule.starting", "A scheduled broadcast is starting", "info", false},
	{"account.expiring", "The plan expires in 3 days or less", "warning", false},
	{"account.expired", "The plan expired and broadcasts were stopped", "critical", false},
	{"server.offline", "A server stopped reporting", "critical", true},
	{"host.cpu_high", "CPU above 90%", "warning", true},
	{"host.ram_high", "Memory above 90%", "warning", true},
	{"host.disk_high", "Storage above 90%", "warning", true},
}

func eventSeverity(t string) string {
	for _, e := range NotificationEvents {
		if e.Type == t {
			return e.Severity
		}
	}
	return "info"
}

// NotificationEvent is what the rest of Streamly emits.
type NotificationEvent struct {
	Type  string
	Title string
	Body  string
	Link  string         // in-app path, e.g. /broadcasts/<id>
	Data  map[string]any // context for webhooks
	// DedupeKey narrows throttling (e.g. per broadcast); empty = per event type.
	DedupeKey string
	// Owner is the account the event belongs to; empty = found from Data
	// (broadcast_id, source_id, destination_id) or a system event (staff only).
	Owner string
}

func (e NotificationEvent) owner() *string {
	if e.Owner != "" {
		return &e.Owner
	}
	for key, table := range map[string]string{"broadcast_id": "broadcasts", "source_id": "sources", "destination_id": "destinations"} {
		id, _ := e.Data[key].(string)
		if id == "" {
			continue
		}
		if table == "broadcasts" {
			return BroadcastOwner(id)
		}
		var row struct{ OwnerID *string }
		_ = facades.Orm().Query().Raw(`SELECT owner_id FROM `+table+` WHERE id = ?`, id).Scan(&row)
		return row.OwnerID
	}
	return nil
}

type NotificationService struct {
	p      *platform.Platform
	client *http.Client

	mu        sync.Mutex
	hostState map[string]bool // serverID|metric → currently above threshold
	hostCount map[string]int  // consecutive samples above threshold
}

var (
	notifyOnce     sync.Once
	notifyInstance *NotificationService
)

func Notify() *NotificationService {
	notifyOnce.Do(func() {
		p := platform.Get()
		notifyInstance = &NotificationService{
			p:         p,
			client:    &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: p.Policy.DialContext}},
			hostState: map[string]bool{}, hostCount: map[string]int{},
		}
	})
	return notifyInstance
}

// Emit records an in-app notification and delivers it to every channel with
// a matching rule, respecting each rule's throttle. Never blocks the caller.
func (s *NotificationService) Emit(e NotificationEvent) {
	go s.emit(e)
}

func (s *NotificationService) emit(e NotificationEvent) {
	n := models.Notification{ID: models.NewID(), Type: e.Type, Severity: eventSeverity(e.Type), Title: truncate(e.Title, 200),
		Body: truncate(e.Body, 2000), Data: e.Data, OwnerID: e.owner()}
	if e.Link != "" {
		n.Link = &e.Link
	}
	if n.Data == nil {
		n.Data = map[string]any{}
	}
	if err := facades.Orm().Query().Create(&n); err != nil {
		s.p.Logger.Error("store notification", "error", err)
		return
	}
	PublishOwned("notifications", n.OwnerID, "notification.new", n, false)

	var rules []struct {
		ChannelID       string
		ThrottleSeconds int
		OwnerID         *string
		AllAccounts     bool
	}
	_ = facades.Orm().Query().Raw(`SELECT r.channel_id, r.throttle_seconds, c.owner_id, c.all_accounts FROM notification_rules r
		JOIN notification_channels c ON c.id = r.channel_id
		WHERE r.enabled AND c.enabled AND r.event_type = ?`, e.Type).Scan(&rules)
	for _, r := range rules {
		if !channelGets(r.OwnerID, r.AllAccounts, n.OwnerID) {
			continue
		}
		key := fmt.Sprintf("notify:%s:%s:%s", r.ChannelID, e.Type, e.DedupeKey)
		if r.ThrottleSeconds > 0 && !facades.Cache().Add(key, "1", time.Duration(r.ThrottleSeconds)*time.Second) {
			s.recordDelivery(n.ID, r.ChannelID, "throttled", "")
			continue
		}
		err := s.deliver(r.ChannelID, &n)
		status, msg := "sent", ""
		if err != nil {
			status, msg = "failed", err.Error()
		}
		s.recordDelivery(n.ID, r.ChannelID, status, msg)
	}
}

// channelGets reports whether a channel receives an event of eventOwner: its
// own account's events always; everything else only on a staff channel set
// to cover every account.
func channelGets(channelOwner *string, allAccounts bool, eventOwner *string) bool {
	if channelOwner == nil {
		return true // a channel from before accounts (no owner): system-wide
	}
	if eventOwner != nil && *eventOwner == TenantOf(*channelOwner) {
		return true // the channel's user is on the team of the event's account
	}
	if !allAccounts {
		return false
	}
	acc, err := AccountOf(*channelOwner)
	return err == nil && acc.All
}

func (s *NotificationService) recordDelivery(notificationID, channelID, status, errMsg string) {
	var e any
	if errMsg != "" {
		e = truncate(errMsg, 1000)
	}
	_, _ = facades.Orm().Query().Exec(`INSERT INTO notification_deliveries (notification_id, channel_id, status, error) VALUES (?, ?, ?, ?)`,
		notificationID, channelID, status, e)
	update := map[string]any{}
	switch status {
	case "sent":
		update["last_sent_at"], update["last_error"] = carbon.NewDateTime(carbon.Now()), nil
	case "failed":
		update["last_error"] = e
	}
	if len(update) > 0 {
		_, _ = facades.Orm().Query().Model(&models.NotificationChannel{}).Where("id", channelID).Update(update)
	}
}

// ---- channel configuration

type EmailConfig struct {
	To []string `json:"to"`
}

type TelegramConfig struct {
	BotToken string `json:"bot_token"`
	ChatID   string `json:"chat_id"`
}

type WebhookConfig struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

type ChannelInput struct {
	Type    string          `json:"type"`
	Name    string          `json:"name"`
	Config  json.RawMessage `json:"config"` // omitted on update = keep
	Enabled *bool           `json:"enabled"`
	Events  []string        `json:"events"`
	// Throttle applies to all of the channel's rules (seconds).
	ThrottleSeconds *int `json:"throttle_seconds"`
	// AllAccounts (staff only): get every account's events, not only yours.
	AllAccounts *bool `json:"all_accounts"`
}

var telegramToken = func(t string) bool {
	parts := strings.SplitN(t, ":", 2)
	if len(parts) != 2 {
		return false
	}
	if _, err := strconv.Atoi(parts[0]); err != nil {
		return false
	}
	return len(parts[1]) >= 20 && !strings.ContainsAny(parts[1], "/?# ")
}

// validateConfig returns a display hint (never the secret) for the channel.
func (s *NotificationService) validateConfig(typ string, raw json.RawMessage) (string, error) {
	switch typ {
	case "email":
		var c EmailConfig
		if json.Unmarshal(raw, &c) != nil || len(c.To) == 0 || len(c.To) > 20 {
			return "", fieldError("config", "Enter one to 20 email addresses.")
		}
		for _, a := range c.To {
			if _, err := mail.ParseAddress(a); err != nil {
				return "", fieldError("config", fmt.Sprintf("%q isn't a valid email address.", a))
			}
		}
		return strings.Join(c.To, ", "), nil
	case "telegram":
		var c TelegramConfig
		if json.Unmarshal(raw, &c) != nil {
			return "", fieldError("config", "Enter the chat id.")
		}
		if c.BotToken == "" && !SystemBotConfigured() {
			return "", fieldError("config", "Enter the bot token from @BotFather (it looks like 123456:ABC…); this server has no Streamly bot set up.")
		}
		if c.BotToken != "" && !telegramToken(c.BotToken) {
			return "", fieldError("config", "Enter the bot token from @BotFather (it looks like 123456:ABC…).")
		}
		if _, err := strconv.ParseInt(strings.TrimPrefix(c.ChatID, "@"), 10, 64); err != nil && !strings.HasPrefix(c.ChatID, "@") {
			return "", fieldError("config", "Enter a numeric chat id or a @channelname.")
		}
		if c.BotToken == "" {
			return "chat " + c.ChatID + " via the Streamly bot", nil
		}
		return "chat " + c.ChatID, nil
	case "webhook":
		var c WebhookConfig
		if json.Unmarshal(raw, &c) != nil {
			return "", fieldError("config", "Enter the webhook URL.")
		}
		u, err := s.p.Policy.CheckURL(context.Background(), c.URL, "https", "http")
		if err != nil {
			return "", fieldError("config", "The webhook URL isn't allowed: "+err.Error())
		}
		if len(c.Secret) < 16 {
			return "", fieldError("config", "Use a signing secret of at least 16 characters.")
		}
		return u.Host, nil
	}
	return "", fieldError("type", "Choose email, Telegram or webhook.")
}

func (s *NotificationService) SaveChannel(acc Account, id string, in ChannelInput) (*models.NotificationChannel, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return nil, fieldError("name", "Enter a name up to 120 characters.")
	}
	for _, ev := range in.Events {
		if !knownEvent(ev) || (staffEvent(ev) && !acc.All) {
			return nil, fieldError("events", "Unknown event "+ev+".")
		}
	}
	var ch models.NotificationChannel
	if id != "" {
		if err := facades.Orm().Query().Where("id", id).First(&ch); err != nil || ch.ID == "" {
			return nil, ErrNotFound
		}
		in.Type = ch.Type
	} else {
		ch = models.NotificationChannel{Model: models.Model{ID: models.NewID()}, Type: in.Type, Enabled: true, OwnerID: optional(acc.UserID)}
		if len(in.Config) == 0 {
			return nil, fieldError("config", "Configure the channel.")
		}
	}
	if len(in.Config) > 0 {
		hint, err := s.validateConfig(in.Type, in.Config)
		if err != nil {
			return nil, err
		}
		ct, v, err := Seal(string(in.Config))
		if err != nil {
			return nil, err
		}
		ch.ConfigCiphertext, ch.ConfigKeyVersion, ch.ConfigHint = ct, v, hint
	}
	ch.Name = in.Name
	if in.AllAccounts != nil {
		ch.AllAccounts = *in.AllAccounts && acc.All
	}
	if in.Enabled != nil {
		ch.Enabled = *in.Enabled
	}
	q := facades.Orm().Query()
	var err error
	if id == "" {
		err = q.Create(&ch)
	} else {
		_, err = q.Model(&ch).Select("*").Update(&ch)
	}
	if err != nil {
		return nil, err
	}
	if in.Events != nil {
		throttle := 300
		if in.ThrottleSeconds != nil && *in.ThrottleSeconds >= 0 && *in.ThrottleSeconds <= 86400 {
			throttle = *in.ThrottleSeconds
		}
		_, _ = q.Exec(`DELETE FROM notification_rules WHERE channel_id = ?`, ch.ID)
		for _, ev := range in.Events {
			_, _ = q.Exec(`INSERT INTO notification_rules (id, channel_id, event_type, throttle_seconds) VALUES (?, ?, ?, ?)`,
				models.NewID(), ch.ID, ev, throttle)
		}
	}
	return &ch, nil
}

func staffEvent(t string) bool {
	for _, e := range NotificationEvents {
		if e.Type == t {
			return e.Staff
		}
	}
	return false
}

func knownEvent(t string) bool {
	for _, e := range NotificationEvents {
		if e.Type == t {
			return true
		}
	}
	return false
}

// TestChannel sends a test message through one channel.
func (s *NotificationService) TestChannel(id string) error {
	n := &models.Notification{Type: "test", Severity: "info", Title: "Streamly test notification",
		Body: "If you can read this, the channel works.", Data: map[string]any{}}
	return s.deliver(id, n)
}

func (s *NotificationService) deliver(channelID string, n *models.Notification) error {
	var ch models.NotificationChannel
	if err := facades.Orm().Query().Where("id", channelID).First(&ch); err != nil || ch.ID == "" {
		return ErrNotFound
	}
	raw, err := Open(ch.ConfigCiphertext, ch.ConfigKeyVersion)
	if err != nil {
		return err
	}
	link := ""
	if n.Link != nil {
		link = strings.TrimRight(facades.Config().GetString("http.url"), "/") + *n.Link
	}
	switch ch.Type {
	case "email":
		var c EmailConfig
		_ = json.Unmarshal([]byte(raw), &c)
		body := "<p>" + html.EscapeString(n.Body) + "</p>"
		if link != "" {
			body += `<p><a href="` + html.EscapeString(link) + `">Open in Streamly</a></p>`
		}
		return facades.Mail().To(c.To).Subject("[Streamly] " + n.Title).
			Content(contractsmail.Content{Html: body, Text: n.Body + "\n" + link}).Send()
	case "telegram":
		var c TelegramConfig
		_ = json.Unmarshal([]byte(raw), &c)
		text := "<b>" + html.EscapeString(n.Title) + "</b>\n" + html.EscapeString(n.Body)
		if link != "" {
			text += "\n" + html.EscapeString(link)
		}
		payload, _ := json.Marshal(map[string]any{"chat_id": c.ChatID, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true})
		if c.BotToken == "" {
			if c.BotToken = SystemBotToken(); c.BotToken == "" {
				return errors.New("the Streamly Telegram bot isn't set up on this server")
			}
		}
		return s.post("https://api.telegram.org/bot"+c.BotToken+"/sendMessage", payload, nil, c.BotToken)
	case "webhook":
		var c WebhookConfig
		_ = json.Unmarshal([]byte(raw), &c)
		payload, _ := json.Marshal(map[string]any{"id": n.ID, "type": n.Type, "severity": n.Severity, "title": n.Title,
			"body": n.Body, "link": link, "data": n.Data, "sent_at": time.Now().UTC()})
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(c.Secret))
		mac.Write([]byte(ts + "." + string(payload)))
		headers := map[string]string{"X-Streamly-Timestamp": ts, "X-Streamly-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil))}
		return s.post(c.URL, payload, headers, "")
	}
	return errors.New("unknown channel type")
}

func (s *NotificationService) post(url string, body []byte, headers map[string]string, secret string) error {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid URL")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Streamly-Notifications/1")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := s.client.Do(req)
	if err != nil {
		msg := err.Error()
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "****")
		}
		return errors.New(msg)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		msg := strings.TrimSpace(string(b))
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "****")
		}
		return fmt.Errorf("HTTP %d: %s", res.StatusCode, msg)
	}
	return nil
}

// ---- host thresholds

// CheckHostThresholds emits once when a metric stays above 90% for three
// samples, and re-arms after it drops below 85%.
func (s *NotificationService) CheckHostThresholds(serverID string, m monitoring.Metrics) {
	check := func(metric, eventType, label string, pct float64) {
		key := serverID + "|" + metric
		s.mu.Lock()
		fire := false
		switch {
		case pct >= 90:
			s.hostCount[key]++
			if s.hostCount[key] >= 3 && !s.hostState[key] {
				s.hostState[key] = true
				fire = true
			}
		case pct < 85:
			s.hostCount[key] = 0
			s.hostState[key] = false
		}
		s.mu.Unlock()
		if fire {
			var name string
			_ = facades.Orm().Query().Raw(`SELECT name FROM streaming_servers WHERE id = ?`, serverID).Scan(&name)
			s.Emit(NotificationEvent{Type: eventType, Title: fmt.Sprintf("%s on %s is at %.0f%%", label, name, pct),
				Body: "It has stayed above 90% for the last few samples.", Link: "/servers", DedupeKey: serverID,
				Data: map[string]any{"server_id": serverID, "percent": pct}})
		}
	}
	check("cpu", "host.cpu_high", "CPU", m.CPUPercent)
	check("ram", "host.ram_high", "Memory", m.RAMPercent())
	check("disk", "host.disk_high", "Storage", m.DiskPercent())
}

// CheckOfflineServers marks servers that stopped reporting and notifies once.
func (s *NotificationService) CheckOfflineServers() {
	var servers []models.StreamingServer
	_ = facades.Orm().Query().Where("status IN ?", []string{"online", "degraded"}).
		Where("last_heartbeat_at < ?", time.Now().Add(-30*time.Second)).Find(&servers)
	for _, srv := range servers {
		res, _ := facades.Orm().Query().Model(&models.StreamingServer{}).Where("id", srv.ID).Where("status <> ?", "offline").Update("status", "offline")
		if res != nil && res.RowsAffected > 0 {
			s.p.Hub.Publish("overview", "server.status", map[string]any{"server_id": srv.ID, "status": "offline"}, false)
			s.Emit(NotificationEvent{Type: "server.offline", Title: srv.Name + " stopped reporting",
				Body: "No heartbeat for 30 seconds. Broadcasts on it may have stopped.", Link: "/servers", DedupeKey: srv.ID,
				Data: map[string]any{"server_id": srv.ID}})
		}
	}
}

func ChannelResource(c *models.NotificationChannel) map[string]any {
	var events []string
	_ = facades.Orm().Query().Raw(`SELECT event_type FROM notification_rules WHERE channel_id = ? ORDER BY event_type`, c.ID).Pluck("event_type", &events)
	var throttle int
	_ = facades.Orm().Query().Raw(`SELECT COALESCE(max(throttle_seconds), 300) FROM notification_rules WHERE channel_id = ?`, c.ID).Scan(&throttle)
	if events == nil {
		events = []string{}
	}
	return map[string]any{"id": c.ID, "type": c.Type, "name": c.Name, "hint": c.ConfigHint, "enabled": c.Enabled,
		"events": events, "throttle_seconds": throttle, "all_accounts": c.AllAccounts, "last_error": c.LastError, "last_sent_at": c.LastSentAt, "created_at": c.CreatedAt}
}
