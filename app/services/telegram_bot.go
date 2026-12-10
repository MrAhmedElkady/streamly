package services

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/goravel/framework/support/carbon"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/internal/telegram"
)

// The Streamly bot: one Telegram bot for the whole installation. The owner
// sets its token once (Settings → Telegram, or STREAMLY_TELEGRAM_BOT_TOKEN);
// every user links their own chat with a one-time code from the panel. The
// bot then shows and controls that user's broadcasts, with their
// permissions and their account's data only, and sends their notifications.
// It uses long polling, so the server needs no public HTTPS address.

const botSettingKey = "telegram_bot"

type botSetting struct {
	Ciphertext string `json:"ciphertext"`
	Version    int16  `json:"version"`
	Username   string `json:"username"`
}

var bot struct {
	mu       sync.Mutex
	loaded   bool
	token    string
	username string
	gen      int // bumped when the token changes: the poller restarts
}

func loadBot() {
	if bot.loaded {
		return
	}
	bot.loaded = true
	var raw string
	_ = facades.Orm().Query().Raw(`SELECT value FROM system_settings WHERE key = ?`, botSettingKey).Scan(&raw)
	var s botSetting
	if raw != "" && json.Unmarshal([]byte(raw), &s) == nil && s.Ciphertext != "" {
		if t, err := Open(s.Ciphertext, s.Version); err == nil {
			bot.token, bot.username = t, s.Username
			return
		}
	}
	if env, _ := facades.Config().Env("STREAMLY_TELEGRAM_BOT_TOKEN", "").(string); strings.TrimSpace(env) != "" {
		bot.token = strings.TrimSpace(env)
	}
}

// SystemBotToken is the Streamly bot's token, or "" when none is set up.
func SystemBotToken() string {
	bot.mu.Lock()
	defer bot.mu.Unlock()
	loadBot()
	return bot.token
}

func SystemBotConfigured() bool { return SystemBotToken() != "" }

// BotUsername is the bot's @name (without @), known once it connected.
func BotUsername() string {
	bot.mu.Lock()
	defer bot.mu.Unlock()
	loadBot()
	return bot.username
}

func botGeneration() int {
	bot.mu.Lock()
	defer bot.mu.Unlock()
	return bot.gen
}

func rememberBotUsername(name string) {
	bot.mu.Lock()
	bot.username = name
	bot.mu.Unlock()
}

// SetBotToken checks a token with Telegram and stores it encrypted; an
// empty token removes the bot.
func SetBotToken(ctx context.Context, token, userID string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		_, err := facades.Orm().Query().Exec(`DELETE FROM system_settings WHERE key = ?`, botSettingKey)
		bot.mu.Lock()
		bot.loaded, bot.token, bot.username = false, "", ""
		bot.gen++
		bot.mu.Unlock()
		return "", err
	}
	if !telegramToken(token) {
		return "", fieldError("token", "Enter the bot token from @BotFather (it looks like 123456:ABC…).")
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	me, err := telegram.New(token).GetMe(cctx)
	if err != nil {
		return "", fieldError("token", "Telegram didn't accept this token: "+err.Error())
	}
	ct, v, err := Seal(token)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(botSetting{Ciphertext: ct, Version: v, Username: me.Username})
	if _, err := facades.Orm().Query().Exec(`INSERT INTO system_settings (key, value, updated_by, updated_at) VALUES (?, ?, ?, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now()`, botSettingKey, string(b), optional(userID)); err != nil {
		return "", err
	}
	bot.mu.Lock()
	bot.loaded, bot.token, bot.username = true, token, me.Username
	bot.gen++
	bot.mu.Unlock()
	return me.Username, nil
}

// ---- linking

type TelegramLink struct {
	ID        string           `json:"id"`
	UserID    string           `json:"user_id"`
	ChatID    int64            `json:"chat_id"`
	Username  string           `json:"username"`
	FirstName string           `json:"first_name"`
	CreatedAt *carbon.DateTime `json:"created_at"`
}

func randomCode(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, n)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[k.Int64()]
	}
	return string(b)
}

