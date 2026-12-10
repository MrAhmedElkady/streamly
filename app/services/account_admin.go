package services

import (
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/database/orm"
	"github.com/goravel/framework/support/carbon"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
)

// AccountInput creates or edits a user account (customer or staff).
type AccountInput struct {
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Password string  `json:"password"` // empty on update keeps it
	Role     string  `json:"role"`     // customer | admin | operator | viewer | owner
	PlanID   *string `json:"plan_id"`
	// ExpiresAt is RFC 3339 or "" for never. Nil on create with a plan
	// = now + the plan's duration.
	ExpiresAt *string `json:"expires_at"`
	Disabled  *bool   `json:"disabled"`
	Notes     string  `json:"notes"`
}

var assignableRoles = map[string]bool{authz.RoleCustomer: true, authz.RoleAdmin: true, authz.RoleOperator: true,
	authz.RoleViewer: true, authz.RoleOwner: true, authz.RoleTeamOperator: true, authz.RoleTeamViewer: true}

// AccountRow is a user as the accounts page lists it.
type AccountRow struct {
	User  models.User `json:"user"`
	Role  string      `json:"role"`
	Usage Usage       `json:"usage"`
	// TeamOf names the account a team member belongs to ("" for holders).
	TeamOf string `json:"team_of"`
}

func ListAccounts() ([]AccountRow, error) {
	var users []models.User
	if err := facades.Orm().Query().With("Plan").With("Roles").Order("created_at").Find(&users); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, u := range users {
		names[u.ID] = u.Name
	}
	out := make([]AccountRow, 0, len(users))
	for _, u := range users {
		role := ""
		if len(u.Roles) > 0 {
			role = u.Roles[0].Name
		}
		u.Roles = nil
		row := AccountRow{User: u, Role: role}
		if u.AccountID != nil && *u.AccountID != u.ID {
			row.TeamOf = names[*u.AccountID]
		} else {
			row.Usage = UsageOf(u.ID)
		}
		out = append(out, row)
	}
	return out, nil
}

func FindAccount(id string) (*AccountRow, error) {
	list, err := ListAccounts()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].User.ID == id {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

func parseExpiry(raw *string) (*carbon.DateTime, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(*raw))
	if err != nil {
		if t, err = time.Parse("2006-01-02", strings.TrimSpace(*raw)); err != nil {
			return nil, fieldError("expires_at", "Enter a date such as 2027-01-31.")
		}
		t = t.Add(24*time.Hour - time.Second) // end of that day
	}
	d := carbon.NewDateTime(carbon.FromStdTime(t.UTC()))
	return d, nil
}

func (in *AccountInput) normalize(creating bool) error {
	in.Name, in.Email = strings.TrimSpace(in.Name), strings.TrimSpace(strings.ToLower(in.Email))
	if _, err := mail.ParseAddress(in.Email); err != nil {
		return fieldError("email", "Enter a valid email address.")
	}
	if in.Name == "" {
		in.Name = strings.Split(in.Email, "@")[0]
	}
	if len(in.Name) > 120 {
		return fieldError("name", "Keep the name under 120 characters.")
	}
	if (creating || in.Password != "") && len(in.Password) < 12 {
		return fieldError("password", "Use at least 12 characters.")
	}
	if in.Role == "" {
		in.Role = authz.RoleCustomer
	}
	if !assignableRoles[in.Role] {
		return fieldError("role", "Choose customer, admin, operator, viewer or owner.")
	}
	if in.PlanID != nil && *in.PlanID == "" {
		in.PlanID = nil
	}
	if in.PlanID != nil {
		if ok, _ := facades.Orm().Query().Model(&models.Plan{}).Where("id", *in.PlanID).Exists(); !ok {
			return fieldError("plan_id", "That plan doesn't exist.")
		}
	}
	if len(in.Notes) > 2000 {
		return fieldError("notes", "Keep notes under 2000 characters.")
	}
	return nil
}

func CreateAccount(in AccountInput, actorID string) (*models.User, error) {
	if err := in.normalize(true); err != nil {
		return nil, err
	}
	expires, err := parseExpiry(in.ExpiresAt)
	if err != nil {
		return nil, err
	}
	user, err := NewUserService().Create(CreateUserInput{Name: in.Name, Email: in.Email, Password: in.Password, Roles: []string{in.Role}})
	if err != nil {
		switch err {
		case ErrEmailTaken:
			return nil, fieldError("email", "An account with this email already exists.")
		case ErrInvalidEmail:
			return nil, fieldError("email", "Enter a valid email address.")
		case ErrWeakPassword:
			return nil, fieldError("password", "Use at least 12 characters.")
		}
		return nil, err
	}
	if expires == nil && in.ExpiresAt == nil && in.PlanID != nil {
		var plan models.Plan
		if facades.Orm().Query().Where("id", *in.PlanID).First(&plan) == nil && plan.DurationDays > 0 {
			expires = ExtendAccount(user, plan.DurationDays)
		}
	}
	account := user.ID
	if in.Role != authz.RoleCustomer && actorID != "" {
		account = TenantOf(actorID) // staff join the creator's account (#1's team)
	}
	update := map[string]any{"plan_id": in.PlanID, "expires_at": expires, "created_by": optional(actorID), "notes": in.Notes, "account_id": account}
	if in.Disabled != nil && *in.Disabled {
		update["disabled_at"] = carbon.NewDateTime(carbon.Now())
	}
	if _, err := facades.Orm().Query().Model(&models.User{}).Where("id", user.ID).Update(update); err != nil {
		return nil, err
	}
	return user, nil
}

