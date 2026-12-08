package models

import "github.com/goravel/framework/support/carbon"

type AuditLog struct {
	ID          string           `gorm:"type:uuid;primaryKey" json:"id"`
	ActorType   string           `json:"actor_type"`
	ActorID     *string          `gorm:"type:uuid" json:"actor_id"`
	Action      string           `json:"action"`
	SubjectType *string          `json:"subject_type"`
	SubjectID   *string          `gorm:"type:uuid" json:"subject_id"`
	Changes     map[string]any   `gorm:"serializer:json" json:"changes"`
	IP          *string          `gorm:"column:ip" json:"ip"`
	UserAgent   *string          `json:"user_agent"`
	RequestID   *string          `json:"request_id"`
	CreatedAt   *carbon.DateTime `gorm:"autoCreateTime" json:"created_at"`
}
