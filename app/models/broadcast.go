package models

import (
	frameworkorm "github.com/goravel/framework/database/orm"
	"github.com/goravel/framework/support/carbon"

	"streamly/internal/ffmpeg"
)

type StreamingServer struct {
	Model
	Name              string           `json:"name"`
	Description       string           `json:"description"`
	Kind              string           `json:"kind"`
	Hostname          string           `json:"hostname"`
	IPAddress         *string          `gorm:"column:ip_address" json:"ip_address"`
	OS                string           `gorm:"column:os" json:"os"`
	Arch              string           `json:"arch"`
	GoVersion         string           `json:"go_version"`
	FFmpegVersion     string           `gorm:"column:ffmpeg_version" json:"ffmpeg_version"`
	AgentVersion      string           `gorm:"column:agent_version" json:"agent_version"`
	CPUModel          string           `gorm:"column:cpu_model" json:"cpu_model"`
	CPUCores          int              `gorm:"column:cpu_cores" json:"cpu_cores"`
	RAMTotalBytes     int64            `gorm:"column:ram_total_bytes" json:"ram_total_bytes"`
	DiskTotalBytes    int64            `json:"disk_total_bytes"`
	Capabilities      map[string]any   `gorm:"serializer:json" json:"capabilities"`
	PublicKey         []byte           `json:"-"`
	Status            string           `json:"status"`
	MaxConcurrentRuns int              `json:"max_concurrent_runs"`
	Labels            map[string]any   `gorm:"serializer:json" json:"labels"`
	LastHeartbeatAt   *carbon.DateTime `json:"last_heartbeat_at"`
	frameworkorm.SoftDeletes
}

type EncodingProfile struct {
	Model
	Name     string              `json:"name"`
	IsSystem bool                `json:"is_system"`
	Video    ffmpeg.VideoProfile `gorm:"serializer:json" json:"video"`
	Audio    ffmpeg.AudioProfile `gorm:"serializer:json" json:"audio"`
}

func (p *EncodingProfile) Spec() ffmpeg.EncodingProfile {
	return ffmpeg.EncodingProfile{Video: p.Video, Audio: p.Audio}
}

// SourceOptions are per-source input settings.
type SourceOptions struct {
	TimeoutSeconds int  `json:"timeout_seconds,omitempty"`
	Reconnect      bool `json:"reconnect"`
	Loop           bool `json:"loop,omitempty"` // files
	// HTTP sources only. Many IPTV channels answer only to a given player
	// User-Agent or Referer (#EXTVLCOPT lines in M3U playlists).
	UserAgent string `json:"user_agent,omitempty"`
	Referer   string `json:"referer,omitempty"`
}

type Source struct {
	Model
	OwnerID          *string           `json:"owner_id"`
	Name             string            `json:"name"`
	Type             string            `json:"type"`
	URL              *string           `json:"-"` // exposed through a redacting resource
	FilePath         *string           `json:"-"`
	PlaylistID       *string           `gorm:"type:uuid" json:"playlist_id"`
	SecretCiphertext *string           `json:"-"`
	SecretKeyVersion *int16            `json:"-"`
	Options          SourceOptions     `gorm:"serializer:json" json:"options"`
	Probe            *ffmpeg.MediaInfo `gorm:"serializer:json" json:"probe"`
	HealthStatus     string            `json:"health_status"`
	LastError        *string           `json:"last_error"`
	LastCheckedAt    *carbon.DateTime  `json:"last_checked_at"`
	CreatedBy        *string           `gorm:"type:uuid" json:"created_by"`
	frameworkorm.SoftDeletes

	PendingPlaylist []string `gorm:"-" json:"-"`
}

type Destination struct {
	Model
	OwnerID             *string          `json:"owner_id"`
	Name                string           `json:"name"`
	Platform            string           `json:"platform"`
	RTMPURL             string           `gorm:"column:rtmp_url" json:"rtmp_url"`
	StreamKeyCiphertext *string          `json:"-"`
	StreamKeyKeyVersion *int16           `json:"-"`
	StreamKeyHint       *string          `json:"stream_key_hint"`
	EncodingProfileID   *string          `gorm:"type:uuid" json:"encoding_profile_id"`
	Enabled             bool             `json:"enabled"`
	HealthStatus        string           `json:"health_status"`
	LastError           *string          `json:"last_error"`
	LastErrorAt         *carbon.DateTime `json:"last_error_at"`
	CreatedBy           *string          `gorm:"type:uuid" json:"created_by"`
	frameworkorm.SoftDeletes
}

// RecoveryPolicy controls automatic restarts after failures.
type RecoveryPolicy struct {
	Enabled            bool `json:"enabled"`
	MaxAttempts        int  `json:"max_attempts"`         // 0 = unlimited
	InitialBackoffSecs int  `json:"initial_backoff_secs"` // doubles each attempt
	MaxBackoffSecs     int  `json:"max_backoff_secs"`
	ResetAfterSecs     int  `json:"reset_after_secs"` // live this long → attempt counter resets
	UseFallbackSource  bool `json:"use_fallback_source"`
}

