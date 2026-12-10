package services

import (
	"crypto/rand"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/goravel/framework/support/carbon"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
)

// API tokens let scripts, bots and other apps use the API without a browser
// session: "Authorization: Bearer stly_…". A token acts as its user, limited
// to the abilities chosen when it was made (never more than the user has
// now). Only a SHA-256 hash is stored; the token is shown once.

const TokenPrefix = "stly_"

// TokenScopes are the presets offered in the panel.
var TokenScopes = map[string][]string{
	// Everything the user can do (except managing tokens and accounts).
	"full": {authz.Wildcard},
	// Watch only.
	"read": {"broadcasts.view", "sources.view", "destinations.view", "media.view", "overlays.view", "servers.view", "analytics.view"},
	// Watch and start/stop broadcasts, change on-air text.
	"control": {"broadcasts.view", "broadcasts.control", "sources.view", "destinations.view", "overlays.view", "servers.view"},
}

// Abilities a token can never use, even with "full": tokens can't mint
// tokens or manage accounts (a leaked token must not be able to persist).
var tokenForbidden = []string{"api_tokens.manage", "users.manage"}

type APIToken struct {
	ID         string           `json:"id"`
	UserID     string           `json:"user_id"`
	Name       string           `json:"name"`
	Abilities  []string         `json:"abilities"`
	Prefix     string           `json:"prefix"` // first characters, to recognise it
	LastUsedAt *carbon.DateTime `json:"last_used_at"`
	ExpiresAt  *carbon.DateTime `json:"expires_at"`
	RevokedAt  *carbon.DateTime `json:"revoked_at"`
	CreatedAt  *carbon.DateTime `json:"created_at"`
}

type TokenInput struct {
	Name string `json:"name"`
	// Scope is full | read | control | custom; custom uses Abilities.
	Scope     string   `json:"scope"`
	Abilities []string `json:"abilities"`
	// ExpiresInDays: 0 = never.
	ExpiresInDays int `json:"expires_in_days"`
}

func randomToken() (string, error) {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 40)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		b[i] = alphabet[n.Int64()]
	}
	return TokenPrefix + string(b), nil
}

// CreateToken makes a token for userID and returns it with the secret,
// which is never available again.
func CreateToken(userID string, in TokenInput) (*APIToken, string, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		return nil, "", fieldError("name", "Enter a name up to 80 characters, such as \"Telegram bot\".")
	}
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
		return nil, "", fieldError("expires_in_days", "Choose 0 (never) or up to 3650 days.")
	}
	var abilities []string
	switch in.Scope {
	case "", "full":
		abilities = TokenScopes["full"]
	case "read", "control":
		abilities = TokenScopes[in.Scope]
	case "custom":
		known := map[string]bool{}
		for _, p := range authz.Permissions {
			known[p.Key] = true
		}
		for _, a := range in.Abilities {
			if !known[a] || slices.Contains(tokenForbidden, a) {
				return nil, "", fieldError("abilities", "Unknown or not allowed permission: "+a)
			}
			if !slices.Contains(abilities, a) {
				abilities = append(abilities, a)
			}
		}
		if len(abilities) == 0 {
			return nil, "", fieldError("abilities", "Choose at least one permission.")
		}
	default:
		return nil, "", fieldError("scope", "Choose full, read, control or custom.")
	}
	var count int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM api_tokens WHERE user_id = ? AND revoked_at IS NULL`, userID).Scan(&count)
	if count >= 50 {
		return nil, "", &ConflictError{Message: "You have 50 active tokens. Revoke some first."}
	}
	raw, err := randomToken()
	if err != nil {
		return nil, "", err
	}
	ab, _ := json.Marshal(abilities)
	id := models.NewID()
	var expires *carbon.DateTime
	if in.ExpiresInDays > 0 {
		expires = carbon.NewDateTime(carbon.FromStdTime(time.Now().UTC().AddDate(0, 0, in.ExpiresInDays)))
	}
	if _, err := facades.Orm().Query().Exec(`INSERT INTO api_tokens (id, user_id, name, prefix, token_hash, abilities, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, userID, in.Name, raw[:len(TokenPrefix)+4], hashToken(raw), string(ab), expires); err != nil {
		return nil, "", err
	}
	t, err := findToken(id)
	return t, raw, err
}