// CreateLinkCode returns a one-time code (valid 15 minutes) that links the
// chat it's sent from to userID.
func CreateLinkCode(userID string) (string, time.Time) {
	code := randomCode(10)
	exp := time.Now().Add(15 * time.Minute)
	_ = facades.Cache().Put("tg-link:"+code, userID, 15*time.Minute)
	return code, exp
}

func TelegramLinks(userID string) []TelegramLink {
	var out []TelegramLink
	_ = facades.Orm().Query().Raw(`SELECT id, user_id, chat_id, username, first_name, created_at FROM telegram_links WHERE user_id = ? ORDER BY created_at`, userID).Scan(&out)
	if out == nil {
		out = []TelegramLink{}
	}
	return out
}

func Unlink(userID, id string) error {
	var link TelegramLink
	_ = facades.Orm().Query().Raw(`SELECT id, chat_id FROM telegram_links WHERE id = ? AND user_id = ?`, id, userID).Scan(&link)
	if link.ID == "" {
		return ErrNotFound
	}
	_, err := facades.Orm().Query().Exec(`DELETE FROM telegram_links WHERE id = ?`, id)
	if t := SystemBotToken(); t != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = telegram.New(t).SendMessage(ctx, link.ChatID, "This chat was unlinked from Streamly.", nil)
		}()
	}
	return err
}

func linkedUser(chatID int64) string {
	var id string
	_ = facades.Orm().Query().Raw(`SELECT user_id FROM telegram_links WHERE chat_id = ?`, chatID).Scan(&id)
	return id
}

// link connects chat to the user behind code, and gives them a Telegram
// notification channel through the bot if they have none for this chat.
func link(code string, chat telegram.Chat, from *telegram.User) (string, error) {
	key := "tg-link:" + strings.ToUpper(strings.TrimSpace(code))
	userID, _ := facades.Cache().Get(key).(string)
	if userID == "" {
		return "", errors.New("expired")
	}
	facades.Cache().Forget(key)
	username, first := "", ""
	if from != nil {
		username, first = from.Username, from.FirstName
	}
	if _, err := facades.Orm().Query().Exec(`INSERT INTO telegram_links (id, user_id, chat_id, username, first_name) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (chat_id) DO UPDATE SET user_id = EXCLUDED.user_id, username = EXCLUDED.username, first_name = EXCLUDED.first_name, updated_at = now()`,
		models.NewID(), userID, chat.ID, username, first); err != nil {
		return "", err
	}
	acc, err := AccountOf(userID)
	if err == nil && acc.UserID != "" {
		chatStr := strconv.FormatInt(chat.ID, 10)
		var n int64
		_ = facades.Orm().Query().Raw(`SELECT count(*) FROM notification_channels WHERE owner_id = ? AND type = 'telegram' AND config_hint LIKE ?`,
			userID, "chat "+chatStr+"%").Scan(&n)
		if n == 0 {
			cfg, _ := json.Marshal(TelegramConfig{ChatID: chatStr})
			events := []string{"broadcast.failed", "broadcast.reconnecting", "broadcast.recovered", "destination.failed", "source.unavailable",
				"account.expiring", "account.expired"}
			if acc.All {
				events = append(events, "server.offline")
			}
			name := "Telegram"
			if username != "" {
				name += " @" + username
			}
			_, _ = Notify().SaveChannel(acc, "", ChannelInput{Type: "telegram", Name: name, Config: cfg, Events: events})
		}
	}
	return userID, nil
}

// ---- the bot

