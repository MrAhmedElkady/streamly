package services

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/goravel/framework/contracts/database/orm"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
)

var (
	ErrEmailTaken   = errors.New("email is already registered")
	ErrWeakPassword = errors.New("password must be at least 12 characters")
	ErrInvalidEmail = errors.New("email address is not valid")
)

type CreateUserInput struct {
	Name     string
	Email    string
	Password string
	Roles    []string
}

type UserService struct{}

func NewUserService() *UserService {
	return &UserService{}
}

// Create validates input, hashes the password and creates the user with the
// given roles in one transaction.
func (s *UserService) Create(in CreateUserInput) (*models.User, error) {
	in.Email = strings.TrimSpace(strings.ToLower(in.Email))
	in.Name = strings.TrimSpace(in.Name)
	if _, err := mail.ParseAddress(in.Email); err != nil {
		return nil, ErrInvalidEmail
	}
	if len(in.Password) < 12 {
		return nil, ErrWeakPassword
	}
	if in.Name == "" {
		in.Name = strings.Split(in.Email, "@")[0]
	}

	hashed, err := facades.Hash().Make(in.Password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user := &models.User{
		Model:       models.Model{ID: models.NewID()},
		Name:        in.Name,
		Email:       in.Email,
		Password:    hashed,
		Timezone:    "UTC",
		Preferences: map[string]any{},
	}

	err = facades.Orm().Transaction(func(tx orm.Query) error {
		exists, err := tx.Model(&models.User{}).Where("email", in.Email).Exists()
		if err != nil {
			return err
		}
		if exists {
			return ErrEmailTaken
		}
		if err := tx.Create(user); err != nil {
			return err
		}
		for _, name := range in.Roles {
			res, err := tx.Exec(`INSERT INTO user_roles (user_id, role_id) SELECT ?, id FROM roles WHERE name = ?`, user.ID, name)
			if err != nil {
				return err
			}
			if res.RowsAffected == 0 {
				return fmt.Errorf("role %q does not exist; run the seeders first", name)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

// HasOwner reports whether at least one active owner exists.
func (s *UserService) HasOwner() (bool, error) {
	var count int64
	err := facades.Orm().Query().Raw(
		`SELECT count(*) FROM user_roles ur
		 JOIN roles r ON r.id = ur.role_id
		 JOIN users u ON u.id = ur.user_id
		 WHERE r.name = ? AND u.deleted_at IS NULL AND u.disabled_at IS NULL`, authz.RoleOwner,
	).Scan(&count)
	return count > 0, err
}
