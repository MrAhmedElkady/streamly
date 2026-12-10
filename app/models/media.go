package models

import "github.com/goravel/framework/support/carbon"

type MediaFolder struct {
	Model
	OwnerID  *string `json:"owner_id"`
	ParentID *string `gorm:"type:uuid" json:"parent_id"`
	Name     string  `json:"name"`
}

type MediaAsset struct {
	Model
	OwnerID          *string          `json:"owner_id"`
	FolderID         *string          `gorm:"type:uuid" json:"folder_id"`
	Kind             string           `json:"kind"`
	Name             string           `json:"name"`
	OriginalFilename string           `json:"original_filename"`
	MimeType         string           `json:"mime_type"`
	SizeBytes        int64            `json:"size_bytes"`
	SHA256           string           `gorm:"column:sha256" json:"-"`
	StoragePath      string           `json:"-"`
	Width            *int             `json:"width"`
	Height           *int             `json:"height"`
	DurationMs       *int64           `json:"duration_ms"`
	Metadata         map[string]any   `gorm:"serializer:json" json:"metadata"`
	ThumbnailPath    *string          `json:"-"`
	Status           string           `json:"status"`
	Error            *string          `json:"error"`
	UploadedBy       *string          `gorm:"type:uuid" json:"uploaded_by"`
	DeletedAt        *carbon.DateTime `json:"-"`
}
