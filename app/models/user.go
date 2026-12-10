package models

import (
	frameworkorm "github.com/goravel/framework/database/orm"
	"github.com/goravel/framework/support/carbon"
)

type User struct {
	Model
	Name        string           `json:"name"`
	Email       string           `json:"email"`
	Password    string           `json:"-"`
	Timezone    string           `json:"timezone"`
	Preferences map[string]any   `gorm:"serializer:json" json:"preferences"`
	LastLoginAt *carbon.DateTime `json:"last_login_at"`
	DisabledAt  *carbon.DateTime `json:"disabled_at"`
	PlanID      *string          `json:"plan_id"`
	ExpiresAt   *carbon.DateTime `json:"expires_at"`
	CreatedBy   *string          `json:"created_by"`
	AccountID   *string          `json:"account_id"` // the account (team) the user belongs to
	Notes       string           `json:"notes"`
	Plan        *Plan            `gorm:"foreignKey:PlanID" json:"plan,omitempty"`
	Roles       []*Role          `gorm:"many2many:user_roles" json:"roles,omitempty"`
	frameworkorm.SoftDeletes
}

func (u *User) IsDisabled() bool {
	return u.DisabledAt != nil
}

// IsExpired reports whether the account's plan period has ended.
func (u *User) IsExpired() bool {
	return u.ExpiresAt != nil && u.ExpiresAt.Lt(carbon.Now())
}

// Plan is a package of limits for customer accounts. Zero means unlimited.
type Plan struct {
	Model
	Name              string `json:"name"`
	Description       string `json:"description"`
	MaxLiveBroadcasts int    `json:"max_live_broadcasts"`
	MaxBroadcasts     int    `json:"max_broadcasts"`
	MaxMembers        int    `json:"max_members"`
	MaxSources        int    `json:"max_sources"`
	MaxDestinations   int    `json:"max_destinations"`
	MaxStorageMB      int    `gorm:"column:max_storage_mb" json:"max_storage_mb"`
	MaxHeight         int    `json:"max_height"`
	MaxBitrateKbps    int    `json:"max_bitrate_kbps"`
	DurationDays      int    `json:"duration_days"`
}
