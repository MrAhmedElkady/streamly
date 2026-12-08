package models

import (
	"github.com/google/uuid"
	"github.com/goravel/framework/contracts/database/orm"
	frameworkorm "github.com/goravel/framework/database/orm"
)

// Model is the base for Streamly tables: a UUIDv7 primary key (time ordered,
// safe to expose) plus created_at/updated_at.
type Model struct {
	ID string `gorm:"type:uuid;primaryKey" json:"id"`
	frameworkorm.Timestamps
}

// NewID returns a new UUIDv7 string.
func NewID() string {
	return uuid.Must(uuid.NewV7()).String()
}

// DispatchesEvents assigns a UUIDv7 before insert when none was set.
func (m *Model) DispatchesEvents() map[orm.EventType]func(orm.Event) error {
	return map[orm.EventType]func(orm.Event) error{
		orm.EventCreating: func(event orm.Event) error {
			if id, _ := event.GetAttribute("id").(string); id == "" {
				event.SetAttribute("id", NewID())
			}
			return nil
		},
	}
}
