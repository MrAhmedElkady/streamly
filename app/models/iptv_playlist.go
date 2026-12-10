package models

import "time"

// IPTVPlaylist is a saved IPTV / M3U channel list. Its channels are stored in a
// separate file (see services.PlaylistService).
type IPTVPlaylist struct {
	Model
	OwnerID      *string    `json:"owner_id"`
	Name         string     `json:"name"`
	Origin       string     `json:"origin"` // url | upload | paste
	URL          string     `json:"-"`
	UserAgent    string     `json:"user_agent"`
	Status       string     `json:"status"` // pending | downloading | ready | failed
	Error        *string    `json:"error"`
	Bytes        int64      `json:"bytes"`
	TotalBytes   int64      `json:"total_bytes"`
	ChannelCount int64      `json:"channel_count"`
	GroupCount   int64      `json:"group_count"`
	CreatedBy    *string    `json:"created_by"`
	RefreshedAt  *time.Time `json:"refreshed_at"`
}

func (IPTVPlaylist) TableName() string { return "iptv_playlists" }
