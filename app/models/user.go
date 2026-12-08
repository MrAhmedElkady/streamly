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
	Roles       []*Role          `gorm:"many2many:user_roles" json:"roles,omitempty"`
	frameworkorm.SoftDeletes
}

func (u *User) IsDisabled() bool {
	return u.DisabledAt != nil
}
