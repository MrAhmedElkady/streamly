package services

import (
	"fmt"
	"sync"

	"github.com/goravel/framework/contracts/database/orm"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/platform"
)

// Account is who a request acts for. Staff (AllAccounts) see every row;
// everyone else sees only rows whose owner_id is theirs. The zero value is
// the system (scheduler, recovery): it sees everything.
type Account struct {
	UserID string
	All    bool
}

// SystemAccount is used by background work that is not tied to a user.
var SystemAccount = Account{All: true}

// AccountFor builds the account for a user and their permissions.
func AccountFor(userID string, perms []string) Account {
	return Account{UserID: userID, All: authz.Allows(perms, authz.AllAccounts)}
}

// AccountOf loads the account of a user (bot, API tokens).
func AccountOf(userID string) (Account, error) {
	perms, err := NewAuthzService().Permissions(userID)
	if err != nil {
		return Account{}, err
	}
	return AccountFor(userID, perms), nil
}

// ownedTables maps a table to how its owner is found.
var ownedTables = map[string]string{
	"sources":             "SELECT owner_id FROM sources WHERE id = ?",
	"destinations":        "SELECT owner_id FROM destinations WHERE id = ?",
	"broadcasts":          "SELECT owner_id FROM broadcasts WHERE id = ?",
	"media_folders":       "SELECT owner_id FROM media_folders WHERE id = ?",
	"media_assets":        "SELECT owner_id FROM media_assets WHERE id = ?",
	"overlay_templates":   "SELECT owner_id FROM overlay_templates WHERE id = ?",
	"playlists":           "SELECT owner_id FROM playlists WHERE id = ?",
	"iptv_playlists":      "SELECT owner_id FROM iptv_playlists WHERE id = ?",
	"notifications":       "SELECT owner_id FROM notifications WHERE id = ?",
	"broadcast_schedules": "SELECT b.owner_id FROM broadcast_schedules s JOIN broadcasts b ON b.id = s.broadcast_id WHERE s.id = ?",
	"broadcast_runs":      "SELECT b.owner_id FROM broadcast_runs r JOIN broadcasts b ON b.id = r.broadcast_id WHERE r.id = ?",
}

// Owns reports whether the account may act on the row (it exists and is
// theirs, or the account sees everything).
func (a Account) Owns(table, id string) bool {
	q, ok := ownedTables[table]
	if !ok || id == "" {
		return false
	}
	var owners []struct{ OwnerID *string }
	if err := facades.Orm().Query().Raw(q, id).Scan(&owners); err != nil || len(owners) == 0 {
		return false
	}
	if a.All {
		return true
	}
	return owners[0].OwnerID != nil && *owners[0].OwnerID == a.UserID
}

// Check returns ErrNotFound unless the account owns every id (empty ids are
// skipped). Use it for ids that arrive in request bodies.
func (a Account) Check(table string, ids ...string) error {
	for _, id := range ids {
		if id != "" && !a.Owns(table, id) {
			return ErrNotFound
		}
	}
	return nil
}

// CheckField is Check that reports a validation error on field.
func (a Account) CheckField(field, table string, ids ...string) error {
	if a.Check(table, ids...) != nil {
		return fieldError(field, "Not found.")
	}
	return nil
}

// Scope limits a query on an owned table to the account's rows.
func (a Account) Scope(q orm.Query, column string) orm.Query {
	if a.All {
		return q
	}
	if column == "" {
		column = "owner_id"
	}
	return q.Where(column+" = ?", a.UserID)
}

// SQL returns a condition (and its argument) limiting raw SQL to the
// account's rows: " AND b.owner_id = ?" for column "b.owner_id", or "" when
// the account sees everything. Append args only when non-nil.
func (a Account) SQL(column string) (string, []any) {
	if a.All {
		return "", nil
	}
	return fmt.Sprintf(" AND %s = ?", column), []any{a.UserID}
}

// Owner is the owner_id for rows the account creates.
func (a Account) Owner() *string {
	if a.UserID == "" {
		return nil
	}
	id := a.UserID
	return &id
}

// ScopedTopics are realtime topics that carry every account's events. Staff
// subscribe to the plain topic; a customer subscribes to "<topic>:<user id>".
var ScopedTopics = map[string]bool{"overview": true, "notifications": true, "sources": true, "media": true}

// PublishOwned sends an event on topic (staff) and on the owner's copy of it.
func PublishOwned(topic string, owner *string, event string, data any, coalesce bool) {
	hub := platform.Get().Hub
	hub.Publish(topic, event, data, coalesce)
	if owner != nil && *owner != "" {
		hub.Publish(topic+":"+*owner, event, data, coalesce)
	}
}

var ownerCache sync.Map // broadcast id → owner id ("" for none)

// BroadcastOwner returns the owner of a broadcast (cached; owners never change).
func BroadcastOwner(broadcastID string) *string {
	if v, ok := ownerCache.Load(broadcastID); ok {
		return optional(v.(string))
	}
	var owner struct{ OwnerID *string }
	_ = facades.Orm().Query().Raw(`SELECT owner_id FROM broadcasts WHERE id = ?`, broadcastID).Scan(&owner)
	id := ""
	if owner.OwnerID != nil {
		id = *owner.OwnerID
	}
	ownerCache.Store(broadcastID, id)
	return optional(id)
}