func UpdateAccount(id string, in AccountInput, actorID string) error {
	if err := in.normalize(false); err != nil {
		return err
	}
	expires, err := parseExpiry(in.ExpiresAt)
	if err != nil {
		return err
	}
	var user models.User
	if err := facades.Orm().Query().Where("id", id).First(&user); err != nil || user.ID == "" {
		return ErrNotFound
	}
	roles, _ := NewAuthzService().Roles(id)
	wasOwner := len(roles) > 0 && roles[0] == authz.RoleOwner
	if wasOwner && (in.Role != authz.RoleOwner || (in.Disabled != nil && *in.Disabled)) && ownerCount() <= 1 {
		return fieldError("role", "This is the last owner account; it must stay an enabled owner.")
	}
	if id == actorID && in.Disabled != nil && *in.Disabled {
		return fieldError("disabled", "You can't disable your own account.")
	}
	err = facades.Orm().Transaction(func(tx orm.Query) error {
		var taken int64
		_ = tx.Raw(`SELECT count(*) FROM users WHERE email = ? AND id <> ? AND deleted_at IS NULL`, in.Email, id).Scan(&taken)
		if taken > 0 {
			return fieldError("email", "An account with this email already exists.")
		}
		update := map[string]any{"name": in.Name, "email": in.Email, "plan_id": in.PlanID, "notes": in.Notes}
		if in.ExpiresAt != nil {
			update["expires_at"] = expires
		}
		if in.Disabled != nil {
			if *in.Disabled && user.DisabledAt == nil {
				update["disabled_at"] = carbon.NewDateTime(carbon.Now())
			} else if !*in.Disabled {
				update["disabled_at"] = nil
			}
		}
		if in.Password != "" {
			hashed, err := facades.Hash().Make(in.Password)
			if err != nil {
				return err
			}
			update["password"] = hashed
		}
		if _, err := tx.Model(&models.User{}).Where("id", id).Update(update); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM user_roles WHERE user_id = ?`, id); err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO user_roles (user_id, role_id) SELECT ?, id FROM roles WHERE name = ?`, id, in.Role)
		if err != nil {
			return err
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("role %q does not exist; run streamly setup", in.Role)
		}
		return nil
	})
	if err != nil {
		return err
	}
	NewAuthzService().Forget(id)
	if in.Password != "" || (in.Disabled != nil && *in.Disabled) {
		endSessions(id)
	}
	return nil
}

// RenewAccount extends an account by its plan's duration (or days).
func RenewAccount(id string, days int) (*carbon.DateTime, error) {
	var user models.User
	if err := facades.Orm().Query().With("Plan").Where("id", id).First(&user); err != nil || user.ID == "" {
		return nil, ErrNotFound
	}
	if days <= 0 && user.Plan != nil {
		days = user.Plan.DurationDays
	}
	if days <= 0 {
		return nil, fieldError("days", "Enter the number of days, or give the account a plan with a duration.")
	}
	exp := ExtendAccount(&user, days)
	if _, err := facades.Orm().Query().Model(&models.User{}).Where("id", id).Update("expires_at", exp); err != nil {
		return nil, err
	}
	return exp, nil
}

// DeleteAccount soft-deletes a user; their broadcasts are stopped by the
// next EnforceAccounts pass and their data is kept (restorable by support).
func DeleteAccount(id, actorID string) error {
	if id == actorID {
		return &ConflictError{Message: "You can't delete your own account."}
	}
	roles, _ := NewAuthzService().Roles(id)
	if len(roles) > 0 && roles[0] == authz.RoleOwner && ownerCount() <= 1 {
		return &ConflictError{Message: "This is the last owner account."}
	}
	res, err := facades.Orm().Query().Exec(`UPDATE users SET deleted_at = ?, email = email || '#deleted-' || id WHERE id = ? AND deleted_at IS NULL`,
		carbon.NewDateTime(carbon.Now()), id)
	if err != nil {
		return err
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	endSessions(id)
	go EnforceAccounts()
	return nil
}

func ownerCount() int64 {
	var n int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM user_roles ur JOIN roles r ON r.id = ur.role_id
		JOIN users u ON u.id = ur.user_id WHERE r.name = 'owner' AND u.deleted_at IS NULL AND u.disabled_at IS NULL`).Scan(&n)
	return n
}

// endSessions logs a user out everywhere (sessions store the auth id).
func endSessions(userID string) {
	_, _ = facades.Orm().Query().Exec(`DELETE FROM sessions WHERE payload LIKE ?`, "%"+userID+"%")
}

// MyAccount is what the signed-in user sees about their own plan.
func MyAccount(userID string) map[string]any {
	tenant := TenantOf(userID)
	var holder models.User
	_ = facades.Orm().Query().With("Plan").Where("id", tenant).First(&holder)
	acc, _ := AccountOf(userID)
	return map[string]any{"all_accounts": acc.All, "plan": holder.Plan, "expires_at": holder.ExpiresAt,
		"expired": holder.IsExpired(), "usage": UsageOf(tenant),
		// The team: whose account this is, and whether the user holds it.
		"tenant_id": tenant, "account_name": holder.Name, "is_holder": tenant == userID}
}