func DefaultRecoveryPolicy() RecoveryPolicy {
	return RecoveryPolicy{Enabled: true, MaxAttempts: 10, InitialBackoffSecs: 2, MaxBackoffSecs: 60, ResetAfterSecs: 300, UseFallbackSource: true}
}

type Broadcast struct {
	Model
	OwnerID           *string                 `json:"owner_id"`
	Name              string                  `json:"name"`
	Description       string                  `json:"description"`
	Status            string                  `json:"status"`
	EncodingProfileID string                  `gorm:"type:uuid" json:"encoding_profile_id"`
	OverlayTemplateID *string                 `gorm:"type:uuid" json:"overlay_template_id"`
	ServerID          *string                 `gorm:"type:uuid" json:"server_id"`
	OutputStrategy    string                  `json:"output_strategy"`
	RecoveryPolicy    RecoveryPolicy          `gorm:"serializer:json" json:"recovery_policy"`
	IsTemplate        bool                    `json:"is_template"`
	CreatedBy         *string                 `gorm:"type:uuid" json:"created_by"`
	EncodingProfile   *EncodingProfile        `json:"encoding_profile,omitempty"`
	Sources           []*BroadcastSource      `json:"sources,omitempty"`
	Destinations      []*BroadcastDestination `json:"destinations,omitempty"`
	frameworkorm.SoftDeletes
}

type BroadcastSource struct {
	ID          string         `gorm:"type:uuid;primaryKey" json:"id"`
	BroadcastID string         `gorm:"type:uuid" json:"broadcast_id"`
	SourceID    string         `gorm:"type:uuid" json:"source_id"`
	Role        string         `json:"role"`
	Priority    int            `json:"priority"`
	Options     map[string]any `gorm:"serializer:json" json:"options"`
	Source      *Source        `json:"source,omitempty"`
}

type BroadcastDestination struct {
	ID                string       `gorm:"type:uuid;primaryKey" json:"id"`
	BroadcastID       string       `gorm:"type:uuid" json:"broadcast_id"`
	DestinationID     string       `gorm:"type:uuid" json:"destination_id"`
	Enabled           bool         `json:"enabled"`
	EncodingProfileID *string      `gorm:"type:uuid" json:"encoding_profile_id"`
	Sort              int          `json:"sort"`
	Destination       *Destination `json:"destination,omitempty"`
}

type BroadcastRun struct {
	Model
	BroadcastID     string           `gorm:"type:uuid" json:"broadcast_id"`
	ServerID        *string          `gorm:"type:uuid" json:"server_id"`
	Status          string           `json:"status"`
	Trigger         string           `json:"trigger"`
	TriggeredBy     *string          `gorm:"type:uuid" json:"triggered_by"`
	ConfigSnapshot  map[string]any   `gorm:"serializer:json" json:"config_snapshot"`
	Attempt         int              `json:"attempt"`
	ProcessIdentity map[string]any   `gorm:"serializer:json" json:"-"`
	StartedAt       *carbon.DateTime `json:"started_at"`
	LiveAt          *carbon.DateTime `json:"live_at"`
	EndedAt         *carbon.DateTime `json:"ended_at"`
	EndReason       *string          `json:"end_reason"`
	Error           *string          `json:"error"`
}

type BroadcastRunOutput struct {
	ID             string           `gorm:"type:uuid;primaryKey" json:"id"`
	RunID          string           `gorm:"type:uuid" json:"run_id"`
	DestinationID  string           `gorm:"type:uuid" json:"destination_id"`
	Status         string           `json:"status"`
	BytesSent      int64            `json:"bytes_sent"`
	ReconnectCount int              `json:"reconnect_count"`
	ConnectedAt    *carbon.DateTime `json:"connected_at"`
	LastError      *string          `json:"last_error"`
	LastErrorAt    *carbon.DateTime `json:"last_error_at"`
}

type BroadcastEvent struct {
	ID          int64            `gorm:"primaryKey;->" json:"id"`
	BroadcastID string           `gorm:"type:uuid" json:"broadcast_id"`
	RunID       *string          `gorm:"type:uuid" json:"run_id"`
	Type        string           `json:"type"`
	FromStatus  *string          `json:"from_status"`
	ToStatus    *string          `json:"to_status"`
	Data        map[string]any   `gorm:"serializer:json" json:"data"`
	CreatedAt   *carbon.DateTime `gorm:"autoCreateTime" json:"created_at"`
}

type BroadcastLog struct {
	ID         int64            `gorm:"primaryKey;->" json:"id"`
	RunID      string           `gorm:"type:uuid" json:"run_id"`
	Level      string           `json:"level"`
	Category   string           `json:"category"`
	Message    string           `json:"message"`
	OccurredAt *carbon.DateTime `json:"occurred_at"`
}
