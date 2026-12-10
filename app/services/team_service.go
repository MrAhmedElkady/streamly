package services

import (
	"github.com/goravel/framework/support/carbon"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
)

// A team is the users of one account. The account holder (or a manager)
// adds members with a role; members share the account's sources,
// destinations, broadcasts and media, within their role, and each keeps
// their own login, alerts and API tokens.

type TeamRole struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Hint  string `json:"hint"`
}

// TeamRoles are the roles a manager may give in their account: account #1's
// team gets staff roles; a customer account gets customer-team roles.
func TeamRoles(acc Account, actorPerms []string) []TeamRole {
	if acc.All {
		roles := []TeamRole{
			{authz.RoleOperator, "Operator", "Runs and edits broadcasts for every account."},
			{authz.RoleViewer, "Viewer", "Sees everything, changes nothing."},
		}
		if authz.Allows(actorPerms, "users.manage") {
			roles = append([]TeamRole{{authz.RoleAdmin, "Admin", "Everything except accounts and plans."}}, roles...)
		}
		return roles
	}
	return []TeamRole{
		{authz.RoleCustomer, "Manager", "Everything in this account, including the team."},
		{authz.RoleTeamOperator, "Operator", "Runs and edits broadcasts, sources and media; can't change destinations or the team."},
		{authz.RoleTeamViewer, "Viewer", "Sees the broadcasts and their status, changes nothing."},
	}
}

func roleAllowed(roles []TeamRole, role string) bool {
	for _, r := range roles {
		if r.Value == role {
			return true
		}
	}
	return false
}

type TeamMember struct {
	User     models.User `json:"user"`
	Role     string      `json:"role"`
	IsHolder bool        `json:"is_holder"` // holds the account; can't be changed from the team page
}

func TeamMembers(acc Account) ([]TeamMember, error) {
	tenant := acc.Tenant()
	var users []models.User
	if err := facades.Orm().Query().With("Roles").Where("account_id = ? OR id = ?", tenant, tenant).Order("created_at").Find(&users); err != nil {
		return nil, err
	}
	out := make([]TeamMember, 0, len(users))
	for _, u := range users {
		role := ""
		if len(u.Roles) > 0 {
			role = u.Roles[0].Name
		}
		u.Roles, u.Plan = nil, nil
		out = append(out, TeamMember{User: u, Role: role, IsHolder: u.ID == tenant})
	}
	return out, nil
}

// teamMember loads a member of acc's team that the actor may change.
func teamMember(acc Account, id string) (*models.User, error) {
	if id == acc.Tenant() {
		return nil, &ConflictError{Message: "The account holder can't be changed from the team page."}
	}
	if id == acc.UserID {
		return nil, &ConflictError{Message: "You can't change your own role or remove yourself."}
	}
	var u models.User
	if err := facades.Orm().Query().Where("id", id).Where("account_id", acc.Tenant()).First(&u); err != nil || u.ID == "" {
		return nil, ErrNotFound
	}
	return &u, nil
}

func AddTeamMember(acc Account, perms []string, in AccountInput) (*models.User, error) {
	if !roleAllowed(TeamRoles(acc, perms), in.Role) {
		return nil, fieldError("role", "Choose one of the team roles.")
	}
	if len(in.Password) < 12 {
		return nil, fieldError("password", "Use at least 12 characters.")
	}
	if err := CheckCreate(acc.UserID, "members", 1); err != nil {
		return nil, err
	}
	in.PlanID, in.ExpiresAt = nil, nil // the account's plan applies to the whole team
	if err := in.normalize(true); err != nil {
		return nil, err
	}
	user, err := NewUserService().Create(CreateUserInput{Name: in.Name, Email: in.Email, Password: in.Password, Roles: []string{in.Role}})
	if err != nil {
		switch err {
		case ErrEmailTaken:
			return nil, fieldError("email", "An account with this email already exists.")
		case ErrInvalidEmail:
			return nil, fieldError("email", "Enter a valid email address.")
		}
		return nil, err
	}
	if _, err := facades.Orm().Query().Model(&models.User{}).Where("id", user.ID).Update(map[string]any{
		"account_id": acc.Tenant(), "created_by": acc.UserID, "notes": in.Notes}); err != nil {
		return nil, err
	}
	tenantCache.Delete(user.ID)
	return user, nil
}

func UpdateTeamMember(acc Account, perms []string, id string, in AccountInput) error {
	u, err := teamMember(acc, id)
	if err != nil {
		return err
	}
	if !roleAllowed(TeamRoles(acc, perms), in.Role) {
		return fieldError("role", "Choose one of the team roles.")
	}
	in.PlanID, in.ExpiresAt = nil, nil
	if err := in.normalize(false); err != nil {
		return err
	}
	return UpdateAccount(u.ID, in, acc.UserID)
}

func RemoveTeamMember(acc Account, id string) error {
	u, err := teamMember(acc, id)
	if err != nil {
		return err
	}
	if _, err := facades.Orm().Query().Exec(`UPDATE users SET deleted_at = ?, email = email || '#deleted-' || id WHERE id = ?`,
		carbon.NewDateTime(carbon.Now()), u.ID); err != nil {
		return err
	}
	endSessions(u.ID)
	_, _ = facades.Orm().Query().Exec(`UPDATE api_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, carbon.NewDateTime(carbon.Now()), u.ID)
	_, _ = facades.Orm().Query().Exec(`DELETE FROM telegram_links WHERE user_id = ?`, u.ID)
	return nil
}