type tokenRow struct {
	ID         string
	UserID     string
	Name       string
	Prefix     string
	Abilities  string
	LastUsedAt *carbon.DateTime
	ExpiresAt  *carbon.DateTime
	RevokedAt  *carbon.DateTime
	CreatedAt  *carbon.DateTime
}

func (r tokenRow) token() *APIToken {
	t := &APIToken{ID: r.ID, UserID: r.UserID, Name: r.Name, Prefix: r.Prefix, LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt, RevokedAt: r.RevokedAt, CreatedAt: r.CreatedAt}
	_ = json.Unmarshal([]byte(r.Abilities), &t.Abilities)
	return t
}

func findToken(id string) (*APIToken, error) {
	var rows []tokenRow
	if err := facades.Orm().Query().Raw(`SELECT id, user_id, name, prefix, abilities, last_used_at, expires_at, revoked_at, created_at FROM api_tokens WHERE id = ?`, id).Scan(&rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return rows[0].token(), nil
}

// ListTokens returns a user's tokens, newest first (revoked ones included
// for 30 days, so it's clear what happened).
func ListTokens(userID string) ([]*APIToken, error) {
	var rows []tokenRow
	err := facades.Orm().Query().Raw(`SELECT id, user_id, name, prefix, abilities, last_used_at, expires_at, revoked_at, created_at FROM api_tokens
		WHERE user_id = ? AND (revoked_at IS NULL OR revoked_at > ago(30 * 86400)) ORDER BY created_at DESC`, userID).Scan(&rows)
	out := make([]*APIToken, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.token())
	}
	return out, err
}

// RevokeToken revokes one of userID's tokens.
func RevokeToken(userID, id string) error {
	res, err := facades.Orm().Query().Exec(`UPDATE api_tokens SET revoked_at = ?, updated_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
		carbon.NewDateTime(carbon.Now()), carbon.NewDateTime(carbon.Now()), id, userID)
	if err != nil {
		return err
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	tokenCache.Delete(id)
	return nil
}

var (
	tokenCache sync.Map // token id → time of the last last_used_at write
)

// VerifyToken checks a bearer token. It returns the token and the user's
// permissions narrowed to the token's abilities.
func VerifyToken(raw string) (*APIToken, *models.User, []string, error) {
	if !strings.HasPrefix(raw, TokenPrefix) || len(raw) != len(TokenPrefix)+40 {
		return nil, nil, nil, ErrNotFound
	}
	var rows []tokenRow
	if err := facades.Orm().Query().Raw(`SELECT id, user_id, name, prefix, abilities, last_used_at, expires_at, revoked_at, created_at FROM api_tokens
		WHERE token_hash = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`, hashToken(raw), carbon.NewDateTime(carbon.Now())).Scan(&rows); err != nil || len(rows) == 0 {
		return nil, nil, nil, ErrNotFound
	}
	t := rows[0].token()
	var user models.User
	if err := facades.Orm().Query().Where("id", t.UserID).First(&user); err != nil || user.ID == "" || user.IsDisabled() || AccountClosed(user.ID) != "" {
		return nil, nil, nil, ErrNotFound
	}
	granted, err := NewAuthzService().Permissions(user.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	perms := NarrowPermissions(granted, t.Abilities)

	// last_used_at at most once a minute per token.
	if last, ok := tokenCache.Load(t.ID); !ok || time.Since(last.(time.Time)) > time.Minute {
		tokenCache.Store(t.ID, time.Now())
		_, _ = facades.Orm().Query().Exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, carbon.NewDateTime(carbon.Now()), t.ID)
	}
	return t, &user, perms, nil
}

// NarrowPermissions is what a token may do: the user's permissions that the
// token's abilities allow, minus what tokens may never do.
func NarrowPermissions(granted, abilities []string) []string {
	userAll := slices.Contains(granted, authz.Wildcard)
	tokenAll := slices.Contains(abilities, authz.Wildcard)
	var out []string
	add := func(p string) {
		if !slices.Contains(tokenForbidden, p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if userAll {
		// Expand the wildcard so the forbidden ones can be left out.
		if tokenAll {
			for _, p := range authz.Permissions {
				add(p.Key)
			}
		} else {
			for _, a := range abilities {
				add(a)
			}
		}
	} else {
		for _, p := range granted {
			if tokenAll || slices.Contains(abilities, p) {
				add(p)
			}
		}
	}
	if out == nil {
		out = []string{}
	}
	return out
}