// RunTelegramBot polls Telegram for messages until ctx ends, restarting
// whenever the token changes.
func RunTelegramBot(ctx context.Context) {
	logger := facades.Log()
	for ctx.Err() == nil {
		token, gen := SystemBotToken(), botGeneration()
		if token == "" {
			sleepCtx(ctx, 10*time.Second)
			continue
		}
		c := telegram.New(token)
		me, err := c.GetMe(ctx)
		if err != nil {
			logger.Warning("telegram bot: " + err.Error())
			sleepCtx(ctx, 30*time.Second)
			continue
		}
		rememberBotUsername(me.Username)
		_ = c.DeleteWebhook(ctx)
		_ = c.SetCommands(ctx, botCommands, botCommandOrder)
		b := &botRunner{c: c, me: me}
		var offset int64
		for ctx.Err() == nil && gen == botGeneration() {
			ups, err := c.GetUpdates(ctx, offset, 25)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				logger.Warning("telegram bot: " + err.Error())
				sleepCtx(ctx, 10*time.Second)
				continue
			}
			for _, u := range ups {
				offset = u.UpdateID + 1
				go b.handle(u) // a slow start must not hold up other chats
			}
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

var botCommands = map[string]string{
	"status":     "What's on air now",
	"broadcasts": "All your broadcasts, with start and stop",
	"plan":       "Your plan and usage",
	"help":       "What this bot can do",
	"unlink":     "Disconnect this chat from Streamly",
}

var botCommandOrder = []string{"status", "broadcasts", "plan", "help", "unlink"}

type botRunner struct {
	c  *telegram.Client
	me *telegram.User
}

// botUser is the Streamly user behind a chat.
type botUser struct {
	user  models.User
	perms []string
	acc   Account
}

func (u *botUser) can(p string) bool {
	for _, g := range u.perms {
		if g == "*" || g == p {
			return true
		}
	}
	return false
}

func loadBotUser(chatID int64) (*botUser, string) {
	id := linkedUser(chatID)
	if id == "" {
		return nil, "This chat isn't linked to a Streamly account. In Streamly, open Settings → Telegram and press <b>Link Telegram</b>."
	}
	var u models.User
	if err := facades.Orm().Query().Where("id", id).First(&u); err != nil || u.ID == "" {
		return nil, "This Streamly account no longer exists."
	}
	if u.IsDisabled() {
		return nil, "This Streamly account is disabled."
	}
	if msg := AccountClosed(u.ID); msg != "" {
		return nil, msg
	}
	perms, err := NewAuthzService().Permissions(u.ID)
	if err != nil {
		return nil, "Streamly couldn't load your permissions. Try again in a moment."
	}
	return &botUser{user: u, perms: perms, acc: AccountFor(u.ID, perms)}, ""
}

func (b *botRunner) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}

func (b *botRunner) handle(u telegram.Update) {
	defer func() {
		if r := recover(); r != nil {
			facades.Log().Error(fmt.Sprintf("telegram bot: panic: %v", r))
		}
	}()
	switch {
	case u.Message != nil:
		b.onMessage(u.Message)
	case u.CallbackQuery != nil:
		b.onCallback(u.CallbackQuery)
	}
}

func (b *botRunner) send(chatID int64, text string, kb telegram.Keyboard) {
	ctx, cancel := b.ctx()
	defer cancel()
	if err := b.c.SendMessage(ctx, chatID, text, kb); err != nil {
		facades.Log().Warning("telegram bot: send: " + err.Error())
	}
}

func (b *botRunner) onMessage(m *telegram.Message) {
	if m.Chat.Type != "private" {
		return // control stays in private chats; groups get notifications only
	}
	text := strings.TrimSpace(m.Text)
	cmd, arg, _ := strings.Cut(text, " ")
	cmd = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(cmd, "/"), "@"+strings.ToLower(b.me.Username)))
	if i := strings.Index(cmd, "@"); i >= 0 {
		cmd = cmd[:i]
	}
	if cmd == "start" && strings.TrimSpace(arg) != "" {
		userID, err := link(arg, m.Chat, m.From)
		if err != nil {
			b.send(m.Chat.ID, "That link code has expired or was already used. Make a new one in Streamly → Settings → Telegram.", nil)
			return
		}
		var name string
		_ = facades.Orm().Query().Raw(`SELECT name FROM users WHERE id = ?`, userID).Scan(&name)
		b.send(m.Chat.ID, fmt.Sprintf("✅ Linked to <b>%s</b> on Streamly.\n\nYou'll get your alerts here, and you can run your broadcasts from this chat.", html.EscapeString(name)), mainMenu())
		return
	}
	u, msg := loadBotUser(m.Chat.ID)
	if u == nil {
		b.send(m.Chat.ID, msg, nil)
		return
	}
	switch cmd {
	case "status", "start", "menu":
		text, kb := b.statusView(u)
		b.send(m.Chat.ID, text, kb)
	case "broadcasts", "list":
		text, kb := b.listView(u, 0)
		b.send(m.Chat.ID, text, kb)
	case "plan":
		b.send(m.Chat.ID, b.planView(u), mainMenu())
	case "unlink":
		_, _ = facades.Orm().Query().Exec(`DELETE FROM telegram_links WHERE chat_id = ?`, m.Chat.ID)
		b.send(m.Chat.ID, "This chat is no longer linked to Streamly. Your Telegram alert channel stays in Settings → Notifications; delete it there if you don't want alerts here.", nil)
	default:
		b.send(m.Chat.ID, helpText, mainMenu())
	}
}

