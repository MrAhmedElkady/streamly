package feature

import (
	"context"
	"encoding/json"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/services"
	"streamly/internal/telegram"
	"streamly/tests"
)

// fakeTelegram is a Bot API stand-in: it hands queued updates to
// getUpdates and records every message the bot sends or edits.
type fakeTelegram struct {
	mu      sync.Mutex
	updates []map[string]any
	nextID  int64
	sent    []map[string]any
}

func (f *fakeTelegram) push(u map[string]any) {
	f.mu.Lock()
	f.nextID++
	u["update_id"] = f.nextID
	f.updates = append(f.updates, u)
	f.mu.Unlock()
}

func (f *fakeTelegram) ServeHTTP(w nethttp.ResponseWriter, r *nethttp.Request) {
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	body, _ := io.ReadAll(r.Body)
	var params map[string]any
	_ = json.Unmarshal(body, &params)
	result := any(true)
	switch method {
	case "getMe":
		result = map[string]any{"id": 42, "is_bot": true, "first_name": "Streamly", "username": "streamly_test_bot"}
	case "getUpdates":
		deadline := time.Now().Add(300 * time.Millisecond)
		for {
			f.mu.Lock()
			offset, _ := params["offset"].(float64)
			var out []map[string]any
			for _, u := range f.updates {
				if float64(u["update_id"].(int64)) >= offset {
					out = append(out, u)
				}
			}
			f.mu.Unlock()
			if len(out) > 0 || time.Now().After(deadline) {
				result = out
				if out == nil {
					result = []any{}
				}
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	case "sendMessage", "editMessageText":
		f.mu.Lock()
		f.sent = append(f.sent, params)
		f.mu.Unlock()
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

// waitFor returns the first message sent to chat containing text.
func (f *fakeTelegram) waitFor(t *testing.T, chat int64, text string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		for _, m := range f.sent {
			if int64(m["chat_id"].(float64)) == chat && strings.Contains(m["text"].(string)+mustJSON(m["reply_markup"]), text) {
				f.mu.Unlock()
				return m
			}
		}
		f.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no message to chat %d containing %q", chat, text)
	return nil
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func message(chat int64, text string) map[string]any {
	return map[string]any{"message": map[string]any{"message_id": 1, "text": text,
		"chat": map[string]any{"id": chat, "type": "private"}, "from": map[string]any{"id": chat, "first_name": "T", "username": "tester"}}}
}

func callback(chat int64, data string) map[string]any {
	return map[string]any{"callback_query": map[string]any{"id": "cb", "data": data, "from": map[string]any{"id": chat, "first_name": "T"},
		"message": map[string]any{"message_id": 5, "chat": map[string]any{"id": chat, "type": "private"}}}}
}

type TelegramBotSuite struct {
	suite.Suite
	tests.TestCase
	acc *AccountsSuite
}

func TestTelegramBotSuite(t *testing.T) { suite.Run(t, new(TelegramBotSuite)) }

func (s *TelegramBotSuite) SetupTest() {
	s.acc = &AccountsSuite{TestCase: s.TestCase}
	s.acc.SetT(s.T())
}

func (s *TelegramBotSuite) TearDownTest() {
	q := facades.Orm().Query()
	for _, id := range s.acc.users {
		_, _ = q.Exec(`DELETE FROM broadcasts WHERE owner_id = ?`, id)
		_, _ = q.Exec(`DELETE FROM notification_channels WHERE owner_id = ?`, id)
		_, _ = q.Exec(`DELETE FROM telegram_links WHERE user_id = ?`, id)
	}
	s.acc.TearDownTest()
	_, _ = services.SetBotToken(context.Background(), "", "")
}

func (s *TelegramBotSuite) TestBotLinksAndScopesToTheAccount() {
	fake := &fakeTelegram{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	old := telegram.BaseURL
	telegram.BaseURL = srv.URL
	defer func() { telegram.BaseURL = old }()

	name, err := services.SetBotToken(context.Background(), "123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ", "")
	s.Require().NoError(err)
	s.Equal("streamly_test_bot", name)

	aID, _ := s.acc.account(authz.RoleCustomer, nil)
	bID, _ := s.acc.account(authz.RoleCustomer, nil)
	var profileID string
	s.Require().NoError(facades.Orm().Query().Raw(`SELECT id FROM encoding_profiles LIMIT 1`).Scan(&profileID))
	aCast, bCast := models.NewID(), models.NewID()
	for id, owner := range map[string]string{aCast: aID, bCast: bID} {
		_, err := facades.Orm().Query().Exec(`INSERT INTO broadcasts (id, name, encoding_profile_id, owner_id) VALUES (?, ?, ?, ?)`, id, "Cast "+owner[:8], profileID, owner)
		s.Require().NoError(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go services.RunTelegramBot(ctx)

	// An unlinked chat is told how to link.
	fake.push(message(222, "/status"))
	fake.waitFor(s.T(), 222, "isn't linked")

	// A's code links chat 111 and gives A a Telegram alert channel.
	code, _ := services.CreateLinkCode(aID)
	fake.push(message(111, "/start "+code))
	fake.waitFor(s.T(), 111, "Linked to")
	var channels int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM notification_channels WHERE owner_id = ? AND type = 'telegram'`, aID).Scan(&channels)
	s.EqualValues(1, channels)

	// The code is single use.
	fake.push(message(333, "/start "+code))
	fake.waitFor(s.T(), 333, "expired or was already used")

	// A sees only A's broadcasts and can't open B's.
	fake.push(message(111, "/broadcasts"))
	list := fake.waitFor(s.T(), 111, "b:"+aCast)
	s.NotContains(mustJSON(list), bCast)
	fake.push(callback(111, "b:"+bCast))
	fake.waitFor(s.T(), 111, "doesn't exist any more")
	fake.push(callback(111, "s:"+bCast))
	time.Sleep(1500 * time.Millisecond)
	var status string
	_ = facades.Orm().Query().Raw(`SELECT status FROM broadcasts WHERE id = ?`, bCast).Scan(&status)
	s.Equal("draft", status, "A can't start B's broadcast")

	// Unlink stops answering.
	fake.push(message(111, "/unlink"))
	fake.waitFor(s.T(), 111, "no longer linked")
}
