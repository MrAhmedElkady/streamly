package services

import (
	"time"

	"streamly/app/facades"
)

const permissionsCacheTTL = 5 * time.Minute

type AuthzService struct{}

func NewAuthzService() *AuthzService {
	return &AuthzService{}
}

// Permissions returns the permission keys granted to a user through roles,
// cached in memory. Call Forget after changing a user's roles.
func (s *AuthzService) Permissions(userID string) ([]string, error) {
	var keys []string
	if cached, ok := facades.Cache().Get(s.cacheKey(userID)).([]any); ok {
		for _, k := range cached {
			if str, ok := k.(string); ok {
				keys = append(keys, str)
			}
		}
		return keys, nil
	}
	err := facades.Orm().Query().Raw(
		`SELECT DISTINCT p.key FROM user_roles ur
		 JOIN role_permissions rp ON rp.role_id = ur.role_id
		 JOIN permissions p ON p.id = rp.permission_id
		 WHERE ur.user_id = ? ORDER BY p.key`, userID,
	).Pluck("key", &keys)
	if err != nil {
		return nil, err
	}
	if keys == nil {
		keys = []string{}
	}
	_ = facades.Cache().Put(s.cacheKey(userID), keys, permissionsCacheTTL)
	return keys, nil
}

func (s *AuthzService) Roles(userID string) ([]string, error) {
	var names []string
	err := facades.Orm().Query().Raw(
		`SELECT r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.user_id = ? ORDER BY r.name`, userID,
	).Pluck("name", &names)
	if names == nil {
		names = []string{}
	}
	return names, err
}

func (s *AuthzService) Forget(userID string) {
	facades.Cache().Forget(s.cacheKey(userID))
}

func (s *AuthzService) cacheKey(userID string) string {
	return "authz:permissions:" + userID
}
