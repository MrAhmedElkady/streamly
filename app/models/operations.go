package models

import "github.com/goravel/framework/support/carbon"

type Notification struct {
	ID        string           `gorm:"type:uuid;primaryKey" json:"id"`
	OwnerID   *string          `json:"owner_id"`
	Type      string           `json:"type"`
	Severity  string           `json:"severity"`
	Title     string           `json:"title"`
	Body      string           `json:"body"`
	Link      *string          `json:"link"`
	Data      map[string]any   `gorm:"serializer:json" json:"data"`
	CreatedAt *carbon.DateTime `gorm:"autoCreateTime" json:"created_at"`
}

type NotificationChannel struct {
	Model
	Type             string           `json:"type"`
	Name             string           `json:"name"`
	ConfigCiphertext string           `json:"-"`
	ConfigKeyVersion int16            `json:"-"`
	ConfigHint       string           `json:"hint"`
	OwnerID          *string          `json:"owner_id"`
	AllAccounts      bool             `json:"all_accounts"` // staff: every account's events, not only their own
	Enabled          bool             `json:"enabled"`
	LastError        *string          `json:"last_error"`
	LastSentAt       *carbon.DateTime `json:"last_sent_at"`
}

type BroadcastSchedule struct {
	Model
	BroadcastID     string           `gorm:"type:uuid" json:"broadcast_id"`
	Kind            string           `json:"kind"`
	Timezone        string           `json:"timezone"`
	StartsAt        *carbon.DateTime `json:"starts_at"`
	RRule           *string          `gorm:"column:rrule" json:"rrule"`
	DurationSeconds *int             `json:"duration_seconds"`
	NextRunAt       *carbon.DateTime `json:"next_run_at"`
	LastTriggeredAt *carbon.DateTime `json:"last_triggered_at"`
	StopAt          *carbon.DateTime `json:"stop_at"`
	Enabled         bool             `json:"enabled"`
	CreatedBy       *string          `gorm:"type:uuid" json:"created_by"`
}

type Playlist struct {
	Model
	OwnerID *string         `json:"owner_id"`
	Name    string          `json:"name"`
	Loop    bool            `json:"loop"`
	Items   []*PlaylistItem `gorm:"foreignKey:PlaylistID" json:"items,omitempty"`
}

type PlaylistItem struct {
	ID           string `gorm:"type:uuid;primaryKey" json:"id"`
	PlaylistID   string `gorm:"type:uuid" json:"playlist_id"`
	MediaAssetID string `gorm:"type:uuid" json:"media_asset_id"`
	Position     int    `json:"position"`
}