const helpText = "<b>Streamly bot</b>\n\n" +
	"/status — what's on air now\n" +
	"/broadcasts — all your broadcasts; tap one to start, stop or restart it\n" +
	"/plan — your plan and usage\n" +
	"/unlink — disconnect this chat\n\n" +
	"Alerts you chose in Settings → Notifications arrive here too."

func mainMenu() telegram.Keyboard {
	return telegram.Keyboard{{{Text: "📡 On air", Data: "st"}, {Text: "📋 Broadcasts", Data: "l:0"}}}
}

func (b *botRunner) onCallback(q *telegram.CallbackQuery) {
	ctx, cancel := b.ctx()
	defer cancel()
	if q.Message == nil {
		_ = b.c.AnswerCallback(ctx, q.ID, "")
		return
	}
	chatID, msgID := q.Message.Chat.ID, q.Message.MessageID
	u, msg := loadBotUser(chatID)
	if u == nil {
		_ = b.c.AnswerCallback(ctx, q.ID, "Not linked")
		_ = b.c.EditMessage(ctx, chatID, msgID, msg, nil)
		return
	}
	action, arg, _ := strings.Cut(q.Data, ":")
	toast := ""
	var text string
	var kb telegram.Keyboard
	switch action {
	case "st":
		text, kb = b.statusView(u)
	case "l":
		page, _ := strconv.Atoi(arg)
		text, kb = b.listView(u, page)
	case "b":
		text, kb = b.detailView(u, arg)
	case "s", "r", "X":
		toast = b.control(u, action, arg)
		time.Sleep(time.Second) // let the status move before showing it
		text, kb = b.detailView(u, arg)
	case "x":
		text, kb = b.confirmStop(u, arg)
	default:
		text, kb = b.statusView(u)
	}
	_ = b.c.AnswerCallback(ctx, q.ID, toast)
	if err := b.c.EditMessage(ctx, chatID, msgID, text, kb); err != nil {
		facades.Log().Warning("telegram bot: edit: " + err.Error())
	}
}

func statusIcon(s string) string {
	switch s {
	case "live":
		return "🔴"
	case "starting", "reconnecting", "stopping":
		return "🟡"
	case "failed":
		return "⚠️"
	case "scheduled":
		return "🗓"
	default:
		return "⚪"
	}
}

func (b *botRunner) broadcasts(u *botUser, limit, offset int) ([]models.Broadcast, int64) {
	var list []models.Broadcast
	total, _ := u.acc.Scope(facades.Orm().Query(), "owner_id").Model(&models.Broadcast{}).Where("is_template", false).Count()
	_ = u.acc.Scope(facades.Orm().Query(), "owner_id").Where("is_template", false).
		Order("CASE status WHEN 'live' THEN 0 WHEN 'reconnecting' THEN 1 WHEN 'starting' THEN 1 WHEN 'failed' THEN 2 ELSE 3 END").
		Order("name").Offset(offset).Limit(limit).Find(&list)
	return list, total
}

