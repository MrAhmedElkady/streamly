package models

import (
	"encoding/json"

	frameworkorm "github.com/goravel/framework/database/orm"

	"streamly/internal/overlay"
)

type OverlayTemplate struct {
	Model
	OwnerID       *string           `json:"owner_id"`
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	Canvas        overlay.Canvas    `gorm:"serializer:json" json:"canvas"`
	SchemaVersion int               `json:"schema_version"`
	CreatedBy     *string           `gorm:"type:uuid" json:"created_by"`
	Elements      []*OverlayElement `gorm:"foreignKey:TemplateID" json:"elements,omitempty"`
	frameworkorm.SoftDeletes
}

type OverlayElement struct {
	ID         string            `gorm:"type:uuid;primaryKey" json:"id"`
	TemplateID string            `gorm:"type:uuid" json:"template_id"`
	Type       string            `json:"type"`
	Name       string            `json:"name"`
	ZIndex     int               `gorm:"column:z_index" json:"z"`
	X          float64           `json:"x"`
	Y          float64           `json:"y"`
	Width      float64           `json:"width"`
	Height     float64           `json:"height"`
	Rotation   float64           `json:"rotation"`
	Opacity    float64           `json:"opacity"`
	Visible    bool              `json:"visible"`
	Locked     bool              `json:"locked"`
	AssetID    *string           `gorm:"type:uuid" json:"asset_id"`
	Props      json.RawMessage   `gorm:"serializer:json" json:"props"`
	Timeline   *overlay.Timeline `gorm:"serializer:json" json:"timeline"`
}
