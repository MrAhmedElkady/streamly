package seeders

import (
	"github.com/goravel/framework/contracts/database/orm"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
)

// RolesAndPermissionsSeeder syncs the authz catalog to the database.
// It is idempotent and safe to run on every deploy.
type RolesAndPermissionsSeeder struct{}

func (s *RolesAndPermissionsSeeder) Signature() string {
	return "RolesAndPermissionsSeeder"
}

func (s *RolesAndPermissionsSeeder) Run() error {
	return facades.Orm().Transaction(func(tx orm.Query) error {
		ids := map[string]string{}
		keys := append([]authz.Permission{{Key: authz.Wildcard, Description: "All permissions"}}, authz.Permissions...)
		for _, p := range keys {
			var id string
			if err := tx.Raw(
				`INSERT INTO permissions (id, key, description) VALUES (?, ?, ?)
				 ON CONFLICT (key) DO UPDATE SET description = EXCLUDED.description, updated_at = now()
				 RETURNING id`, models.NewID(), p.Key, p.Description,
			).Scan(&id); err != nil {
				return err
			}
			ids[p.Key] = id
		}

		for _, r := range authz.Roles {
			var roleID string
			if err := tx.Raw(
				`INSERT INTO roles (id, name, description, is_system) VALUES (?, ?, ?, true)
				 ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description, is_system = true, updated_at = now()
				 RETURNING id`, models.NewID(), r.Name, r.Description,
			).Scan(&roleID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM role_permissions WHERE role_id = ?`, roleID); err != nil {
				return err
			}
			for _, key := range r.Permissions {
				if _, err := tx.Exec(`INSERT INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, roleID, ids[key]); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
