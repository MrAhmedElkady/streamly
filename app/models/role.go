package models

type Role struct {
	Model
	Name        string        `json:"name"`
	Description string        `json:"description"`
	IsSystem    bool          `json:"is_system"`
	Permissions []*Permission `gorm:"many2many:role_permissions" json:"permissions,omitempty"`
}

type Permission struct {
	Model
	Key         string `json:"key"`
	Description string `json:"description"`
}