func (b *botRunner) statusView(u *botUser) (string, telegram.Keyboard) {
	if !u.can("broadcasts.view") {
		return "Your account can't see broadcasts.", nil
	}
	var active []models.Broadcast
	_ = u.acc.Scope(facades.Orm().Query(), "owner_id").Where("is_template", false).
		Where("status IN ?", []string{"live", "starting", "reconnecting", "stopping", "failed"}).Order("name").Limit(20).Find(&active)
	var sb strings.Builder
	live := 0
	for _, x := range active {
		if x.Status == "live" {
			live++
		}
	}
	if live == 0 {
		sb.WriteString("Nothing is on air right now.")
	} else {
		fmt.Fprintf(&sb, "<b>%d on air</b>", live)
	}
	kb := telegram.Keyboard{}
	for _, x := range active {
		kb = append(kb, []telegram.Button{{Text: statusIcon(x.Status) + " " + x.Name, Data: "b:" + x.ID}})
	}
	if len(active) > 0 {
		sb.WriteString("\n\nTap a broadcast to control it.")
	}
	kb = append(kb, []telegram.Button{{Text: "🔄 Refresh", Data: "st"}, {Text: "📋 All broadcasts", Data: "l:0"}})
	return sb.String(), kb
}

const pageSize = 8

func (b *botRunner) listView(u *botUser, page int) (string, telegram.Keyboard) {
	if !u.can("broadcasts.view") {
		return "Your account can't see broadcasts.", nil
	}
	if page < 0 {
		page = 0
	}
	list, total := b.broadcasts(u, pageSize, page*pageSize)
	if total == 0 {
		return "You have no broadcasts yet. Create one in the Streamly panel.", mainMenu()
	}
	kb := telegram.Keyboard{}
	for _, x := range list {
		kb = append(kb, []telegram.Button{{Text: statusIcon(x.Status) + " " + x.Name, Data: "b:" + x.ID}})
	}
	var nav []telegram.Button
	if page > 0 {
		nav = append(nav, telegram.Button{Text: "◀️", Data: fmt.Sprintf("l:%d", page-1)})
	}
	if int64((page+1)*pageSize) < total {
		nav = append(nav, telegram.Button{Text: "▶️", Data: fmt.Sprintf("l:%d", page+1)})
	}
	if nav != nil {
		kb = append(kb, nav)
	}
	kb = append(kb, []telegram.Button{{Text: "🔄 Refresh", Data: fmt.Sprintf("l:%d", page)}, {Text: "📡 On air", Data: "st"}})
	pages := (total + pageSize - 1) / pageSize
	return fmt.Sprintf("<b>Your broadcasts</b> (%d) — page %d of %d", total, page+1, pages), kb
}

func (b *botRunner) find(u *botUser, id string) *models.Broadcast {
	if id == "" || !u.can("broadcasts.view") || !u.acc.Owns("broadcasts", id) {
		return nil
	}
	x, err := Broadcasts().Find(id)
	if err != nil {
		return nil
	}
	return x
}

