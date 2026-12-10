// Package telegram is a minimal Telegram Bot API client: long polling,
// messages with inline keyboards, and callback answers.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// BaseURL is the Bot API endpoint (tests point it at a fake server).
var BaseURL = "https://api.telegram.org"

type Client struct {
	token string
	http  *http.Client
}

func New(token string) *Client {
	return &Client{token: token, http: &http.Client{Timeout: 70 * time.Second}}
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"` // private | group | supergroup | channel
}

type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from"`
	Chat      Chat   `json:"chat"`
	Text      string `json:"text"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Keyboard is rows of inline buttons.
type Keyboard [][]Button

// APIError is an error answer from Telegram.
type APIError struct {
	Code        int
	Description string
}

func (e *APIError) Error() string { return fmt.Sprintf("telegram: %d %s", e.Code, e.Description) }

// call posts a method and decodes result into out. Errors never contain the token.
func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	body, _ := json.Marshal(params)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, BaseURL+"/bot"+c.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: bad request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New(strings.ReplaceAll(err.Error(), c.token, "****"))
	}
	defer res.Body.Close()
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
	}
	if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
		return fmt.Errorf("telegram: HTTP %d", res.StatusCode)
	}
	if !env.OK {
		return &APIError{Code: env.ErrorCode, Description: env.Description}
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

func (c *Client) GetMe(ctx context.Context) (*User, error) {
	var u User
	if err := c.call(ctx, "getMe", struct{}{}, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// DeleteWebhook makes long polling possible (Telegram refuses getUpdates
// while a webhook is set).
func (c *Client) DeleteWebhook(ctx context.Context) error {
	return c.call(ctx, "deleteWebhook", map[string]any{"drop_pending_updates": false}, nil)
}

// GetUpdates long-polls for up to timeout seconds.
func (c *Client) GetUpdates(ctx context.Context, offset int64, timeout int) ([]Update, error) {
	var ups []Update
	err := c.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": timeout,
		"allowed_updates": []string{"message", "callback_query"}}, &ups)
	return ups, err
}

func (c *Client) SetCommands(ctx context.Context, cmds map[string]string, order []string) error {
	list := make([]map[string]string, 0, len(order))
	for _, k := range order {
		list = append(list, map[string]string{"command": k, "description": cmds[k]})
	}
	return c.call(ctx, "setMyCommands", map[string]any{"commands": list}, nil)
}

func markup(kb Keyboard) any {
	if kb == nil {
		return nil
	}
	return map[string]any{"inline_keyboard": kb}
}

// SendMessage sends HTML text with an optional inline keyboard.
func (c *Client) SendMessage(ctx context.Context, chatID int64, html string, kb Keyboard) error {
	p := map[string]any{"chat_id": chatID, "text": html, "parse_mode": "HTML", "disable_web_page_preview": true}
	if kb != nil {
		p["reply_markup"] = markup(kb)
	}
	return c.call(ctx, "sendMessage", p, nil)
}

// EditMessage replaces a message's text and keyboard (button presses update
// the same message instead of adding new ones).
func (c *Client) EditMessage(ctx context.Context, chatID, messageID int64, html string, kb Keyboard) error {
	p := map[string]any{"chat_id": chatID, "message_id": messageID, "text": html, "parse_mode": "HTML", "disable_web_page_preview": true}
	if kb != nil {
		p["reply_markup"] = markup(kb)
	}
	err := c.call(ctx, "editMessageText", p, nil)
	var api *APIError
	if errors.As(err, &api) && strings.Contains(api.Description, "message is not modified") {
		return nil
	}
	return err
}

func (c *Client) AnswerCallback(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}
