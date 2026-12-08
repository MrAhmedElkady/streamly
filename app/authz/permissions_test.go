package authz

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAllows(t *testing.T) {
	tests := []struct {
		name    string
		granted []string
		ability string
		want    bool
	}{
		{"exact match", []string{"broadcasts.view"}, "broadcasts.view", true},
		{"wildcard", []string{Wildcard}, "settings.manage", true},
		{"missing", []string{"broadcasts.view"}, "broadcasts.control", false},
		{"no prefix matching", []string{"broadcasts"}, "broadcasts.view", false},
		{"empty", nil, "broadcasts.view", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Allows(tt.granted, tt.ability))
		})
	}
}

func TestRolesOnlyReferenceKnownPermissions(t *testing.T) {
	known := map[string]bool{Wildcard: true}
	for _, p := range Permissions {
		assert.False(t, known[p.Key], "duplicate permission %s", p.Key)
		known[p.Key] = true
	}
	for _, r := range Roles {
		for _, p := range r.Permissions {
			assert.True(t, known[p], "role %s grants unknown permission %s", r.Name, p)
		}
	}
}

func TestOnlyOwnerHasWildcard(t *testing.T) {
	for _, r := range Roles {
		if r.Name == RoleOwner {
			assert.Equal(t, []string{Wildcard}, r.Permissions)
			continue
		}
		assert.NotContains(t, r.Permissions, Wildcard, r.Name)
		assert.NotContains(t, r.Permissions, "users.manage", r.Name)
	}
}