func (b *botRunner) detailView(u *botUser, id string) (string, telegram.Keyboard) {
	x := b.find(u, id)
	if x == nil {
		return "That broadcast doesn't exist any more.", mainMenu()
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s <b>%s</b>\nStatus: %s", statusIcon(x.Status), html.EscapeString(x.Name), x.Status)
	var run models.BroadcastRun
	_ = facades.Orm().Query().Where("broadcast_id", x.ID).Order("started_at desc").First(&run)
	if run.ID != "" {
		if x.Status == "live" && run.LiveAt != nil {
			fmt.Fprintf(&sb, "\nOn air for %s", time.Since(run.LiveAt.StdTime()).Round(time.Minute))
		}
		if x.Status == "failed" && run.Error != nil {
			fmt.Fprintf(&sb, "\nError: %s", html.EscapeString(truncate(*run.Error, 300)))
		}
	}
	for _, s := range x.Sources {
		if s.Role == "primary" && s.Source != nil {
			fmt.Fprintf(&sb, "\nSource: %s", html.EscapeString(s.Source.Name))
		}
	}
	var dests []string
	for _, d := range x.Destinations {
		if d.Enabled && d.Destination != nil {
			dests = append(dests, d.Destination.Name)
		}
	}
	if len(dests) > 0 {
		fmt.Fprintf(&sb, "\nTo: %s", html.EscapeString(strings.Join(dests, ", ")))
	}
	kb := telegram.Keyboard{}
	if u.can("broadcasts.control") {
		switch x.Status {
		case "live", "starting", "reconnecting":
			kb = append(kb, []telegram.Button{{Text: "⏹ Stop", Data: "x:" + x.ID}, {Text: "🔁 Restart", Data: "r:" + x.ID}})
		case "stopping":
		default:
			kb = append(kb, []telegram.Button{{Text: "▶️ Start", Data: "s:" + x.ID}})
		}
	}
	kb = append(kb, []telegram.Button{{Text: "🔄 Refresh", Data: "b:" + x.ID}, {Text: "⬅️ Broadcasts", Data: "l:0"}})
	return sb.String(), kb
}

func (b *botRunner) confirmStop(u *botUser, id string) (string, telegram.Keyboard) {
	x := b.find(u, id)
	if x == nil || !u.can("broadcasts.control") {
		return "That broadcast doesn't exist any more.", mainMenu()
	}
	return fmt.Sprintf("Stop <b>%s</b>? It goes off air on every destination.", html.EscapeString(x.Name)),
		telegram.Keyboard{{{Text: "⏹ Yes, stop it", Data: "X:" + x.ID}, {Text: "Cancel", Data: "b:" + x.ID}}}
}

// control starts, restarts or stops a broadcast as the linked user.
func (b *botRunner) control(u *botUser, action, id string) string {
	if b.find(u, id) == nil {
		return "Not found"
	}
	if !u.can("broadcasts.control") {
		return "Your account can't start or stop broadcasts"
	}
	var err error
	name := map[string]string{"s": "started", "r": "restarted", "X": "stopped"}[action]
	switch action {
	case "s":
		_, err = Broadcasts().Start(id, "api", u.user.ID)
	case "r":
		err = Broadcasts().Restart(id, u.user.ID)
	case "X":
		err = Broadcasts().Stop(id, u.user.ID)
	}
	NewAuditService().Record(nil, AuditEntry{ActorID: u.user.ID, Action: "broadcast." + name, SubjectType: "broadcast", SubjectID: id,
		Changes: map[string]any{"via": "telegram", "ok": err == nil}})
	if err != nil {
		return truncate(userMessage(err), 190)
	}
	return "Broadcast " + name
}

func (b *botRunner) planView(u *botUser) string {
	m := MyAccount(u.user.ID)
	if all, _ := m["all_accounts"].(bool); all {
		return "Your account is staff: no plan limits."
	}
	usage, _ := m["usage"].(Usage)
	p, _ := m["plan"].(*models.Plan)
	var sb strings.Builder
	of := func(used int64, max int) string {
		if max > 0 {
			return fmt.Sprintf("%d of %d", used, max)
		}
		return strconv.FormatInt(used, 10)
	}
	if p == nil {
		sb.WriteString("<b>No plan</b> (no limits)")
	} else {
		fmt.Fprintf(&sb, "<b>%s plan</b>", html.EscapeString(p.Name))
	}
	if exp, ok := m["expires_at"].(*carbon.DateTime); ok && exp != nil {
		fmt.Fprintf(&sb, "\nEnds %s", exp.StdTime().Format("2 Jan 2006"))
		if expired, _ := m["expired"].(bool); expired {
			sb.WriteString(" — <b>expired</b>")
		}
	}
	var maxLive, maxSrc, maxDst, maxB int
	if p != nil {
		maxLive, maxSrc, maxDst, maxB = p.MaxLiveBroadcasts, p.MaxSources, p.MaxDestinations, p.MaxBroadcasts
	}
	fmt.Fprintf(&sb, "\n\nOn air: %s\nBroadcasts: %s\nSources: %s\nDestinations: %s\nMedia: %d MB",
		of(usage.LiveBroadcasts, maxLive), of(usage.Broadcasts, maxB), of(usage.Sources, maxSrc), of(usage.Destinations, maxDst), usage.StorageBytes>>20)
	if p != nil && p.MaxStorageMB > 0 {
		fmt.Fprintf(&sb, " of %d MB", p.MaxStorageMB)
	}
	return sb.String()
}
